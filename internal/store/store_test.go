package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sin6626/koku/internal/model"
)

func TestStoreIncrementalAppendTruncateReplaceAndArchive(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	sources := SourcePaths{
		ClaudeProjectsDir:   filepath.Join(tmp, "claude"),
		CodexSessionsDir:    filepath.Join(tmp, "codex-sessions"),
		CodexArchivedDir:    filepath.Join(tmp, "codex-archived"),
		AntigravityBrainDir: filepath.Join(tmp, "ag-brain"),
	}

	// 1. Seed initial Claude (main + subagent), Codex, and Antigravity files
	claudeFile := filepath.Join(sources.ClaudeProjectsDir, "-Users-sin-Documents-Project-SinProject-koku", "s1.jsonl")
	mustWrite(t, claudeFile,
		`{"type":"assistant","uuid":"u1","sessionId":"s1","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":500,"cache_creation_input_tokens":200}}}`+"\n",
	)
	claudeSubFile := filepath.Join(sources.ClaudeProjectsDir, "-Users-sin-Documents-Project-SinProject-koku", "s1", "subagents", "agent-a1.jsonl")
	mustWrite(t, claudeSubFile,
		`{"type":"assistant","uuid":"u-sub","sessionId":"s1","isSidechain":true,"timestamp":"2026-11-28T09:05:00Z","message":{"id":"m_sub1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":40,"cache_read_input_tokens":100,"cache_creation_input_tokens":50}}}`+"\n",
	)

	codexFile := filepath.Join(sources.CodexSessionsDir, "2026", "11", "28", "rollout-c1.jsonl")
	codexContent := `{"timestamp":"2026-11-28T09:10:00Z","type":"session_meta","payload":{"id":"c1","cwd":"/Users/sin/orca/workspaces/Suzuri/feat"}}` + "\n" +
		`{"timestamp":"2026-11-28T09:10:01Z","type":"turn_context","payload":{"model":"gpt-6.2-astra"}}` + "\n" +
		`{"timestamp":"2026-11-28T09:10:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100}}}}` + "\n"
	mustWrite(t, codexFile, codexContent)

	agFile := filepath.Join(sources.AntigravityBrainDir, "ag1", ".system_generated", "logs", "transcript.jsonl")
	mustWrite(t, agFile,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:20:00Z","model":"gemini-4-neon-high","input_tokens":300,"cache_read_tokens":700,"output_tokens":100}`+"\n",
	)

	st, err := Open(Options{
		DBPath:   filepath.Join(tmp, "cache", "koku.sqlite"),
		Sources:  &sources,
		Location: loc,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Initial scan
	m1, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental #1: %v", err)
	}
	if m1.FilesScanned != 4 || m1.FilesUpdated != 4 || m1.FilesSkipped != 0 || m1.TotalEvents != 4 {
		t.Fatalf("unexpected scan #1 meta: %+v", m1)
	}

	// Second scan with no changes -> all 4 files must be skipped
	m2, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental #2: %v", err)
	}
	if m2.FilesSkipped != 4 || m2.FilesUpdated != 0 {
		t.Fatalf("expected 4 skipped, got: %+v", m2)
	}

	// 2. Append a partial (unterminated) line + then complete it to verify offset safety
	claudeLine2 := `{"type":"assistant","uuid":"u2","sessionId":"s1","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:30:00Z","message":{"id":"m2","model":"claude-opus-5-5","usage":{"input_tokens":50,"output_tokens":25}}}` + "\n"
	mustAppend(t, claudeFile, claudeLine2[:30])
	m3, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental partial: %v", err)
	}
	if m3.TotalEvents != 4 {
		t.Fatalf("partial line must not emit event; total=%d", m3.TotalEvents)
	}

	mustAppend(t, claudeFile, claudeLine2[30:])
	m4, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental completed line: %v", err)
	}
	if m4.TotalEvents != 5 {
		t.Fatalf("completed line must emit 1 event; total=%d", m4.TotalEvents)
	}

	// 3. Archive Codex file (move from sessions/ to archived_sessions/) -> must NOT duplicate or lose events
	archivedCodex := filepath.Join(sources.CodexArchivedDir, "rollout-c1.jsonl")
	if err := os.MkdirAll(filepath.Dir(archivedCodex), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(codexFile, archivedCodex); err != nil {
		t.Fatal(err)
	}
	m5, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental after archive: %v", err)
	}
	if m5.TotalEvents != 5 {
		t.Fatalf("archive move duplicated or lost events: total=%d, want 5", m5.TotalEvents)
	}

	// 4. Replace Antigravity file with smaller content (truncate/rewrite) -> old event replaced cleanly
	mustWrite(t, agFile,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:20:00Z","model":"gemini-4-neon-high","input_tokens":10,"cache_read_tokens":20,"output_tokens":5}`+"\n",
	)
	if _, err := st.ScanIncremental(ctx); err != nil {
		t.Fatalf("ScanIncremental after rewrite: %v", err)
	}

	data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeToday, Now: now})
	if err != nil {
		t.Fatalf("Query today: %v", err)
	}
	// Expected tokens:
	// Claude main: (100+50+500+200) + (50+25) = 925
	// Claude subagent: 10+40+100+50 = 200 (mapped to koku via ancestor dir)
	// Codex: 600 + 400 + 100 = 1100
	// Antigravity (after rewrite): 10 + 20 + 5 = 35
	// Grand total = 2260
	if data.Summary.TotalTokens != 2260 {
		t.Fatalf("Summary.TotalTokens = %d, want 2260 (byProvider=%+v)", data.Summary.TotalTokens, data.Summary.ByProvider)
	}
	if len(data.Trend) != 24 {
		t.Fatalf("today trend buckets = %d, want 24", len(data.Trend))
	}
	// 09:00 UTC == 17:00 CST (+08:00)
	if data.Trend[17].TotalTokens != 2260 {
		t.Fatalf("Trend[17].TotalTokens = %d, want 2260", data.Trend[17].TotalTokens)
	}

	// Project filter check: filtering by "koku" should include both main (925) and subagent (200) = 1125,
	// while still returning all projects in Projects list for switching.
	kokuOnly, err := st.Query(ctx, model.QueryFilter{Range: model.RangeToday, ProjectName: "koku", Now: now})
	if err != nil {
		t.Fatalf("Query project koku: %v", err)
	}
	if kokuOnly.Summary.TotalTokens != 1125 || len(kokuOnly.Projects) < 2 {
		t.Fatalf("unexpected project filter result: total=%d projects=%d", kokuOnly.Summary.TotalTokens, len(kokuOnly.Projects))
	}

	// Provider filter check
	codexOnly, err := st.Query(ctx, model.QueryFilter{Range: model.RangeWeek, Provider: model.ProviderCodex, Now: now})
	if err != nil {
		t.Fatalf("Query codex week: %v", err)
	}
	if codexOnly.Summary.TotalTokens != 1100 || len(codexOnly.Trend) != 7 {
		t.Fatalf("unexpected codex week data: total=%d trend=%d", codexOnly.Summary.TotalTokens, len(codexOnly.Trend))
	}

	// 5. ForceFullRescan must produce identical totals
	if _, err := st.ForceFullRescan(ctx); err != nil {
		t.Fatalf("ForceFullRescan: %v", err)
	}
	fullData, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatalf("Query all after ForceFullRescan: %v", err)
	}
	if fullData.Summary.TotalTokens != 2260 {
		t.Fatalf("after ForceFullRescan total = %d, want 2260", fullData.Summary.TotalTokens)
	}
}

