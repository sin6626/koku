package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/sin6626/koku/internal/model"
)

func TestQueryHeatmapAndMonthActivity(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	// Monday 2026-11-30 15:00 CST
	now := time.Date(2026, 11, 30, 15, 0, 0, 0, loc)

	sources := SourcePaths{
		ClaudeProjectsDir:   filepath.Join(tmp, "claude"),
		AntigravityBrainDir: filepath.Join(tmp, "ag-brain"),
	}

	// Seed multiple days with varied volumes including a huge outlier day (11/28)
	// to verify quantile bucketing does not flatten normal active days into L1:
	// - 11/24 (Tue): 100 tokens (Claude, koku)
	// - 11/25 (Wed): 300 tokens (Claude, koku)
	// - 11/26 (Thu): 600 tokens (Claude, koku)
	// - 11/27 (Fri): 1200 tokens (Antigravity, other)
	// - 11/28 (Sat): 500000 tokens (Antigravity, outlier spike!)
	// - 11/29 (Sun): 800 tokens (Claude, koku)
	// - 11/30 (Mon): 0 tokens (today idle so far -> streak should preserve 6-day streak through yesterday!)
	claudeFile := filepath.Join(sources.ClaudeProjectsDir, "-Users-sin-Documents-Project-SinProject-koku", "s1.jsonl")
	mustWrite(t, claudeFile,
		`{"type":"assistant","uuid":"u1","sessionId":"s1","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-24T04:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":80,"output_tokens":20}}}`+"\n"+
			`{"type":"assistant","uuid":"u2","sessionId":"s1","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-25T04:00:00Z","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":200,"output_tokens":100}}}`+"\n"+
			`{"type":"assistant","uuid":"u3","sessionId":"s1","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-26T04:00:00Z","message":{"id":"m3","model":"claude-sonnet-5-5","usage":{"input_tokens":400,"output_tokens":200}}}`+"\n"+
			`{"type":"assistant","uuid":"u4","sessionId":"s2","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-29T04:00:00Z","message":{"id":"m4","model":"claude-opus-5-5","usage":{"input_tokens":500,"output_tokens":300}}}`+"\n",
	)

	agFile := filepath.Join(sources.AntigravityBrainDir, "ag-hm", ".system_generated", "logs", "transcript.jsonl")
	mustWrite(t, agFile,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-27T04:00:00Z","model":"gemini-4-neon-high","input_tokens":700,"output_tokens":500}`+"\n"+
			`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T04:00:00Z","model":"gemini-4-neon-high","input_tokens":400000,"output_tokens":100000}`+"\n",
	)

	st, err := Open(Options{
		DBPath:   filepath.Join(tmp, "cache", "koku.sqlite"),
		Sources:  &sources,
		Location: loc,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.ScanIncremental(ctx); err != nil {
		t.Fatal(err)
	}

	// 1. Default 26-week heatmap across all providers
	hm, err := st.QueryHeatmap(ctx, model.QueryFilter{Now: now}, 26)
	if err != nil {
		t.Fatalf("QueryHeatmap(26): %v", err)
	}
	if hm.Weeks != 26 || hm.EndDay != "2026-11-30" {
		t.Fatalf("unexpected heatmap bounds: weeks=%d start=%s end=%s", hm.Weeks, hm.StartDay, hm.EndDay)
	}
	// StartDay must be a Monday
	startDt, err := time.ParseInLocation("2006-01-02", hm.StartDay, loc)
	if err != nil || startDt.Weekday() != time.Monday {
		t.Fatalf("StartDay %s must be Monday, got %v (err=%v)", hm.StartDay, startDt.Weekday(), err)
	}
	// Since 2026-11-30 is Monday, 26 weeks = 25 full weeks + 1 day = 176 days
	if len(hm.Days) != 25*7+1 {
		t.Fatalf("len(Days) = %d, want %d", len(hm.Days), 25*7+1)
	}
	if hm.ActiveDays != 6 {
		t.Fatalf("ActiveDays = %d, want 6", hm.ActiveDays)
	}
	if hm.CurrentStreak != 6 || hm.LongestStreak != 6 {
		t.Fatalf("streaks = (cur=%d, long=%d), want (6, 6)", hm.CurrentStreak, hm.LongestStreak)
	}
	if hm.PeakDay != "2026-11-28" || hm.PeakTokens != 500_000 {
		t.Fatalf("Peak = (%s, %d), want (2026-11-28, 500000)", hm.PeakDay, hm.PeakTokens)
	}

	// Verify quantile levels: non-outlier days must span L1..L3 and not be squashed to L1
	byKey := make(map[string]model.HeatmapDay, len(hm.Days))
	for _, d := range hm.Days {
		byKey[d.Day] = d
	}
	if byKey["2026-11-30"].Level != 0 {
		t.Errorf("zero-token day 11/30 level = %d, want 0", byKey["2026-11-30"].Level)
	}
	if byKey["2026-11-24"].Level != 1 {
		t.Errorf("lowest day 11/24 (100) level = %d, want 1", byKey["2026-11-24"].Level)
	}
	if byKey["2026-11-26"].Level < 2 || byKey["2026-11-29"].Level < 2 {
		t.Errorf("mid days crushed by outlier: 11/26=%d 11/29=%d", byKey["2026-11-26"].Level, byKey["2026-11-29"].Level)
	}
	if byKey["2026-11-28"].Level != 4 {
		t.Errorf("peak outlier 11/28 level = %d, want 4", byKey["2026-11-28"].Level)
	}

	// 2. Provider filter must recompute active days, peak, and streak dynamically
	claudeHM, err := st.QueryHeatmap(ctx, model.QueryFilter{Provider: model.ProviderClaude, Now: now}, 52)
	if err != nil {
		t.Fatalf("QueryHeatmap(claude, 52): %v", err)
	}
	if claudeHM.Weeks != 52 || claudeHM.ActiveDays != 4 {
		t.Fatalf("claude heatmap weeks=%d active=%d, want 52 and 4", claudeHM.Weeks, claudeHM.ActiveDays)
	}
	if claudeHM.PeakDay != "2026-11-29" || claudeHM.PeakTokens != 800 {
		t.Fatalf("claude peak = (%s, %d), want (2026-11-29, 800)", claudeHM.PeakDay, claudeHM.PeakTokens)
	}
	// Claude had 11/24-11/26 (3 consecutive), gap on 11/27-11/28, active on 11/29 (1 day) -> cur=1, longest=3
	if claudeHM.CurrentStreak != 1 || claudeHM.LongestStreak != 3 {
		t.Fatalf("claude streaks = (cur=%d, long=%d), want (1, 3)", claudeHM.CurrentStreak, claudeHM.LongestStreak)
	}

	// 3. Model filter check
	sonnetHM, err := st.QueryHeatmap(ctx, model.QueryFilter{Model: "claude-sonnet-5-5", Now: now}, 26)
	if err != nil {
		t.Fatalf("QueryHeatmap(model): %v", err)
	}
	if sonnetHM.ActiveDays != 1 || sonnetHM.PeakDay != "2026-11-26" || sonnetHM.CurrentStreak != 0 {
		t.Fatalf("unexpected sonnet heatmap: active=%d peak=%s curStreak=%d", sonnetHM.ActiveDays, sonnetHM.PeakDay, sonnetHM.CurrentStreak)
	}

	// 4. QueryMonthActivity for Nov 2026
	novAct, err := st.QueryMonthActivity(ctx, model.QueryFilter{Provider: model.ProviderClaude}, 2026, time.November)
	if err != nil {
		t.Fatalf("QueryMonthActivity: %v", err)
	}
	if len(novAct) != 4 || novAct["2026-11-29"].TotalTokens != 800 || novAct["2026-11-28"].TotalTokens != 0 {
		t.Fatalf("unexpected Nov Claude activity: %+v", novAct)
	}
}
