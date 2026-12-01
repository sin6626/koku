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

// Query returns aggregated KPI summary, period-over-period comparison,
// detailed trend buckets, model breakdown, project ranking, and scan metadata
// for the requested QueryFilter.
func (s *Store) Query(ctx context.Context, filter model.QueryFilter) (model.DashboardData, error) {
	now := filter.Now
	if now.IsZero() {
		now = time.Now()
	}
	nowLocal := now.In(s.loc)
	if filter.Range == "" {
		filter.Range = model.RangeToday
	}
	if filter.Offset > 0 {
		filter.Offset = 0
	}
	if filter.Range == model.RangeAll {
		filter.Offset = 0
	}

	winStart, winEnd, startDay, endDay, startUnix, endUnix := s.computeWindow(filter.Range, filter.Offset, nowLocal)

	where, args := buildWhereClause(filter.Provider, filter.Model, filter.ProjectName, startDay, endDay, startUnix, endUnix)
	// Model breakdown ignores filter.Model so users keep seeing sibling models to switch or clear.
	modelWhere, modelArgs := buildWhereClause(filter.Provider, "", filter.ProjectName, startDay, endDay, startUnix, endUnix)
	// Project ranking ignores filter.ProjectName so users can still see and switch
	// between sibling repositories while inspecting one project.
	projWhere, projArgs := buildWhereClause(filter.Provider, filter.Model, "", startDay, endDay, startUnix, endUnix)

	summary, err := s.querySummary(ctx, where, args)
	if err != nil {
		return model.DashboardData{}, err
	}

	modelGrandTokens := summary.TotalTokens
	modelGrandCost := summary.CostUSD
	if filter.Model != "" {
		allModelSum, err := s.querySummary(ctx, modelWhere, modelArgs)
		if err == nil {
			modelGrandTokens = allModelSum.TotalTokens
			modelGrandCost = allModelSum.CostUSD
		}
	}
	models, err := s.queryModels(ctx, modelWhere, modelArgs, modelGrandTokens, modelGrandCost)
	if err != nil {
		return model.DashboardData{}, err
	}

	projGrandTokens := summary.TotalTokens
	projGrandCost := summary.CostUSD
	if filter.ProjectName != "" {
		allProjSummary, err := s.querySummary(ctx, projWhere, projArgs)
		if err == nil {
			projGrandTokens = allProjSummary.TotalTokens
			projGrandCost = allProjSummary.CostUSD
		}
	}
	projects, err := s.queryProjects(ctx, projWhere, projArgs, projGrandTokens, projGrandCost)
	if err != nil {
		return model.DashboardData{}, err
	}

	trend, err := s.queryTrend(ctx, filter.Range, winStart, winEnd, where, args)
	if err != nil {
		return model.DashboardData{}, err
	}

	comparison := s.queryComparison(ctx, filter, nowLocal, summary)
	meta := s.readMeta(ctx)

	return model.DashboardData{
		Filter:      filter,
		WindowStart: winStart,
		WindowEnd:   winEnd,
		Summary:     summary,
		Comparison:  comparison,
		Trend:       trend,
		Models:      models,
		Projects:    projects,
		Meta:        meta,
	}, nil
}

func (s *Store) computeWindow(r model.TimeRange, offset int, nowLocal time.Time) (winStart, winEnd time.Time, startDay, endDay string, startUnix, endUnix int64) {
	if offset > 0 {
		offset = 0
	}
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.loc)
	switch r {
	case model.RangeToday:
		start := todayStart.AddDate(0, 0, offset)
		end := start.AddDate(0, 0, 1)
		return start, end, start.Format("2006-01-02"), end.Format("2006-01-02"), start.Unix(), end.Unix()
	case model.RangeWeek:
		start := mondayOf(todayStart).AddDate(0, 0, offset*7)
		end := start.AddDate(0, 0, 7)
		return start, end, start.Format("2006-01-02"), end.Format("2006-01-02"), start.Unix(), end.Unix()
	case model.RangeMonth:
		monthBase := time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, s.loc)
		start := monthBase.AddDate(0, offset, 0)
		end := start.AddDate(0, 1, 0)
		return start, end, start.Format("2006-01-02"), end.Format("2006-01-02"), start.Unix(), end.Unix()
	default: // RangeAll
		return time.Time{}, time.Time{}, "", "", 0, 0
	}
}

