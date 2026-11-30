package ui

import (
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/config"
	"github.com/sin6626/koku/internal/model"
)

func TestBuildCalendarMonthGridAndBoundaries(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	// Monday 2026-11-30
	today := time.Date(2026, 11, 30, 12, 0, 0, 0, loc)

	// November 2026 starts on Sunday (Nov 1) and ends on Monday (Nov 30).
	// Monday-first grid: Mon Oct 26 .. Sun Dec 6 = 42 days (6 full weeks).
	cells := BuildCalendarMonthGrid(2026, time.November, today)
	if len(cells) != 42 {
		t.Fatalf("Nov 2026 grid len = %d, want 42", len(cells))
	}
	if cells[0].DayKey != "2026-10-26" || cells[0].InMonth {
		t.Errorf("first cell = %+v, want 2026-10-26 out-of-month", cells[0])
	}
	if cells[6].DayKey != "2026-11-01" || !cells[6].InMonth {
		t.Errorf("cell[6] = %+v, want 2026-11-01 in-month", cells[6])
	}
	// Nov 30 is cell index 35 (Mon of last row)
	nov30 := cells[35]
	if nov30.DayKey != "2026-11-30" || !nov30.IsToday || nov30.IsFuture {
		t.Errorf("Nov 30 cell = %+v, want IsToday=true IsFuture=false", nov30)
	}
	// Dec 1..Dec 6 must be marked IsFuture
	for i := 36; i < len(cells); i++ {
		if !cells[i].IsFuture {
			t.Errorf("cell[%d] (%s) should be IsFuture=true", i, cells[i].DayKey)
		}
	}

	// Next-month navigation guard
	if CanNavigateNextMonth(2026, time.November, today) {
		t.Error("should not allow navigating past current month (Nov 2026)")
	}
	if !CanNavigateNextMonth(2026, time.October, today) {
		t.Error("should allow navigating forward from Oct 2026 to Nov 2026")
	}
	if !CanNavigateNextMonth(2025, time.December, today) {
		t.Error("should allow navigating forward from Dec 2025")
	}

	// PeriodOffsetForDate checks
	yday := time.Date(2026, 11, 29, 0, 0, 0, 0, loc) // Sunday of previous calendar week!
	if got := PeriodOffsetForDate(model.RangeToday, yday, today); got != -1 {
		t.Errorf("RangeToday offset for yesterday = %d, want -1", got)
	}
	if got := PeriodOffsetForDate(model.RangeWeek, yday, today); got != -1 {
		t.Errorf("RangeWeek offset for Sunday before Monday today = %d, want -1", got)
	}
	if got := PeriodOffsetForDate(model.RangeMonth, time.Date(2026, 9, 15, 0, 0, 0, 0, loc), today); got != -2 {
		t.Errorf("RangeMonth offset for Sep 2026 = %d, want -2", got)
	}
	// Future date must clamp to 0
	if got := PeriodOffsetForDate(model.RangeToday, time.Date(2026, 12, 5, 0, 0, 0, 0, loc), today); got != 0 {
		t.Errorf("future date offset = %d, want 0", got)
	}

	// IsDateInSelectedPeriod checks
	if !IsDateInSelectedPeriod(model.RangeWeek, -1, yday, today) {
		t.Error("2026-11-29 should be inside previous week (offset=-1)")
	}
	if IsDateInSelectedPeriod(model.RangeWeek, 0, yday, today) {
		t.Error("2026-11-29 should NOT be inside current week starting 2026-11-30")
	}
}

func TestHeatmapLayoutAndHitTest(t *testing.T) {
	for _, tc := range []struct {
		width float32
		weeks int
	}{
		{760, 26},
		{906, 26},
		{1300, 26},
		{760, 52},
		{906, 52},
		{1300, 52},
	} {
		lay := computeHeatmapLayout(tc.width, tc.weeks)
		if lay.gridX+lay.gridW > tc.width+0.5 {
			t.Errorf("w=%.0f weeks=%d overflowed canvas: gridX=%.1f gridW=%.1f", tc.width, tc.weeks, lay.gridX, lay.gridW)
		}
		if lay.cell < 4 || lay.canvasH < 60 {
			t.Errorf("w=%.0f weeks=%d degenerate layout: %+v", tc.width, tc.weeks, lay)
		}

		// Hit-test every valid day center and reject future slots
		totalDays := (tc.weeks-1)*7 + 3
		for _, idx := range []int{0, 6, 7, totalDays / 2, totalDays - 1} {
			r := lay.cellRect(0, 0, idx)
			got := lay.hitTest(r.X+r.W/2, r.Y+r.H/2, totalDays)
			if got != idx {
				t.Errorf("w=%.0f weeks=%d hitTest(center of %d) = %d", tc.width, tc.weeks, idx, got)
			}
		}
		// Future slot beyond totalDays must return -1
		futRect := lay.cellRect(0, 0, totalDays)
		if got := lay.hitTest(futRect.X+futRect.W/2, futRect.Y+futRect.H/2, totalDays); got != -1 {
			t.Errorf("future cell hitTest = %d, want -1", got)
		}
	}
}

