package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/sin6626/koku/internal/model"
)

func TestFormatters(t *testing.T) {
	if got := FormatTokens(0); got != "0" {
		t.Errorf("FormatTokens(0) = %q", got)
	}
	if got := FormatTokens(950); got != "950" {
		t.Errorf("FormatTokens(950) = %q", got)
	}
	if got := FormatTokens(258_820_000); got != "258.8M" {
		t.Errorf("FormatTokens(258.82M) = %q", got)
	}
	if got := FormatTokens(15_330_000_000); got != "15.33B" {
		t.Errorf("FormatTokens(15.33B) = %q", got)
	}

	if got := FormatUSD(0); got != "$0.00" {
		t.Errorf("FormatUSD(0) = %q", got)
	}
	if got := FormatUSD(62.22); got != "$62.22" {
		t.Errorf("FormatUSD(62.22) = %q", got)
	}
	if got := FormatUSD(9115.23); got != "$9,115.23" {
		t.Errorf("FormatUSD(9115.23) = %q", got)
	}
	if got := FormatUSD(1234567.89); got != "$1,234,567.89" {
		t.Errorf("FormatUSD(1234567.89) = %q", got)
	}

	if got := FormatPercent(0.9494); got != "94.9%" {
		t.Errorf("FormatPercent = %q", got)
	}
	if got := FormatCount(42152); got != "42,152" {
		t.Errorf("FormatCount = %q", got)
	}
	if got := FormatDeltaPercent(-0.184); got != "-18.4%" {
		t.Errorf("FormatDeltaPercent(-0.184) = %q", got)
	}
	if got := FormatDeltaPercent(0.121); got != "+12.1%" {
		t.Errorf("FormatDeltaPercent(0.121) = %q", got)
	}
	if got := FormatDeltaPercent(0.0001); got != "0.0%" {
		t.Errorf("FormatDeltaPercent(0.0001) = %q", got)
	}
}

func TestFormatPeriodLabelAndBucketDetail(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	// Sunday 2026-11-29
	now := time.Date(2026, 11, 29, 17, 30, 0, 0, loc)

	cases := []struct {
		r      model.TimeRange
		offset int
		want   string
	}{
		{model.RangeToday, 0, "今天 (11/29)"},
		{model.RangeToday, -1, "昨天 (11/28)"},
		{model.RangeToday, -2, "前天 (11/27)"},
		{model.RangeToday, -4, "11/25 (周三)"},
		{model.RangeWeek, 0, "本周 (11/23–11/29)"},
		{model.RangeWeek, -1, "上周 (11/16–11/22)"},
		{model.RangeMonth, 0, "2026年11月"},
		{model.RangeMonth, -1, "2026年10月"},
		{model.RangeAll, 0, "全部时段"},
	}
	for _, tc := range cases {
		if got := FormatPeriodLabel(tc.r, tc.offset, now); got != tc.want {
			t.Errorf("FormatPeriodLabel(%s, %d) = %q, want %q", tc.r, tc.offset, got, tc.want)
		}
	}

	hb := model.TrendBucket{Granularity: "hour", Start: time.Date(2026, 11, 29, 2, 0, 0, 0, loc)}
	if got := FormatBucketDetailTitle(hb); got != "11/29 02:00–02:59" {
		t.Errorf("FormatBucketDetailTitle(hour) = %q", got)
	}
	db := model.TrendBucket{Granularity: "day", Start: time.Date(2026, 11, 28, 0, 0, 0, 0, loc)}
	if got := FormatBucketDetailTitle(db); got != "2026-11-28 (周六)" {
		t.Errorf("FormatBucketDetailTitle(day) = %q", got)
	}
}

func TestBuildSummaryText(t *testing.T) {
	data := model.DashboardData{
		Filter: model.QueryFilter{
			Range:       model.RangeToday,
			Provider:    model.ProviderAntigravity,
			Model:       "gemini-4-neon-high",
			ProjectName: "koku",
		},
		Summary: model.Summary{
			TotalTokens:      1_500_000,
			InputTokens:      100_000,
			OutputTokens:     50_000,
			CacheReadTokens:  1_300_000,
			CacheWriteTokens: 50_000,
			CostUSD:          2.45,
			CacheHitRate:     0.896,
			CacheSavedUSD:    2.34,
			EventCount:       18,
			SessionCount:     2,
		},
		Comparison: model.PeriodComparison{
			HasPrev:       true,
			PrevTokens:    2_000_000,
			PrevCostUSD:   3.00,
			TokenDeltaPct: -0.25,
			CostDeltaPct:  -0.1833,
			Label:         "较昨日",
		},
		Models: []model.ModelStat{
			{Provider: model.ProviderAntigravity, Model: "gemini-4-neon-high", TotalTokens: 1_500_000, CostUSD: 2.45},
		},
		Projects: []model.ProjectStat{
			{ProjectName: "koku", TotalTokens: 1_500_000, CostUSD: 2.45},
		},
	}

	got := BuildSummaryText(data, "今天 (11/29)")
	for _, want := range []string{
		"# Koku AI 用量摘要 — 今天 (11/29)",
		"源头: Antigravity · 模型: gemini-4-neon-high · 项目: koku",
		"1.50M tokens",
		"较昨日 -25.0%",
		"$2.45",
		"gemini-4-neon-high",
		"koku",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("BuildSummaryText missing %q in:\n%s", want, got)
		}
	}
}

func TestPlatformShortcutAndThemeTooltips(t *testing.T) {
	if got := shortcutLabel("darwin", "C", false); got != "⌘C" {
		t.Errorf("darwin C = %q, want ⌘C", got)
	}
	if got := shortcutLabel("darwin", "R", true); got != "⇧⌘R" {
		t.Errorf("darwin Shift+R = %q, want ⇧⌘R", got)
	}
	if got := shortcutLabel("windows", "C", false); got != "Ctrl+C" {
		t.Errorf("windows C = %q, want Ctrl+C", got)
	}
	if got := shortcutLabel("windows", "R", true); got != "Ctrl+Shift+R" {
		t.Errorf("windows Shift+R = %q, want Ctrl+Shift+R", got)
	}
	if got := systemAppearanceTooltip("darwin"); got != "跟随 macOS 系统外观" {
		t.Errorf("darwin tip = %q", got)
	}
	if got := systemAppearanceTooltip("windows"); got != "跟随 Windows 系统外观" {
		t.Errorf("windows tip = %q", got)
	}
	if got := systemAppearanceTooltip("linux"); got != "跟随系统外观" {
		t.Errorf("linux tip = %q", got)
	}
}