func TestQueryOffsetComparisonModelFilterAndBucketDetails(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	// Sunday 2026-11-29 16:00 CST
	now := time.Date(2026, 11, 29, 16, 0, 0, 0, loc)

	sources := SourcePaths{
		AntigravityBrainDir: filepath.Join(tmp, "ag-brain"),
	}
	// Seed two days:
	// Yesterday (2026-11-28 10:00 CST = 02:00 UTC): 2000 tokens
	// Today     (2026-11-29 14:00 CST = 06:00 UTC): 1000 tokens across 2 sibling models
	agFile := filepath.Join(sources.AntigravityBrainDir, "s-multi", ".system_generated", "logs", "transcript.jsonl")
	mustWrite(t, agFile,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T02:00:00Z","model":"gemini-4-neon-high","input_tokens":500,"cache_read_tokens":1300,"output_tokens":200}`+"\n"+
			`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-29T06:00:00Z","model":"gemini-4-neon-high","input_tokens":100,"cache_read_tokens":500,"output_tokens":100}`+"\n"+
			`{"step_index":3,"type":"PLANNER_RESPONSE","created_at":"2026-11-29T06:10:00Z","model":"gemini-4-hydrogen-high","input_tokens":50,"cache_read_tokens":200,"output_tokens":50}`+"\n",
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

	// 1. Today query: 1000 tokens vs yesterday 2000 tokens -> -50%
	today, err := st.Query(ctx, model.QueryFilter{Range: model.RangeToday, Offset: 0, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if today.Summary.TotalTokens != 1000 {
		t.Fatalf("today tokens = %d, want 1000", today.Summary.TotalTokens)
	}
	if !today.Comparison.HasPrev || today.Comparison.PrevTokens != 2000 || today.Comparison.Label != "较昨日" {
		t.Fatalf("unexpected today comparison: %+v", today.Comparison)
	}
	if today.Comparison.TokenDeltaPct < -0.501 || today.Comparison.TokenDeltaPct > -0.499 {
		t.Fatalf("TokenDeltaPct = %f, want -0.5", today.Comparison.TokenDeltaPct)
	}

	// Verify rich bucket detail at hour 14 (06:00 UTC == 14:00 CST)
	b14 := today.Trend[14]
	if b14.Granularity != "hour" || b14.EventCount != 2 || b14.TotalTokens != 1000 {
		t.Fatalf("unexpected bucket[14]: %+v", b14)
	}
	if b14.InputTokens != 150 || b14.CacheReadTokens != 700 || b14.OutputTokens != 150 {
		t.Fatalf("unexpected bucket[14] split: in=%d out=%d cr=%d", b14.InputTokens, b14.OutputTokens, b14.CacheReadTokens)
	}
	if len(b14.Models) != 2 || b14.Models[0].Model != "gemini-4-neon-high" || b14.Models[1].Model != "gemini-4-hydrogen-high" {
		t.Fatalf("unexpected bucket[14] models: %+v", b14.Models)
	}

	// 2. Yesterday query via Offset=-1
	yday, err := st.Query(ctx, model.QueryFilter{Range: model.RangeToday, Offset: -1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if yday.Summary.TotalTokens != 2000 {
		t.Fatalf("yesterday tokens = %d, want 2000", yday.Summary.TotalTokens)
	}
	if yday.Comparison.HasPrev {
		t.Fatalf("yesterday should have no prior day data, got %+v", yday.Comparison)
	}

	// 3. Model-level cross-filter keeps sibling models in Models list while filtering Summary & Trend
	neonOnly, err := st.Query(ctx, model.QueryFilter{Range: model.RangeToday, Model: "gemini-4-neon-high", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if neonOnly.Summary.TotalTokens != 700 || neonOnly.Trend[14].TotalTokens != 700 {
		t.Fatalf("neon filter failed: summary=%d bucket14=%d", neonOnly.Summary.TotalTokens, neonOnly.Trend[14].TotalTokens)
	}
	if len(neonOnly.Models) != 2 {
		t.Fatalf("expected sibling models preserved when filtering by model, got %d", len(neonOnly.Models))
	}

	// 4. Calendar Month (Nov 2026 has 30 days)
	month, err := st.Query(ctx, model.QueryFilter{Range: model.RangeMonth, Offset: 0, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(month.Trend) != 30 || month.Summary.TotalTokens != 3000 {
		t.Fatalf("month trend len=%d total=%d, want 30 and 3000", len(month.Trend), month.Summary.TotalTokens)
	}
	// Oct 2026 (Offset=-1) has 31 days
	prevMonth, err := st.Query(ctx, model.QueryFilter{Range: model.RangeMonth, Offset: -1, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(prevMonth.Trend) != 31 {
		t.Fatalf("Oct 2026 trend len=%d, want 31", len(prevMonth.Trend))
	}
}

func TestSchemaVersionMismatchRebuilds(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "koku.sqlite")
	src := SourcePaths{}

	st, err := Open(Options{DBPath: dbPath, Sources: &src})
	if err != nil {
		t.Fatal(err)
	}
	// Manually inject an old schema_version and a dummy event
	if _, err := st.db.ExecContext(ctx, `UPDATE meta SET value = '0' WHERE key = 'schema_version'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `INSERT INTO usage_events VALUES('old', 'claude', 's', 'p', 'm', 1, '2026-01-01', 0, 1, 1, 0, 0, 0, 0, '/x')`); err != nil {
		t.Fatal(err)
	}
	st.Close()

	// Re-open must detect schema mismatch and wipe stale records
	st2, err := Open(Options{DBPath: dbPath, Sources: &src})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()

	var count int
	if err := st2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_events`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected schema rebuild to clear old events, got %d", count)
	}
}

func TestDefaultDBPathAndSourceEnvOverrides(t *testing.T) {
	darwinDB := defaultDBPathForOS("darwin", "/Users/sin", "/Users/sin/Library/Caches")
	wantDarwin := filepath.Join("/Users/sin", "Library", "Caches", "com.sin6626.koku", "koku.sqlite")
	if darwinDB != wantDarwin {
		t.Fatalf("darwin DB path = %q, want %q", darwinDB, wantDarwin)
	}

	winDB := defaultDBPathForOS("windows", `C:\Users\sin`, `C:\Users\sin\AppData\Local`)
	wantWin := filepath.Join(`C:\Users\sin\AppData\Local`, "Koku", "koku.sqlite")
	if winDB != wantWin {
		t.Fatalf("windows DB path = %q, want %q", winDB, wantWin)
	}

	fallbackDB := defaultDBPathForOS("linux", "/home/sin", "")
	wantFallback := filepath.Join("/home/sin", ".cache", "koku", "koku.sqlite")
	if fallbackDB != wantFallback {
		t.Fatalf("fallback DB path = %q, want %q", fallbackDB, wantFallback)
	}

	customClaude := filepath.Join(t.TempDir(), "my-claude")
	customCodex := filepath.Join(t.TempDir(), "my-codex")
	t.Setenv("CLAUDE_CONFIG_DIR", customClaude)
	t.Setenv("CODEX_HOME", customCodex)

	src := DefaultSourcePaths()
	if src.ClaudeProjectsDir != filepath.Join(customClaude, "projects") {
		t.Fatalf("ClaudeProjectsDir = %q, want %q", src.ClaudeProjectsDir, filepath.Join(customClaude, "projects"))
	}
	if src.CodexSessionsDir != filepath.Join(customCodex, "sessions") {
		t.Fatalf("CodexSessionsDir = %q, want %q", src.CodexSessionsDir, filepath.Join(customCodex, "sessions"))
	}
	if src.CodexArchivedDir != filepath.Join(customCodex, "archived_sessions") {
		t.Fatalf("CodexArchivedDir = %q, want %q", src.CodexArchivedDir, filepath.Join(customCodex, "archived_sessions"))
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustAppend(t *testing.T, path, content string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
}
