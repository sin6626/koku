package ui

import (
	"math"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
	"github.com/sin6626/koku/internal/config"
	"github.com/sin6626/koku/internal/model"
)

func TestSpringPresetsParameters(t *testing.T) {
	presets := []struct {
		name      string
		anim      mygoui.Animation
		dur       time.Duration
		bounce    float64
		oklab     bool
		nonMotion bool
	}{
		{"SpringSnappy", SpringSnappy, 220 * time.Millisecond, 0.08, false, false},
		{"SpringSnappyColor", SpringSnappyColor, 220 * time.Millisecond, 0.08, true, true},
		{"SpringSmooth", SpringSmooth, 380 * time.Millisecond, 0.0, true, false},
		{"SpringSmoothColor", SpringSmoothColor, 380 * time.Millisecond, 0.0, true, true},
		{"SpringGentle", SpringGentle, 320 * time.Millisecond, 0.14, false, false},
	}

	for _, tc := range presets {
		t.Run(tc.name, func(t *testing.T) {
			if tc.anim.Duration != 0 {
				t.Fatalf("%s must use spring physics (Animation.Duration=0), got %v", tc.name, tc.anim.Duration)
			}
			if tc.anim.Spring.Stiffness != 0 || tc.anim.Spring.Damping != 0 {
				t.Fatalf("%s must not mix Stiffness/Damping with Duration/Bounce", tc.name)
			}
			if tc.anim.Spring.Duration != tc.dur {
				t.Fatalf("%s Duration = %v, want %v", tc.name, tc.anim.Spring.Duration, tc.dur)
			}
			if tc.anim.Spring.Bounce != tc.bounce {
				t.Fatalf("%s Bounce = %v, want %v", tc.name, tc.anim.Spring.Bounce, tc.bounce)
			}
			if tc.anim.Oklab != tc.oklab {
				t.Fatalf("%s Oklab = %v, want %v", tc.name, tc.anim.Oklab, tc.oklab)
			}
			if tc.anim.NonMotion != tc.nonMotion {
				t.Fatalf("%s NonMotion = %v, want %v", tc.name, tc.anim.NonMotion, tc.nonMotion)
			}

			// Verify MyGo spring solver accepts the configuration without panicking
			// and settles well within a bounded duration.
			settle := tc.anim.Spring.SettleTime()
			if settle <= 0 || settle >= 2*time.Second {
				t.Fatalf("%s SettleTime = %v, want (0, 2s)", tc.name, settle)
			}
			end := tc.anim.Spring.Progress(settle)
			if math.Abs(end-1.0) > 0.01 {
				t.Fatalf("%s Progress(settle) = %v, want ~1.0", tc.name, end)
			}
		})
	}
}

func TestSpringInterpolationCurves(t *testing.T) {
	if p0 := SpringSmooth.Spring.Progress(0); p0 != 0 {
		t.Fatalf("Smooth Progress(0) = %v, want 0", p0)
	}

	// Smooth (Bounce=0.0) must be critically damped without overshoot.
	var smoothPeak float64
	for ms := 0; ms <= 1200; ms += 10 {
		p := SpringSmooth.Spring.Progress(time.Duration(ms) * time.Millisecond)
		if p > smoothPeak {
			smoothPeak = p
		}
	}
	if smoothPeak > 1.001 {
		t.Fatalf("Smooth spring overshot target: peak=%v", smoothPeak)
	}

	// Snappy (0.08) and Gentle (0.14) should gently overshoot, with Gentle > Snappy.
	samplePeak := func(s mygoui.SpringOptions) float64 {
		var peak float64
		for ms := 0; ms <= 1200; ms += 5 {
			if p := s.Progress(time.Duration(ms) * time.Millisecond); p > peak {
				peak = p
			}
		}
		return peak
	}
	snappyPeak := samplePeak(SpringSnappy.Spring)
	gentlePeak := samplePeak(SpringGentle.Spring)
	if snappyPeak <= 1.0 {
		t.Fatalf("Snappy spring expected subtle overshoot > 1.0, got %v", snappyPeak)
	}
	if gentlePeak <= snappyPeak {
		t.Fatalf("Gentle peak (%v) should exceed Snappy peak (%v)", gentlePeak, snappyPeak)
	}
}

