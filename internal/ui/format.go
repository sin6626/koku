package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sin6626/koku/internal/model"
)

// FormatTokens formats token counts compactly with consistent decimal precision.
func FormatTokens(n int64) string {
	if n < 0 {
		return "-" + FormatTokens(-n)
	}
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 100_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.2fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// FormatAxisTokens formats compact Y-axis labels without noisy trailing zeros.
func FormatAxisTokens(v float64) string {
	if v <= 0 {
		return "0"
	}
	switch {
	case v >= 1e9:
		return trimDotZero(fmt.Sprintf("%.1f", v/1e9)) + "B"
	case v >= 1e6:
		return trimDotZero(fmt.Sprintf("%.1f", v/1e6)) + "M"
	case v >= 1e3:
		return trimDotZero(fmt.Sprintf("%.0f", v/1e3)) + "K"
	default:
		return fmt.Sprintf("%.0f", v)
	}
}

// FormatUSD formats a USD dollar value with thousands separators and 2 decimals.
func FormatUSD(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) < 0.005 {
		return "$0.00"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	raw := fmt.Sprintf("%.2f", v)
	parts := strings.SplitN(raw, ".", 2)
	intPart := addCommas(parts[0])
	if neg {
		return "-$" + intPart + "." + parts[1]
	}
	return "$" + intPart + "." + parts[1]
}

// FormatPercent formats a [0..1] ratio as a percentage string.
func FormatPercent(ratio float64) string {
	if ratio <= 0 || math.IsNaN(ratio) {
		return "0.0%"
	}
	if ratio > 1 {
		ratio = 1
	}
	return fmt.Sprintf("%.1f%%", ratio*100)
}

// FormatDeltaPercent formats a signed period-over-period change ratio (e.g. +12.1%, -18.4%).
func FormatDeltaPercent(delta float64) string {
	if math.IsNaN(delta) || math.IsInf(delta, 0) {
		return ""
	}
	pct := delta * 100
	if math.Abs(pct) < 0.05 {
		return "0.0%"
	}
	if pct > 999.9 {
		return ">+999%"
	}
	if pct > 0 {
		return fmt.Sprintf("+%.1f%%", pct)
	}
	return fmt.Sprintf("%.1f%%", pct)
}

// FormatCount formats an integer with thousands separators.
func FormatCount(n int64) string {
	if n < 0 {
		return "-" + addCommas(fmt.Sprintf("%d", -n))
	}
	return addCommas(fmt.Sprintf("%d", n))
}

// FormatPeriodLabel formats a concise, human-friendly label for the date stepper
// and summary export (e.g. "今天 (11/29)", "昨天 (11/28)", "本周 (11/23–11/29)", "2026年11月").
func FormatPeriodLabel(r model.TimeRange, offset int, now time.Time) string {
	if offset > 0 {
		offset = 0
	}
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch r {
	case model.RangeToday:
		target := todayStart.AddDate(0, 0, offset)
		switch offset {
		case 0:
			return fmt.Sprintf("今天 (%s)", target.Format("01/02"))
		case -1:
			return fmt.Sprintf("昨天 (%s)", target.Format("01/02"))
		case -2:
			return fmt.Sprintf("前天 (%s)", target.Format("01/02"))
		default:
			if target.Year() != todayStart.Year() {
				return fmt.Sprintf("%s (%s)", target.Format("2006/01/02"), weekdayZH(target.Weekday()))
			}
			return fmt.Sprintf("%s (%s)", target.Format("01/02"), weekdayZH(target.Weekday()))
		}
	case model.RangeWeek:
		wd := int(todayStart.Weekday())
		if wd == 0 {
			wd = 7
		}
		monday := todayStart.AddDate(0, 0, -(wd-1)+offset*7)
		sunday := monday.AddDate(0, 0, 6)
		span := fmt.Sprintf("%s–%s", monday.Format("01/02"), sunday.Format("01/02"))
		switch offset {
		case 0:
			return fmt.Sprintf("本周 (%s)", span)
		case -1:
			return fmt.Sprintf("上周 (%s)", span)
		default:
			if monday.Year() != todayStart.Year() {
				return fmt.Sprintf("%d年 %s", monday.Year(), span)
			}
			return span
		}
	case model.RangeMonth:
		m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).AddDate(0, offset, 0)
		return fmt.Sprintf("%d年%d月", m.Year(), int(m.Month()))
	default:
		return "全部时段"
	}
}

// FormatBucketDetailTitle formats a precise time title for chart hover tooltips.
func FormatBucketDetailTitle(b model.TrendBucket) string {
	switch b.Granularity {
	case "hour":
		h := b.Start.Hour()
		return fmt.Sprintf("%s %02d:00–%02d:59", b.Start.Format("01/02"), h, h)
	case "day":
		return fmt.Sprintf("%s (%s)", b.Start.Format("2006-01-02"), weekdayZH(b.Start.Weekday()))
	case "week":
		end := b.Start.AddDate(0, 0, 6)
		return fmt.Sprintf("%s–%s (周)", b.Start.Format("2006/01/02"), end.Format("01/02"))
	case "month":
		return fmt.Sprintf("%d年%d月", b.Start.Year(), int(b.Start.Month()))
	default:
		return b.Label
	}
}

func weekdayZH(w time.Weekday) string {
	switch w {
	case time.Sunday:
		return "周日"
	case time.Monday:
		return "周一"
	case time.Tuesday:
		return "周二"
	case time.Wednesday:
		return "周三"
	case time.Thursday:
		return "周四"
	case time.Friday:
		return "周五"
	case time.Saturday:
		return "周六"
	default:
		return ""
	}
}

func addCommas(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	var b strings.Builder
	rem := n % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < n; i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func trimDotZero(s string) string {
	return strings.TrimSuffix(s, ".0")
}
