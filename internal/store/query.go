package store

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/sin6626/koku/internal/model"
)

// Query returns aggregated KPI summary, trend buckets, model breakdown,
// project ranking, and scan metadata for the requested QueryFilter.
func (s *Store) Query(ctx context.Context, filter model.QueryFilter) (model.DashboardData, error) {
	now := filter.Now
	if now.IsZero() {
		now = time.Now()
	}
	nowLocal := now.In(s.loc)
	if filter.Range == "" {
		filter.Range = model.RangeToday
	}

	startDay, startUnix, endUnix := s.computeWindow(filter.Range, nowLocal)

	where, args := buildWhereClause(filter.Provider, filter.ProjectName, startDay, startUnix, endUnix)
	// Project ranking ignores filter.ProjectName so users can still see and switch
	// between sibling repositories while inspecting one project.
	projWhere, projArgs := buildWhereClause(filter.Provider, "", startDay, startUnix, endUnix)

	summary, err := s.querySummary(ctx, where, args)
	if err != nil {
		return model.DashboardData{}, err
	}

	models, err := s.queryModels(ctx, where, args, summary.TotalTokens)
	if err != nil {
		return model.DashboardData{}, err
	}

	projGrandTotal := summary.TotalTokens
	if filter.ProjectName != "" {
		allProjSummary, err := s.querySummary(ctx, projWhere, projArgs)
		if err == nil {
			projGrandTotal = allProjSummary.TotalTokens
		}
	}
	projects, err := s.queryProjects(ctx, projWhere, projArgs, projGrandTotal)
	if err != nil {
		return model.DashboardData{}, err
	}

	trend, err := s.queryTrend(ctx, filter.Range, nowLocal, where, args)
	if err != nil {
		return model.DashboardData{}, err
	}

	meta := s.readMeta(ctx)

	return model.DashboardData{
		Filter:   filter,
		Summary:  summary,
		Trend:    trend,
		Models:   models,
		Projects: projects,
		Meta:     meta,
	}, nil
}

func (s *Store) computeWindow(r model.TimeRange, nowLocal time.Time) (startDay string, startUnix, endUnix int64) {
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.loc)
	switch r {
	case model.RangeToday:
		return todayStart.Format("2006-01-02"), todayStart.Unix(), todayStart.AddDate(0, 0, 1).Unix()
	case model.RangeWeek:
		start := todayStart.AddDate(0, 0, -6)
		return start.Format("2006-01-02"), start.Unix(), todayStart.AddDate(0, 0, 1).Unix()
	case model.RangeMonth:
		start := todayStart.AddDate(0, 0, -29)
		return start.Format("2006-01-02"), start.Unix(), todayStart.AddDate(0, 0, 1).Unix()
	default: // RangeAll
		return "", 0, 0
	}
}