func TestAnimateToAndPaletteSettleWithoutSpinning(t *testing.T) {
	dark := false
	barTarget := float32(25)
	var (
		gotBar float32
		gotBg  mygoui.Color
	)

	tt := mygoui.NewTester(func(c *mygoui.Context) {
		_, targetPal := BuildTheme(dark)
		root := mygoui.Column(c.Key("test-root")).Fill()
		pal := animatePalette(root, targetPal)
		gotBg = pal.Canvas
		gotBar = root.AnimateTo("bar", barTarget, SpringSmooth)
		root.Background(pal.Canvas).Children(func() {
			mygoui.Box(c.Key("bar-box")).WidthPercent(clampPercent(gotBar)).Height(6)
		})
	}, 400, 200)

	// First frame starts directly at initial targets with no pending animation frames.
	if gotBar != 25 {
		t.Fatalf("initial bar = %v, want 25", gotBar)
	}
	_, lightPal := BuildTheme(false)
	_, darkPal := BuildTheme(true)
	if gotBg != lightPal.Canvas {
		t.Fatalf("initial canvas = %v, want light %v", gotBg, lightPal.Canvas)
	}

	// Trigger Smooth bar width change + Oklab theme color transition.
	dark = true
	barTarget = 80
	tt.Frame()
	if !tt.FramePending() {
		t.Fatal("expected pending animation frames after state change")
	}

	// Mid-flight sample should lie strictly between start and target.
	tt.Advance(140 * time.Millisecond)
	if gotBar <= 25 || gotBar >= 80 {
		t.Fatalf("mid-flight bar = %v, want strictly between 25 and 80", gotBar)
	}
	if gotBg == lightPal.Canvas || gotBg == darkPal.Canvas {
		t.Fatalf("mid-flight Oklab canvas = %v, expected intermediate color", gotBg)
	}

	// After 2 seconds, all springs must settle completely with zero idle redraws.
	tt.Advance(2 * time.Second)
	if math.Abs(float64(gotBar-80)) > 0.05 {
		t.Fatalf("settled bar = %v, want 80", gotBar)
	}
	if gotBg != darkPal.Canvas {
		t.Fatalf("settled canvas = %v, want dark %v", gotBg, darkPal.Canvas)
	}
	if tt.FramePending() {
		t.Fatal("animation must not keep frames pending once settled")
	}

	// ReduceMotion: motion values jump immediately while NonMotion Oklab colors still animate.
	tt.SetPreferences(mygoui.Preferences{ReduceMotion: true})
	dark = false
	barTarget = 40
	tt.Frame()
	if gotBar != 40 {
		t.Fatalf("under ReduceMotion, bar should jump immediately to 40, got %v", gotBar)
	}
	tt.Advance(120 * time.Millisecond)
	if gotBg == darkPal.Canvas || gotBg == lightPal.Canvas {
		t.Fatalf("under ReduceMotion, SpringSmoothColor should still animate Oklab color, got %v", gotBg)
	}
	tt.Advance(2 * time.Second)
	if gotBg != lightPal.Canvas {
		t.Fatalf("settled light canvas = %v, want %v", gotBg, lightPal.Canvas)
	}
	if tt.FramePending() {
		t.Fatal("ReduceMotion color transition must settle with no pending frames")
	}
}