func (s *Store) queryComparison(ctx context.Context, filter model.QueryFilter, nowLocal time.Time, curr model.Summary) model.PeriodComparison {
	if filter.Range == model.RangeAll {
		return model.PeriodComparison{}
	}
	_, _, startDay, endDay, startUnix, endUnix := s.computeWindow(filter.Range, filter.Offset-1, nowLocal)
	prevWhere, prevArgs := buildWhereClause(filter.Provider, filter.Model, filter.ProjectName, startDay, endDay, startUnix, endUnix)

	var prevTokens int64
	var prevCost float64
	q := `SELECT
			COALESCE(SUM(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0),
			COALESCE(SUM(cost_usd), 0)
		FROM usage_events` + prevWhere
	if err := s.db.QueryRowContext(ctx, q, prevArgs...).Scan(&prevTokens, &prevCost); err != nil {
		return model.PeriodComparison{}
	}
	if prevTokens <= 0 && prevCost <= 0 {
		return model.PeriodComparison{}
	}

	comp := model.PeriodComparison{
		HasPrev:     true,
		PrevTokens:  prevTokens,
		PrevCostUSD: prevCost,
		Label:       comparisonLabel(filter.Range, filter.Offset),
	}
	if prevTokens > 0 {
		comp.TokenDeltaPct = float64(curr.TotalTokens-prevTokens) / float64(prevTokens)
	}
	if prevCost > 0.0001 {
		comp.CostDeltaPct = (curr.CostUSD - prevCost) / prevCost
	}
	return comp
}

func comparisonLabel(r model.TimeRange, offset int) string {
	switch r {
	case model.RangeToday:
		if offset == 0 {
			return "较昨日"
		}
		return "较前日"
	case model.RangeWeek:
		if offset == 0 {
			return "较上周"
		}
		return "较前周"
	case model.RangeMonth:
		if offset == 0 {
			return "较上月"
		}
		return "较前月"
	default:
		return ""
	}
}