func buildWhereClause(provider model.Provider, projectName, startDay string, startUnix, endUnix int64) (string, []any) {
	var conds []string
	var args []any
	if startDay != "" {
		conds = append(conds, "day_local >= ?")
		args = append(args, startDay)
	}
	if startUnix > 0 {
		conds = append(conds, "ts_unix >= ?")
		args = append(args, startUnix)
	}
	if endUnix > 0 {
		conds = append(conds, "ts_unix < ?")
		args = append(args, endUnix)
	}
	if provider != "" {
		conds = append(conds, "provider = ?")
		args = append(args, string(provider))
	}
	if projectName != "" {
		conds = append(conds, "project_name = ?")
		args = append(args, projectName)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (s *Store) querySummary(ctx context.Context, where string, args []any) (model.Summary, error) {
	sum := model.Summary{
		ByProvider: make(map[model.Provider]model.ProviderSummary, 3),
	}
	for _, p := range model.AllProviders() {
		sum.ByProvider[p] = model.ProviderSummary{Provider: p}
	}

	// Aggregate by (provider, model) so CacheSavedUSD can be calculated accurately per model.
	q := `SELECT provider, model,
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_write_tokens), 0),
			COALESCE(SUM(reasoning_tokens), 0),
			COALESCE(SUM(cost_usd), 0),
			COUNT(*)
		FROM usage_events` + where + ` GROUP BY provider, model`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return sum, err
	}
	defer rows.Close()

	for rows.Next() {
		var provStr, modelName string
		var inp, out, cr, cw, reas, cnt int64
		var cost float64
		if err := rows.Scan(&provStr, &modelName, &inp, &out, &cr, &cw, &reas, &cost, &cnt); err != nil {
			return sum, err
		}
		prov := model.Provider(provStr)
		tot := inp + out + cr + cw
		saved := s.prices.CacheSavedUSD(modelName, cr)

		ps := sum.ByProvider[prov]
		ps.Provider = prov
		ps.TotalTokens += tot
		ps.InputTokens += inp
		ps.OutputTokens += out
		ps.CacheReadTokens += cr
		ps.CacheWriteTokens += cw
		ps.ReasoningTokens += reas
		ps.CostUSD += cost
		ps.CacheSavedUSD += saved
		ps.EventCount += cnt
		sum.ByProvider[prov] = ps

		sum.TotalTokens += tot
		sum.InputTokens += inp
		sum.OutputTokens += out
		sum.CacheReadTokens += cr
		sum.CacheWriteTokens += cw
		sum.ReasoningTokens += reas
		sum.CostUSD += cost
		sum.CacheSavedUSD += saved
		sum.EventCount += cnt
	}
	if err := rows.Err(); err != nil {
		return sum, err
	}

	// Count distinct sessions per provider.
	sq := `SELECT provider, COUNT(DISTINCT session_id) FROM usage_events` + where + ` GROUP BY provider`
	srows, err := s.db.QueryContext(ctx, sq, args...)
	if err != nil {
		return sum, err
	}
	defer srows.Close()
	for srows.Next() {
		var provStr string
		var sc int64
		if err := srows.Scan(&provStr, &sc); err != nil {
			return sum, err
		}
		prov := model.Provider(provStr)
		ps := sum.ByProvider[prov]
		ps.Provider = prov
		ps.SessionCount = sc
		sum.ByProvider[prov] = ps
		sum.SessionCount += sc
	}

	denom := sum.InputTokens + sum.CacheReadTokens + sum.CacheWriteTokens
	if denom > 0 {
		sum.CacheHitRate = float64(sum.CacheReadTokens) / float64(denom)
	}
	return sum, srows.Err()
}

func (s *Store) queryModels(ctx context.Context, where string, args []any, grandTotal int64) ([]model.ModelStat, error) {
	q := `SELECT provider, model,
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_write_tokens), 0),
			COALESCE(SUM(reasoning_tokens), 0),
			COALESCE(SUM(cost_usd), 0),
			COUNT(*)
		FROM usage_events` + where + `
		GROUP BY provider, model
		ORDER BY (SUM(input_tokens) + SUM(output_tokens) + SUM(cache_read_tokens) + SUM(cache_write_tokens)) DESC`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ModelStat
	for rows.Next() {
		var provStr, modelName string
		var st model.ModelStat
		if err := rows.Scan(&provStr, &modelName,
			&st.InputTokens, &st.OutputTokens, &st.CacheReadTokens, &st.CacheWriteTokens,
			&st.ReasoningTokens, &st.CostUSD, &st.EventCount); err != nil {
			return nil, err
		}
		st.Provider = model.Provider(provStr)
		st.Model = modelName
		st.TotalTokens = st.InputTokens + st.OutputTokens + st.CacheReadTokens + st.CacheWriteTokens
		if grandTotal > 0 {
			st.Share = float64(st.TotalTokens) / float64(grandTotal)
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) queryProjects(ctx context.Context, where string, args []any, grandTotal int64) ([]model.ProjectStat, error) {
	q := `SELECT project_name, provider,
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_write_tokens), 0),
			COALESCE(SUM(cost_usd), 0)
		FROM usage_events` + where + `
		GROUP BY project_name, provider`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byProj := make(map[string]*model.ProjectStat)
	for rows.Next() {
		var proj, provStr string
		var inp, out, cr, cw int64
		var cost float64
		if err := rows.Scan(&proj, &provStr, &inp, &out, &cr, &cw, &cost); err != nil {
			return nil, err
		}
		st, ok := byProj[proj]
		if !ok {
			st = &model.ProjectStat{
				ProjectName: proj,
				ByProvider:  make(map[model.Provider]int64, 3),
			}
			byProj[proj] = st
		}
		tot := inp + out + cr + cw
		st.TotalTokens += tot
		st.InputTokens += inp
		st.OutputTokens += out
		st.CacheReadTokens += cr
		st.CacheWriteTokens += cw
		st.CostUSD += cost
		st.ByProvider[model.Provider(provStr)] += tot
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]model.ProjectStat, 0, len(byProj))
	for _, st := range byProj {
		if grandTotal > 0 {
			st.Share = float64(st.TotalTokens) / float64(grandTotal)
		}
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalTokens != out[j].TotalTokens {
			return out[i].TotalTokens > out[j].TotalTokens
		}
		return out[i].ProjectName < out[j].ProjectName
	})
	return out, nil
}

func (s *Store) queryTrend(ctx context.Context, r model.TimeRange, nowLocal time.Time, where string, args []any) ([]model.TrendBucket, error) {
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.loc)

	switch r {
	case model.RangeToday:
		buckets := make([]model.TrendBucket, 24)
		for h := 0; h < 24; h++ {
			t := todayStart.Add(time.Duration(h) * time.Hour)
			buckets[h] = newTrendBucket(fmt.Sprintf("%02d", h), fmt.Sprintf("%02d", h), t)
		}
		q := `SELECT hour_local, provider,
				COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0),
				COALESCE(SUM(cost_usd), 0)
			FROM usage_events` + where + ` GROUP BY hour_local, provider`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var hour int
			var provStr string
			var tot int64
			var cost float64
			if err := rows.Scan(&hour, &provStr, &tot, &cost); err != nil {
				return nil, err
			}
			if hour >= 0 && hour < 24 {
				addToBucket(&buckets[hour], model.Provider(provStr), tot, cost)
			}
		}
		return buckets, rows.Err()

	case model.RangeWeek, model.RangeMonth:
		days := 7
		if r == model.RangeMonth {
			days = 30
		}
		buckets := make([]model.TrendBucket, days)
		idxByDay := make(map[string]int, days)
		start := todayStart.AddDate(0, 0, -(days - 1))
		for i := 0; i < days; i++ {
			d := start.AddDate(0, 0, i)
			key := d.Format("2006-01-02")
			buckets[i] = newTrendBucket(key, d.Format("01/02"), d)
			idxByDay[key] = i
		}
		q := `SELECT day_local, provider,
				COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0),
				COALESCE(SUM(cost_usd), 0)
			FROM usage_events` + where + ` GROUP BY day_local, provider`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var day, provStr string
			var tot int64
			var cost float64
			if err := rows.Scan(&day, &provStr, &tot, &cost); err != nil {
				return nil, err
			}
			if idx, ok := idxByDay[day]; ok {
				addToBucket(&buckets[idx], model.Provider(provStr), tot, cost)
			}
		}
		return buckets, rows.Err()

	default: // RangeAll
		q := `SELECT day_local, provider,
				COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0),
				COALESCE(SUM(cost_usd), 0)
			FROM usage_events` + where + ` GROUP BY day_local, provider ORDER BY day_local ASC`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		type dayRow struct {
			day  time.Time
			prov model.Provider
			tot  int64
			cost float64
		}
		var raw []dayRow
		for rows.Next() {
			var dayStr, provStr string
			var tot int64
			var cost float64
			if err := rows.Scan(&dayStr, &provStr, &tot, &cost); err != nil {
				return nil, err
			}
			d, err := time.ParseInLocation("2006-01-02", dayStr, s.loc)
			if err != nil {
				continue
			}
			raw = append(raw, dayRow{day: d, prov: model.Provider(provStr), tot: tot, cost: cost})
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			return nil, nil
		}

		minDay := raw[0].day
		maxDay := raw[len(raw)-1].day
		spanDays := int(maxDay.Sub(minDay).Hours()/24) + 1

		switch {
		case spanDays <= 31:
			buckets := make([]model.TrendBucket, spanDays)
			idxByKey := make(map[string]int, spanDays)
			for i := 0; i < spanDays; i++ {
				d := minDay.AddDate(0, 0, i)
				k := d.Format("2006-01-02")
				buckets[i] = newTrendBucket(k, d.Format("01/02"), d)
				idxByKey[k] = i
			}
			for _, r := range raw {
				if idx, ok := idxByKey[r.day.Format("2006-01-02")]; ok {
					addToBucket(&buckets[idx], r.prov, r.tot, r.cost)
				}
			}
			return buckets, nil

		case spanDays <= 180:
			// Group by Monday-based week.
			startWeek := mondayOf(minDay)
			endWeek := mondayOf(maxDay)
			var buckets []model.TrendBucket
			idxByKey := make(map[string]int)
			for w := startWeek; !w.After(endWeek); w = w.AddDate(0, 0, 7) {
				k := w.Format("2006-01-02")
				idxByKey[k] = len(buckets)
				buckets = append(buckets, newTrendBucket(k, w.Format("01/02"), w))
			}
			for _, r := range raw {
				k := mondayOf(r.day).Format("2006-01-02")
				if idx, ok := idxByKey[k]; ok {
					addToBucket(&buckets[idx], r.prov, r.tot, r.cost)
				}
			}
			return buckets, nil

		default:
			// Group by calendar month.
			startMonth := time.Date(minDay.Year(), minDay.Month(), 1, 0, 0, 0, 0, s.loc)
			endMonth := time.Date(maxDay.Year(), maxDay.Month(), 1, 0, 0, 0, 0, s.loc)
			var buckets []model.TrendBucket
			idxByKey := make(map[string]int)
			for m := startMonth; !m.After(endMonth); m = m.AddDate(0, 1, 0) {
				k := m.Format("2006-01")
				idxByKey[k] = len(buckets)
				buckets = append(buckets, newTrendBucket(k, m.Format("2006-01"), m))
			}
			for _, r := range raw {
				k := r.day.Format("2006-01")
				if idx, ok := idxByKey[k]; ok {
					addToBucket(&buckets[idx], r.prov, r.tot, r.cost)
				}
			}
			return buckets, nil
		}
	}
}

func mondayOf(d time.Time) time.Time {
	wd := int(d.Weekday())
	if wd == 0 {
		wd = 7
	}
	return d.AddDate(0, 0, -(wd - 1))
}

func newTrendBucket(key, label string, start time.Time) model.TrendBucket {
	return model.TrendBucket{
		Key:            key,
		Label:          label,
		Start:          start,
		ByProvider:     make(map[model.Provider]int64, 3),
		CostByProvider: make(map[model.Provider]float64, 3),
	}
}

func addToBucket(b *model.TrendBucket, p model.Provider, tot int64, cost float64) {
	b.TotalTokens += tot
	b.CostUSD += cost
	b.ByProvider[p] += tot
	b.CostByProvider[p] += cost
}

func (s *Store) readMeta(ctx context.Context) model.ScanMeta {
	var m model.ScanMeta
	if raw := s.getMeta(ctx, "last_scan_ms"); raw != "" {
		m.LastScanMS, _ = strconv.ParseInt(raw, 10, 64)
	}
	if raw := s.getMeta(ctx, "last_full_scan_at"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			m.LastFullScanAt = t
		}
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_events`).Scan(&m.TotalEvents)
	return m
}