func TestCalendarPopoverAndHeatmapUIInteractions(t *testing.T) {
	now := time.Now()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	curMon := mondayOfLocal(todayStart)
	startDate := curMon.AddDate(0, 0, -25*7)

	var hmDays []model.HeatmapDay
	for d := startDate; !d.After(todayStart); d = d.AddDate(0, 0, 1) {
		var tok int64
		var lvl int
		if d.Equal(todayStart) || d.Equal(todayStart.AddDate(0, 0, -1)) {
			tok = 500_000
			lvl = 3
		}
		hmDays = append(hmDays, model.HeatmapDay{
			Day:         d.Format("2006-01-02"),
			Date:        d,
			TotalTokens: tok,
			CostUSD:     1.25,
			Requests:    12,
			Level:       lvl,
		})
	}

	d := &Dashboard{
		themeMode:           config.ThemeDark,
		rangeMode:           model.RangeToday,
		modelsSort:          sortTokens,
		projectsSort:        sortTokens,
		hoverBucket:         -1,
		lastHoverBucket:     -1,
		heatmapWeeks:        26,
		hoverHeatmapIdx:     -1,
		lastHoverHeatmapIdx: -1,
		hasData:             true,
		calendarActivity: map[string]model.HeatmapDay{
			todayStart.Format("2006-01-02"):                {Day: todayStart.Format("2006-01-02"), TotalTokens: 500_000, Level: 3},
			todayStart.AddDate(0, 0, -1).Format("2006-01-02"): {Day: todayStart.AddDate(0, 0, -1).Format("2006-01-02"), TotalTokens: 500_000, Level: 2},
		},
		heatmap: model.HeatmapData{
			Weeks:         26,
			StartDay:      startDate.Format("2006-01-02"),
			EndDay:        todayStart.Format("2006-01-02"),
			Days:          hmDays,
			ActiveDays:    2,
			CurrentStreak: 2,
			LongestStreak: 2,
			PeakDay:       todayStart.Format("2006-01-02"),
			PeakTokens:    500_000,
		},
		data: model.DashboardData{
			Summary: model.Summary{TotalTokens: 500_000, CostUSD: 1.25, EventCount: 12, SessionCount: 2},
		},
	}

	tt := mygoui.NewTester(d.View, 980, 720)

	// 1. Click center date label -> opens Calendar Popover (must NOT jump directly to yesterday!)
	todayLabel := FormatPeriodLabel(model.RangeToday, 0, now)
	if err := tt.Click(todayLabel); err != nil {
		t.Fatalf("click date trigger %q failed: %v", todayLabel, err)
	}
	tt.Advance(120 * time.Millisecond)
	if !d.calendarOpen {
		t.Fatal("expected calendar popover to open when clicking date label")
	}
	if d.periodOffset != 0 {
		t.Fatalf("clicking date label must NOT change periodOffset, got %d", d.periodOffset)
	}
	if !tt.HasText("昨天") || !tt.HasText("前天") {
		t.Fatalf("calendar popover missing quick-jump buttons, texts=%v", tt.Texts())
	}

	// 2. Press Escape -> closes Calendar Popover cleanly
	tt.Key(0, mygoui.KeyEscape)
	tt.Advance(120 * time.Millisecond)
	if d.calendarOpen {
		t.Fatal("expected Escape to close calendar popover")
	}

	// 3. Re-open Calendar Popover and pick "昨天" -> jumps to offset -1 and closes popover
	if err := tt.Click(todayLabel); err != nil {
		t.Fatalf("re-open calendar failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if err := tt.Click("昨天"); err != nil {
		t.Fatalf("click 昨天 in calendar failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if d.calendarOpen {
		t.Fatal("expected clicking 昨天 to close calendar popover")
	}
	if d.periodOffset != -1 {
		t.Fatalf("expected periodOffset -1 after clicking 昨天, got %d", d.periodOffset)
	}

	// 4. Scroll main dashboard area down to reveal the GitHub-style heatmap card
	tt.Scroll(490, 260, 0, 420)
	tt.Advance(120 * time.Millisecond)

	// Verify heatmap span toggle (半年 -> 全年 -> 半年)
	if err := tt.Click("全年"); err != nil {
		t.Fatalf("click 全年 failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if d.heatmapWeeks != 52 {
		t.Fatalf("expected heatmapWeeks 52 after clicking 全年, got %d", d.heatmapWeeks)
	}
	if err := tt.Click("半年"); err != nil {
		t.Fatalf("click 半年 failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if d.heatmapWeeks != 26 {
		t.Fatalf("expected heatmapWeeks 26 after clicking 半年, got %d", d.heatmapWeeks)
	}

	// Hover inside heatmap canvas and then move away
	tt.Move(490, 560)
	tt.Advance(80 * time.Millisecond)
	tt.Move(10, 10)

	// 5. Settle all springs and confirm zero idle frame spinning
	tt.Advance(2 * time.Second)
	if tt.FramePending() {
		t.Fatal("dashboard with calendar & heatmap must not spin frames at rest")
	}
}