func buildWhereClause(provider model.Provider, modelName, projectName, startDay, endDay string, startUnix, endUnix int64) (string, []any) {
	var conds []string
	var args []any
	if startDay != "" {
		conds = append(conds, "day_local >= ?")
		args = append(args, startDay)
	}
	if endDay != "" {
		conds = append(conds, "day_local < ?")
		args = append(args, endDay)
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
	if modelName != "" {
		conds = append(conds, "model = ?")
		args = append(args, modelName)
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
		saved := s.Pricing().CacheSavedUSD(modelName, cr)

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

func (s *Store) queryModels(ctx context.Context, where string, args []any, grandTokens int64, grandCost float64) ([]model.ModelStat, error) {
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
		if grandTokens > 0 {
			st.Share = float64(st.TotalTokens) / float64(grandTokens)
		}
		if grandCost > 0 {
			st.CostShare = st.CostUSD / grandCost
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) queryProjects(ctx context.Context, where string, args []any, grandTokens int64, grandCost float64) ([]model.ProjectStat, error) {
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
		if grandTokens > 0 {
			st.Share = float64(st.TotalTokens) / float64(grandTokens)
		}
		if grandCost > 0 {
			st.CostShare = st.CostUSD / grandCost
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

type bucketAggRow struct {
	prov       model.Provider
	modelName  string
	input      int64
	output     int64
	cacheRead  int64
	cacheWrite int64
	reasoning  int64
	cost       float64
	count      int64
}

func (s *Store) queryTrend(ctx context.Context, r model.TimeRange, winStart, winEnd time.Time, where string, args []any) ([]model.TrendBucket, error) {
	switch r {
	case model.RangeToday:
		buckets := make([]model.TrendBucket, 24)
		for h := 0; h < 24; h++ {
			t := winStart.Add(time.Duration(h) * time.Hour)
			buckets[h] = newTrendBucket(fmt.Sprintf("%02d", h), fmt.Sprintf("%02d", h), "hour", t)
		}
		q := `SELECT hour_local, provider, model,
				COALESCE(SUM(input_tokens), 0),
				COALESCE(SUM(output_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_write_tokens), 0),
				COALESCE(SUM(reasoning_tokens), 0),
				COALESCE(SUM(cost_usd), 0),
				COUNT(*)
			FROM usage_events` + where + ` GROUP BY hour_local, provider, model`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var hour int
			var provStr, modelName string
			var agg bucketAggRow
			if err := rows.Scan(&hour, &provStr, &modelName,
				&agg.input, &agg.output, &agg.cacheRead, &agg.cacheWrite,
				&agg.reasoning, &agg.cost, &agg.count); err != nil {
				return nil, err
			}
			agg.prov = model.Provider(provStr)
			agg.modelName = modelName
			if hour >= 0 && hour < 24 {
				addRowToBucket(&buckets[hour], agg)
			}
		}
		finalizeBuckets(buckets)
		return buckets, rows.Err()

	case model.RangeWeek, model.RangeMonth:
		var buckets []model.TrendBucket
		idxByDay := make(map[string]int, 32)
		for d := winStart; d.Before(winEnd); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			idxByDay[key] = len(buckets)
			buckets = append(buckets, newTrendBucket(key, d.Format("01/02"), "day", d))
		}
		q := `SELECT day_local, provider, model,
				COALESCE(SUM(input_tokens), 0),
				COALESCE(SUM(output_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_write_tokens), 0),
				COALESCE(SUM(reasoning_tokens), 0),
				COALESCE(SUM(cost_usd), 0),
				COUNT(*)
			FROM usage_events` + where + ` GROUP BY day_local, provider, model`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var day, provStr, modelName string
			var agg bucketAggRow
			if err := rows.Scan(&day, &provStr, &modelName,
				&agg.input, &agg.output, &agg.cacheRead, &agg.cacheWrite,
				&agg.reasoning, &agg.cost, &agg.count); err != nil {
				return nil, err
			}
			agg.prov = model.Provider(provStr)
			agg.modelName = modelName
			if idx, ok := idxByDay[day]; ok {
				addRowToBucket(&buckets[idx], agg)
			}
		}
		finalizeBuckets(buckets)
		return buckets, rows.Err()

	default: // RangeAll
		q := `SELECT day_local, provider, model,
				COALESCE(SUM(input_tokens), 0),
				COALESCE(SUM(output_tokens), 0),
				COALESCE(SUM(cache_read_tokens), 0),
				COALESCE(SUM(cache_write_tokens), 0),
				COALESCE(SUM(reasoning_tokens), 0),
				COALESCE(SUM(cost_usd), 0),
				COUNT(*)
			FROM usage_events` + where + ` GROUP BY day_local, provider, model ORDER BY day_local ASC`
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		type dayAggRow struct {
			day time.Time
			agg bucketAggRow
		}
		var raw []dayAggRow
		for rows.Next() {
			var dayStr, provStr, modelName string
			var agg bucketAggRow
			if err := rows.Scan(&dayStr, &provStr, &modelName,
				&agg.input, &agg.output, &agg.cacheRead, &agg.cacheWrite,
				&agg.reasoning, &agg.cost, &agg.count); err != nil {
				return nil, err
			}
			d, err := time.ParseInLocation("2006-01-02", dayStr, s.loc)
			if err != nil {
				continue
			}
			agg.prov = model.Provider(provStr)
			agg.modelName = modelName
			raw = append(raw, dayAggRow{day: d, agg: agg})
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
				buckets[i] = newTrendBucket(k, d.Format("01/02"), "day", d)
				idxByKey[k] = i
			}
			for _, r := range raw {
				if idx, ok := idxByKey[r.day.Format("2006-01-02")]; ok {
					addRowToBucket(&buckets[idx], r.agg)
				}
			}
			finalizeBuckets(buckets)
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
				buckets = append(buckets, newTrendBucket(k, w.Format("01/02"), "week", w))
			}
			for _, r := range raw {
				k := mondayOf(r.day).Format("2006-01-02")
				if idx, ok := idxByKey[k]; ok {
					addRowToBucket(&buckets[idx], r.agg)
				}
			}
			finalizeBuckets(buckets)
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
				buckets = append(buckets, newTrendBucket(k, m.Format("2006-01"), "month", m))
			}
			for _, r := range raw {
				k := r.day.Format("2006-01")
				if idx, ok := idxByKey[k]; ok {
					addRowToBucket(&buckets[idx], r.agg)
				}
			}
			finalizeBuckets(buckets)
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

func newTrendBucket(key, label, granularity string, start time.Time) model.TrendBucket {
	return model.TrendBucket{
		Key:            key,
		Label:          label,
		Granularity:    granularity,
		Start:          start,
		ByProvider:     make(map[model.Provider]int64, 3),
		CostByProvider: make(map[model.Provider]float64, 3),
	}
}

func addRowToBucket(b *model.TrendBucket, agg bucketAggRow) {
	tot := agg.input + agg.output + agg.cacheRead + agg.cacheWrite
	b.TotalTokens += tot
	b.InputTokens += agg.input
	b.OutputTokens += agg.output
	b.CacheReadTokens += agg.cacheRead
	b.CacheWriteTokens += agg.cacheWrite
	b.ReasoningTokens += agg.reasoning
	b.CostUSD += agg.cost
	b.EventCount += agg.count
	b.ByProvider[agg.prov] += tot
	b.CostByProvider[agg.prov] += agg.cost

	// Merge into per-bucket model list (may receive multiple days in week/month buckets).
	for i := range b.Models {
		if b.Models[i].Provider == agg.prov && b.Models[i].Model == agg.modelName {
			b.Models[i].TotalTokens += tot
			b.Models[i].CostUSD += agg.cost
			return
		}
	}
	if tot > 0 {
		b.Models = append(b.Models, model.BucketModelStat{
			Provider:    agg.prov,
			Model:       agg.modelName,
			TotalTokens: tot,
			CostUSD:     agg.cost,
		})
	}
}

func finalizeBuckets(buckets []model.TrendBucket) {
	for i := range buckets {
		if len(buckets[i].Models) > 1 {
			sort.Slice(buckets[i].Models, func(a, b int) bool {
				if buckets[i].Models[a].TotalTokens != buckets[i].Models[b].TotalTokens {
					return buckets[i].Models[a].TotalTokens > buckets[i].Models[b].TotalTokens
				}
				return buckets[i].Models[a].Model < buckets[i].Models[b].Model
			})
		}
	}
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

// QueryHeatmap returns a GitHub-style daily token heatmap covering the last N
// calendar weeks (aligned Monday-to-Sunday, ending on filter.Now's local date).
// It respects Provider, Model, and ProjectName filters while ignoring Range/Offset.
func (s *Store) QueryHeatmap(ctx context.Context, filter model.QueryFilter, weeks int) (model.HeatmapData, error) {
	if weeks <= 0 {
		weeks = 26
	}
	now := filter.Now
	if now.IsZero() {
		now = time.Now()
	}
	nowLocal := now.In(s.loc)
	todayStart := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, s.loc)
	curMonday := mondayOf(todayStart)
	startDate := curMonday.AddDate(0, 0, -(weeks-1)*7)
	endExclusive := todayStart.AddDate(0, 0, 1)

	startDay := startDate.Format("2006-01-02")
	endDay := todayStart.Format("2006-01-02")
	endExclusiveDay := endExclusive.Format("2006-01-02")

	byDay, err := s.queryDailyActivity(ctx, filter.Provider, filter.Model, filter.ProjectName, startDay, endExclusiveDay)
	if err != nil {
		return model.HeatmapData{}, err
	}

	var days []model.HeatmapDay
	var nonZero []int64
	var activeDays int
	var peakDay string
	var peakTokens int64

	for d := startDate; !d.After(todayStart); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		item := byDay[key]
		item.Day = key
		item.Date = d
		if item.TotalTokens > 0 {
			activeDays++
			nonZero = append(nonZero, item.TotalTokens)
			if item.TotalTokens > peakTokens {
				peakTokens = item.TotalTokens
				peakDay = key
			}
		}
		days = append(days, item)
	}

	thresholds := computeHeatmapThresholds(nonZero)
	uniformNonZero := len(nonZero) > 0 && nonZero[0] == nonZero[len(nonZero)-1]
	for i := range days {
		days[i].Level = classifyHeatmapLevel(days[i].TotalTokens, thresholds, uniformNonZero)
	}

	curStreak, longestStreak := computeStreaks(days)

	return model.HeatmapData{
		Weeks:         weeks,
		StartDay:      startDay,
		EndDay:        endDay,
		Days:          days,
		ActiveDays:    activeDays,
		CurrentStreak: curStreak,
		LongestStreak: longestStreak,
		PeakDay:       peakDay,
		PeakTokens:    peakTokens,
		Thresholds:    thresholds,
	}, nil
}

// QueryMonthActivity returns daily token totals and intensity levels for every
// active day in the given calendar month (plus up to 7 adjacent leading/trailing
// days shown in a 6-week calendar grid), respecting Provider, Model, and ProjectName.
func (s *Store) QueryMonthActivity(ctx context.Context, filter model.QueryFilter, year int, month time.Month) (map[string]model.HeatmapDay, error) {
	firstOfMonth := time.Date(year, month, 1, 0, 0, 0, 0, s.loc)
	// Include leading/trailing days visible in the Monday-based calendar month grid.
	gridStart := mondayOf(firstOfMonth)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)
	gridEndExclusive := lastOfMonth.AddDate(0, 0, 8)

	byDay, err := s.queryDailyActivity(
		ctx,
		filter.Provider,
		filter.Model,
		filter.ProjectName,
		gridStart.Format("2006-01-02"),
		gridEndExclusive.Format("2006-01-02"),
	)
	if err != nil {
		return nil, err
	}

	var nonZero []int64
	for _, item := range byDay {
		if item.TotalTokens > 0 {
			nonZero = append(nonZero, item.TotalTokens)
		}
	}
	thresholds := computeHeatmapThresholds(nonZero)
	uniformNonZero := len(nonZero) > 0 && nonZero[0] == nonZero[len(nonZero)-1]
	for k, item := range byDay {
		if d, perr := time.ParseInLocation("2006-01-02", k, s.loc); perr == nil {
			item.Date = d
		}
		item.Level = classifyHeatmapLevel(item.TotalTokens, thresholds, uniformNonZero)
		byDay[k] = item
	}
	return byDay, nil
}

func (s *Store) queryDailyActivity(ctx context.Context, provider model.Provider, modelName, projectName, startDay, endExclusiveDay string) (map[string]model.HeatmapDay, error) {
	where, args := buildWhereClause(provider, modelName, projectName, startDay, endExclusiveDay, 0, 0)
	q := `SELECT day_local,
			COALESCE(SUM(input_tokens), 0),
			COALESCE(SUM(output_tokens), 0),
			COALESCE(SUM(cache_read_tokens), 0),
			COALESCE(SUM(cache_write_tokens), 0),
			COALESCE(SUM(reasoning_tokens), 0),
			COALESCE(SUM(cost_usd), 0),
			COUNT(*),
			COUNT(DISTINCT session_id)
		FROM usage_events` + where + `
		GROUP BY day_local
		ORDER BY day_local ASC`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]model.HeatmapDay)
	for rows.Next() {
		var d model.HeatmapDay
		if err := rows.Scan(
			&d.Day,
			&d.InputTokens,
			&d.OutputTokens,
			&d.CacheReadTokens,
			&d.CacheWriteTokens,
			&d.ReasoningTokens,
			&d.CostUSD,
			&d.Requests,
			&d.Sessions,
		); err != nil {
			return nil, err
		}
		d.TotalTokens = d.InputTokens + d.OutputTokens + d.CacheReadTokens + d.CacheWriteTokens
		out[d.Day] = d
	}
	return out, rows.Err()
}