func TestDashboardMotionInteractionsAndIdleRest(t *testing.T) {
	now := time.Now()
	d := &Dashboard{
		themeMode:       config.ThemeLight,
		rangeMode:       model.RangeWeek,
		modelsSort:      sortTokens,
		projectsSort:    sortTokens,
		hoverBucket:     -1,
		lastHoverBucket: -1,
		hasData:         true,
		data: model.DashboardData{
			Summary: model.Summary{
				TotalTokens:      320_000,
				InputTokens:      80_000,
				OutputTokens:     40_000,
				CacheReadTokens:  180_000,
				CacheWriteTokens: 20_000,
				CostUSD:          4.25,
				CacheHitRate:     0.69,
				CacheSavedUSD:    2.10,
				EventCount:       42,
				SessionCount:     6,
			},
			Comparison: model.PeriodComparison{
				HasPrev:       true,
				PrevTokens:    400_000,
				PrevCostUSD:   5.00,
				TokenDeltaPct: -0.20,
				CostDeltaPct:  -0.15,
				Label:         "较上周",
			},
			Trend: []model.TrendBucket{
				{
					Label:            "11/23",
					Granularity:      "day",
					Start:            now.AddDate(0, 0, -2),
					TotalTokens:      120_000,
					InputTokens:      30_000,
					OutputTokens:     15_000,
					CacheReadTokens:  65_000,
					CacheWriteTokens: 10_000,
					CostUSD:          1.50,
					EventCount:       16,
					ByProvider: map[model.Provider]int64{
						model.ProviderClaude: 90_000,
						model.ProviderCodex:  30_000,
					},
					Models: []model.BucketModelStat{
						{Provider: model.ProviderClaude, Model: "claude-sonnet-4-5", TotalTokens: 90_000, CostUSD: 1.10},
						{Provider: model.ProviderCodex, Model: "gpt-6.2-astra", TotalTokens: 30_000, CostUSD: 0.40},
					},
				},
				{
					Label:            "11/24",
					Granularity:      "day",
					Start:            now.AddDate(0, 0, -1),
					TotalTokens:      200_000,
					InputTokens:      50_000,
					OutputTokens:     25_000,
					CacheReadTokens:  115_000,
					CacheWriteTokens: 10_000,
					CostUSD:          2.75,
					EventCount:       26,
					ByProvider: map[model.Provider]int64{
						model.ProviderClaude:      110_000,
						model.ProviderCodex:       60_000,
						model.ProviderAntigravity: 30_000,
					},
					Models: []model.BucketModelStat{
						{Provider: model.ProviderClaude, Model: "claude-sonnet-4-5", TotalTokens: 110_000, CostUSD: 1.50},
						{Provider: model.ProviderCodex, Model: "gpt-6.2-astra", TotalTokens: 60_000, CostUSD: 0.85},
						{Provider: model.ProviderAntigravity, Model: "gemini-4-neon-high", TotalTokens: 30_000, CostUSD: 0.40},
					},
				},
			},
			Models: []model.ModelStat{
				{
					Provider:         model.ProviderClaude,
					Model:            "claude-sonnet-4-5",
					TotalTokens:      200_000,
					InputTokens:      50_000,
					OutputTokens:     25_000,
					CacheReadTokens:  110_000,
					CacheWriteTokens: 15_000,
					CostUSD:          2.80,
					Share:            0.625,
					CostShare:        0.659,
					EventCount:       24,
				},
				{
					Provider:         model.ProviderCodex,
					Model:            "gpt-6.2-astra",
					TotalTokens:      120_000,
					InputTokens:      30_000,
					OutputTokens:     15_000,
					CacheReadTokens:  70_000,
					CacheWriteTokens: 5_000,
					CostUSD:          1.45,
					Share:            0.375,
					CostShare:        0.341,
					EventCount:       18,
				},
			},
			Projects: []model.ProjectStat{
				{
					ProjectName:      "koku",
					TotalTokens:      320_000,
					InputTokens:      80_000,
					OutputTokens:     40_000,
					CacheReadTokens:  180_000,
					CacheWriteTokens: 20_000,
					CostUSD:          4.25,
					Share:            1.0,
					CostShare:        1.0,
					ByProvider: map[model.Provider]int64{
						model.ProviderClaude:      200_000,
						model.ProviderCodex:       90_000,
						model.ProviderAntigravity: 30_000,
					},
				},
			},
		},
	}

	tt := mygoui.NewTester(d.View, 980, 720)

	// 1. Snappy: switch time range, step backward, and switch provider pill
	if err := tt.Click("月"); err != nil {
		t.Fatalf("click 月 failed: %v", err)
	}
	tt.Advance(100 * time.Millisecond)
	if err := tt.Click("‹"); err != nil {
		t.Fatalf("click ‹ failed: %v", err)
	}
	tt.Advance(80 * time.Millisecond)
	if d.periodOffset != -1 {
		t.Fatalf("expected periodOffset -1 after stepping back, got %d", d.periodOffset)
	}
	if err := tt.Click("本期"); err != nil {
		t.Fatalf("click 本期 failed: %v", err)
	}
	tt.Advance(80 * time.Millisecond)
	if d.periodOffset != 0 {
		t.Fatalf("expected periodOffset 0 after clicking 本期, got %d", d.periodOffset)
	}
	if err := tt.Click("Claude Code"); err != nil {
		t.Fatalf("click Claude Code failed: %v", err)
	}
	tt.Advance(100 * time.Millisecond)

	// 2. Gentle: expand model detail row, verify breakdown fields & "仅看此模型" cross-filter
	if err := tt.Click("claude-sonnet-4-5"); err != nil {
		t.Fatalf("click model row failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if !tt.HasText("输入 50.0K") || !tt.HasText("缓存写 15.0K") || !tt.HasText("仅看此模型") {
		t.Fatalf("expanded model detail missing expected breakdown, texts=%v", tt.Texts())
	}
	if err := tt.Click("仅看此模型"); err != nil {
		t.Fatalf("click 仅看此模型 failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if !tt.HasText("模型: claude-sonnet-4-5") {
		t.Fatalf("expected active model chip, texts=%v", tt.Texts())
	}

	// 3. Gentle: select project row and verify active filter chip + text-only source breakdown appear
	if err := tt.Click("koku"); err != nil {
		t.Fatalf("click project row failed: %v", err)
	}
	tt.Advance(120 * time.Millisecond)
	if !tt.HasText("项目: koku") || !tt.HasText("来源构成：Claude 200.0K · Codex 90.0K · AG 30.0K") {
		t.Fatalf("expected active project chip and text breakdown, texts=%v", tt.Texts())
	}

	// 4. Smooth: switch theme to dark (Oklab)
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("click 深色 failed: %v", err)
	}
	tt.Advance(160 * time.Millisecond)

	// 5. Snappy: hover across trend chart buckets and leave
	tt.Move(260, 300)
	tt.Advance(80 * time.Millisecond)
	tt.Move(560, 300)
	tt.Advance(80 * time.Millisecond)
	tt.Move(10, 10)

	// Let all springs settle completely; verify zero idle frame spinning.
	tt.Advance(2 * time.Second)
	if tt.FramePending() {
		t.Fatal("dashboard must stop requesting frames after animations settle")
	}
}