// computeHeatmapThresholds computes 4 intensity cutoffs from non-zero daily totals
// using quantiles (P25 / P50 / P78) so a single extreme spike day never flattens
// all normal active days into the palest shade.
func computeHeatmapThresholds(nonZero []int64) [4]int64 {
	if len(nonZero) == 0 {
		return [4]int64{}
	}
	sort.Slice(nonZero, func(i, j int) bool { return nonZero[i] < nonZero[j] })
	c1 := quantileInt64(nonZero, 0.25)
	c2 := quantileInt64(nonZero, 0.50)
	c3 := quantileInt64(nonZero, 0.78)
	return [4]int64{1, c1, c2, c3}
}

func quantileInt64(sorted []int64, p float64) int64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= n {
		return sorted[n-1]
	}
	frac := pos - float64(lo)
	return int64(float64(sorted[lo]) + frac*float64(sorted[hi]-sorted[lo]))
}

func classifyHeatmapLevel(tokens int64, thresholds [4]int64, uniformNonZero bool) int {
	if tokens <= 0 {
		return 0
	}
	if uniformNonZero {
		return 3
	}
	switch {
	case tokens <= thresholds[1]:
		return 1
	case tokens <= thresholds[2]:
		return 2
	case tokens <= thresholds[3]:
		return 3
	default:
		return 4
	}
}

func computeStreaks(days []model.HeatmapDay) (current, longest int) {
	run := 0
	for _, d := range days {
		if d.TotalTokens > 0 {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	if len(days) == 0 {
		return 0, longest
	}
	// Current streak counts backwards from today; if today has 0 so far,
	// preserve an ongoing streak that was active through yesterday.
	idx := len(days) - 1
	if days[idx].TotalTokens == 0 && idx > 0 && days[idx-1].TotalTokens > 0 {
		idx--
	}
	for idx >= 0 && days[idx].TotalTokens > 0 {
		current++
		idx--
	}
	return current, longest
}
