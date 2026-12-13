package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/pricing"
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

func TestSchemaUpgradePreservesHistoricalEvents(t *testing.T) {
	ctx := context.Background()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	for _, oldVer := range []string{"3", "4"} {
		t.Run("from_v"+oldVer, func(t *testing.T) {
			tmp := t.TempDir()
			dbPath := filepath.Join(tmp, "koku.sqlite")
			src := SourcePaths{
				AntigravityBrainDir: filepath.Join(tmp, "ag-brain"),
			}

			liveFile := filepath.Join(src.AntigravityBrainDir, "live1", ".system_generated", "logs", "transcript.jsonl")
			mustWrite(t, liveFile,
				`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:00:00Z","model":"gemini-4-neon-high","input_tokens":100,"cache_read_tokens":200,"output_tokens":50}`+"\n",
			)
			deletedFile := filepath.Join(src.AntigravityBrainDir, "deleted1", ".system_generated", "logs", "transcript.jsonl")
			mustWrite(t, deletedFile,
				`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T08:00:00Z","model":"gemini-4-neon-high","input_tokens":300,"cache_read_tokens":400,"output_tokens":100}`+"\n",
			)

			st, err := Open(Options{DBPath: dbPath, Sources: &src, Location: loc})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.ScanIncremental(ctx); err != nil {
				t.Fatal(err)
			}
			// Simulate older schema version and deleted source file.
			if _, err := st.db.ExecContext(ctx, `UPDATE meta SET value = ? WHERE key = 'schema_version'`, oldVer); err != nil {
				t.Fatal(err)
			}
			st.Close()
			if err := os.Remove(deletedFile); err != nil {
				t.Fatal(err)
			}

			// Re-open must perform a non-destructive forward migration to SchemaVersion:
			// usage_events rows are preserved 100%, while file_state is cleared.
			st2, err := Open(Options{DBPath: dbPath, Sources: &src, Location: loc})
			if err != nil {
				t.Fatal(err)
			}
			defer st2.Close()

			if got := st2.getMeta(ctx, "schema_version"); got != SchemaVersion {
				t.Fatalf("schema_version = %q, want %q", got, SchemaVersion)
			}
			var eventCount, stateCount int
			if err := st2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_events`).Scan(&eventCount); err != nil {
				t.Fatal(err)
			}
			if err := st2.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM file_state`).Scan(&stateCount); err != nil {
				t.Fatal(err)
			}
			if eventCount != 2 {
				t.Fatalf("expected all 2 historical events preserved across upgrade, got %d", eventCount)
			}
			if stateCount != 0 {
				t.Fatalf("expected file_state cleared on upgrade, got %d", stateCount)
			}

			// Modify live file and run incremental scan: live file is re-parsed from 0,
			// deleted file's historical row remains intact.
			mustWrite(t, liveFile,
				`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:00:00Z","model":"gemini-4-neon-high","input_tokens":150,"cache_read_tokens":200,"output_tokens":50}`+"\n",
			)
			m, err := st2.ScanIncremental(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if m.FilesUpdated != 1 || m.TotalEvents != 2 {
				t.Fatalf("unexpected post-upgrade scan meta: %+v", m)
			}
			data, err := st2.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
			if err != nil {
				t.Fatal(err)
			}
			// deleted (300+400+100=800) + updated live (150+200+50=400) = 1200
			if data.Summary.TotalTokens != 1200 {
				t.Fatalf("post-upgrade total tokens = %d, want 1200", data.Summary.TotalTokens)
			}
		})
	}

	t.Run("adds_missing_columns_idempotently", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "legacy-cols.sqlite")
		rawDB, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		// Seed a stripped older schema missing reasoning_tokens and cost_usd.
		_, err = rawDB.ExecContext(ctx, `
			CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
			INSERT INTO meta(key, value) VALUES('schema_version', '2');
			CREATE TABLE file_state (path TEXT PRIMARY KEY, provider TEXT NOT NULL);
			INSERT INTO file_state(path, provider) VALUES('/gone.jsonl', 'claude');
			CREATE TABLE usage_events (
				event_key TEXT PRIMARY KEY,
				provider TEXT NOT NULL,
				session_id TEXT NOT NULL,
				project_name TEXT NOT NULL,
				model TEXT NOT NULL,
				ts_unix INTEGER NOT NULL,
				day_local TEXT NOT NULL,
				hour_local INTEGER NOT NULL,
				input_tokens INTEGER NOT NULL,
				output_tokens INTEGER NOT NULL,
				cache_read_tokens INTEGER NOT NULL,
				cache_write_tokens INTEGER NOT NULL,
				source_path TEXT NOT NULL
			);
			INSERT INTO usage_events VALUES(
				'claude:s0:m0', 'claude', 's0', 'koku', 'claude-opus-5-5',
				1764320400, '2026-11-28', 17, 100, 50, 200, 0, '/gone.jsonl'
			);
		`)
		rawDB.Close()
		if err != nil {
			t.Fatal(err)
		}

		src := SourcePaths{}
		st, err := Open(Options{DBPath: dbPath, Sources: &src, Location: loc})
		if err != nil {
			t.Fatalf("Open legacy-cols DB: %v", err)
		}
		defer st.Close()

		data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
		if err != nil {
			t.Fatalf("Query after column migration: %v", err)
		}
		if data.Summary.EventCount != 1 || data.Summary.TotalTokens != 350 {
			t.Fatalf("expected 1 preserved event with 350 tokens, got count=%d total=%d", data.Summary.EventCount, data.Summary.TotalTokens)
		}
	})
}

func TestDeletedSourcePreservedAcrossIncrementalAndForceFullRescan(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	sources := SourcePaths{
		ClaudeProjectsDir:   filepath.Join(tmp, "claude"),
		CodexSessionsDir:    filepath.Join(tmp, "codex-sessions"),
		AntigravityBrainDir: filepath.Join(tmp, "ag-brain"),
	}

	claudeFile := filepath.Join(sources.ClaudeProjectsDir, "-Users-sin-Documents-Project-SinProject-koku", "old-session.jsonl")
	mustWrite(t, claudeFile,
		`{"type":"assistant","uuid":"u1","sessionId":"s-old","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:00:00Z","message":{"id":"m1","model":"claude-opus-5-5","usage":{"input_tokens":100000,"output_tokens":50000,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
	)
	codexFile := filepath.Join(sources.CodexSessionsDir, "2026", "11", "28", "old-codex.jsonl")
	mustWrite(t, codexFile,
		`{"timestamp":"2026-11-28T09:10:00Z","type":"session_meta","payload":{"id":"c-old","cwd":"/Users/sin/Documents/Project/SinProject/koku"}}`+"\n"+
			`{"timestamp":"2026-11-28T09:10:01Z","type":"turn_context","payload":{"model":"gpt-6.2-astra"}}`+"\n"+
			`{"timestamp":"2026-11-28T09:10:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":100,"total_tokens":1100}}}}`+"\n",
	)
	agFile := filepath.Join(sources.AntigravityBrainDir, "live-ag", ".system_generated", "logs", "transcript.jsonl")
	mustWrite(t, agFile,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:20:00Z","model":"gemini-4-neon-high","input_tokens":100,"cache_read_tokens":200,"output_tokens":50}`+"\n",
	)

	dbPath := filepath.Join(tmp, "ledger", "koku.sqlite")
	st, err := Open(Options{DBPath: dbPath, Sources: &sources, Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ScanIncremental(ctx); err != nil {
		t.Fatal(err)
	}

	// Delete old Claude and Codex source files, and append a new turn to the live Antigravity file.
	if err := os.Remove(claudeFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(codexFile); err != nil {
		t.Fatal(err)
	}
	mustAppend(t, agFile,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:25:00Z","model":"gemini-4-neon-high","input_tokens":100,"cache_read_tokens":100,"output_tokens":50}`+"\n",
	)

	// 1. Incremental scan preserves deleted sources and ingests appended turn from live source.
	mInc, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mInc.TotalEvents != 4 {
		t.Fatalf("incremental scan lost deleted-source events: total=%d, want 4", mInc.TotalEvents)
	}
	incData, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	// Claude (150000) + Codex (1100) + AG step1 (350) + AG step2 (250) = 151700
	if incData.Summary.TotalTokens != 151700 {
		t.Fatalf("after incremental scan total = %d, want 151700", incData.Summary.TotalTokens)
	}

	// 2. ForceFullRescan refreshes live files from byte 0 while preserving 100% of deleted-source history.
	// Replacing agFile with only 1 step proves stale rows for live files are cleared and re-parsed,
	// whereas deleted source files' rows remain untouched.
	mustWrite(t, agFile,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T09:20:00Z","model":"gemini-4-neon-high","input_tokens":50,"cache_read_tokens":50,"output_tokens":50}`+"\n",
	)
	mFull, err := st.ForceFullRescan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if mFull.TotalEvents != 3 {
		t.Fatalf("ForceFullRescan unexpected event count: total=%d, want 3", mFull.TotalEvents)
	}
	fullData, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	// Claude (150000) + Codex (1100) + shrunk AG (150) = 151250
	if fullData.Summary.TotalTokens != 151250 {
		t.Fatalf("after ForceFullRescan total = %d, want 151250", fullData.Summary.TotalTokens)
	}
	st.Close()

	// 3. Re-opening with updated pricing and running ForceFullRescan recalculates
	// cost_usd for preserved deleted-source events without touching token counts.
	overridePath := filepath.Join(tmp, "pricing.json")
	mustWrite(t, overridePath, `{"claude-opus-5": {"input_per_m": 10.0, "output_per_m": 50.0, "cache_read_per_m": 1.0, "cache_write_per_m": 12.5}}`)
	customPrices, err := pricing.LoadWithOverride(overridePath)
	if err != nil {
		t.Fatal(err)
	}
	st2, err := Open(Options{DBPath: dbPath, Sources: &sources, Pricing: customPrices, Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()

	if _, err := st2.ForceFullRescan(ctx); err != nil {
		t.Fatal(err)
	}
	repriced, err := st2.Query(ctx, model.QueryFilter{Range: model.RangeAll, Provider: model.ProviderClaude, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if repriced.Summary.InputTokens != 100000 || repriced.Summary.OutputTokens != 50000 || repriced.Summary.TotalTokens != 150000 {
		t.Fatalf("preserved Claude tokens mutated during reprice: %+v", repriced.Summary)
	}
	// Expected new cost: 100k * 10 / 1M + 50k * 50 / 1M = 1.0 + 2.5 = 3.50 USD
	if math.Abs(repriced.Summary.CostUSD-3.5) > 1e-6 {
		t.Fatalf("preserved Claude repriced cost = %.6f, want 3.5", repriced.Summary.CostUSD)
	}
}

func TestForceFullRescanSharedEventKeyAcrossFiles(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	sources := SourcePaths{
		ClaudeProjectsDir: filepath.Join(tmp, "claude"),
	}
	projDir := filepath.Join(sources.ClaudeProjectsDir, "-Users-sin-Documents-Project-SinProject-koku")
	fileA := filepath.Join(projDir, "a-main.jsonl")
	fileB := filepath.Join(projDir, "b-fork.jsonl")

	sharedLine := `{"type":"assistant","uuid":"u-shared","sessionId":"s-shared","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:00:00Z","message":{"id":"m-shared","model":"claude-opus-5-5","usage":{"input_tokens":100,"output_tokens":50}}}` + "\n"
	onlyALine := `{"type":"assistant","uuid":"u-a","sessionId":"s-shared","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:05:00Z","message":{"id":"m-only-a","model":"claude-opus-5-5","usage":{"input_tokens":200,"output_tokens":100}}}` + "\n"
	onlyBLine := `{"type":"assistant","uuid":"u-b","sessionId":"s-shared","cwd":"/Users/sin/Documents/Project/SinProject/koku","timestamp":"2026-11-28T09:10:00Z","message":{"id":"m-only-b","model":"claude-opus-5-5","usage":{"input_tokens":400,"output_tokens":200}}}` + "\n"

	mustWrite(t, fileA, sharedLine+onlyALine)
	mustWrite(t, fileB, sharedLine+onlyBLine)

	st, err := Open(Options{
		DBPath:   filepath.Join(tmp, "koku.sqlite"),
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
	// Run ForceFullRescan twice to verify batch-delete-then-upsert never drops the shared event_key.
	for i := 0; i < 2; i++ {
		meta, err := st.ForceFullRescan(ctx)
		if err != nil {
			t.Fatalf("ForceFullRescan #%d: %v", i+1, err)
		}
		if meta.TotalEvents != 3 {
			t.Fatalf("ForceFullRescan #%d total events = %d, want 3", i+1, meta.TotalEvents)
		}
		data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
		if err != nil {
			t.Fatal(err)
		}
		// shared (150) + onlyA (300) + onlyB (600) = 1050
		if data.Summary.TotalTokens != 1050 {
			t.Fatalf("ForceFullRescan #%d total tokens = %d, want 1050", i+1, data.Summary.TotalTokens)
		}
	}

	// Delete fileA (which may own the shared event_key's source_path) and ForceFullRescan:
	// onlyA must be preserved, shared must stay deduplicated via fileB, total remains 1050.
	if err := os.Remove(fileA); err != nil {
		t.Fatal(err)
	}
	meta, err := st.ForceFullRescan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if meta.TotalEvents != 3 {
		t.Fatalf("after deleting fileA + ForceFullRescan total events = %d, want 3", meta.TotalEvents)
	}
	data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if data.Summary.TotalTokens != 1050 {
		t.Fatalf("after deleting fileA + ForceFullRescan total tokens = %d, want 1050", data.Summary.TotalTokens)
	}
}

func TestLegacyDBMigrationPreservesWALTransactions(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	legacyPath := filepath.Join(tmp, "legacy", "Caches", "com.sin6626.koku", "koku.sqlite")
	targetPath := filepath.Join(tmp, "target", "Application Support", "com.sin6626.koku", "koku.sqlite")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// Seed a v4 WAL-mode legacy DB with uncheckpointed committed transactions sitting in -wal.
	legacyDB, err := sql.Open("sqlite", legacyPath+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	legacyDB.SetMaxOpenConns(1)
	if _, err := legacyDB.ExecContext(ctx, `
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
		INSERT INTO meta(key, value) VALUES('schema_version', '4');
		INSERT INTO meta(key, value) VALUES('scan_id', '3');
		CREATE TABLE file_state (
			path TEXT PRIMARY KEY, provider TEXT NOT NULL, inode INTEGER NOT NULL,
			size INTEGER NOT NULL, mtime_ns INTEGER NOT NULL, parsed_offset INTEGER NOT NULL,
			state_json TEXT NOT NULL, last_seen_scan_id INTEGER NOT NULL
		);
		CREATE TABLE usage_events (
			event_key TEXT PRIMARY KEY, provider TEXT NOT NULL, session_id TEXT NOT NULL,
			project_name TEXT NOT NULL, model TEXT NOT NULL, ts_unix INTEGER NOT NULL,
			day_local TEXT NOT NULL, hour_local INTEGER NOT NULL,
			input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL,
			cache_read_tokens INTEGER NOT NULL, cache_write_tokens INTEGER NOT NULL,
			reasoning_tokens INTEGER NOT NULL, cost_usd REAL NOT NULL, source_path TEXT NOT NULL
		);
		INSERT INTO usage_events VALUES
			('claude:s1:m1', 'claude', 's1', 'koku', 'claude-opus-5-5', 1764320400, '2026-11-28', 17, 1000, 500, 2000, 100, 0, 0.02, '/deleted/s1.jsonl'),
			('codex:c1:1', 'codex', 'c1', 'koku', 'gpt-6.2-astra', 1764321000, '2026-11-28', 17, 600, 100, 400, 0, 20, 0.01, '/deleted/c1.jsonl');
	`); err != nil {
		legacyDB.Close()
		t.Fatal(err)
	}
	// Hold a read transaction on a second connection so closing or migrating encounters an active -wal file.
	readerDB, err := sql.Open("sqlite", legacyPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		legacyDB.Close()
		t.Fatal(err)
	}
	readTx, err := readerDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		readerDB.Close()
		legacyDB.Close()
		t.Fatal(err)
	}
	var preCount int
	if err := readTx.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_events`).Scan(&preCount); err != nil {
		t.Fatal(err)
	}

	// Commit another transaction while readerDB holds a snapshot -> forces data into -wal.
	if _, err := legacyDB.ExecContext(ctx, `
		INSERT INTO usage_events VALUES
			('ag:a1:1', 'antigravity', 'a1', 'koku', 'gemini-4-neon-high', 1764321600, '2026-11-28', 17, 300, 100, 700, 0, 0, 0.005, '/deleted/a1.jsonl');
	`); err != nil {
		t.Fatal(err)
	}

	walInfo, err := os.Stat(legacyPath + "-wal")
	if err != nil || walInfo.Size() == 0 {
		t.Fatalf("expected non-empty -wal file before migration, err=%v", err)
	}

	// Run migration while uncheckpointed WAL transactions are present.
	if err := migrateLegacyDBIfNeeded(legacyPath, targetPath); err != nil {
		t.Fatalf("migrateLegacyDBIfNeeded: %v", err)
	}
	_ = readTx.Rollback()
	_ = readerDB.Close()
	_ = legacyDB.Close()

	// Legacy file must NOT be deleted.
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("legacy DB must be preserved untouched: %v", err)
	}

	// Open migrated target DB and verify 100% of events & tokens (including WAL commit) are present.
	emptySrc := SourcePaths{}
	st, err := Open(Options{DBPath: targetPath, Sources: &emptySrc, Location: loc})
	if err != nil {
		t.Fatalf("Open migrated DB: %v", err)
	}
	data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	// Total tokens: (1000+500+2000+100=3600) + (600+100+400=1100) + (300+100+700=1100) = 5800
	if data.Summary.EventCount != 3 || data.Summary.TotalTokens != 5800 {
		st.Close()
		t.Fatalf("migrated DB mismatch: events=%d total=%d, want 3 and 5800", data.Summary.EventCount, data.Summary.TotalTokens)
	}
	if gotVer := st.getMeta(ctx, "schema_version"); gotVer != SchemaVersion {
		st.Close()
		t.Fatalf("migrated DB schema_version = %q, want %q", gotVer, SchemaVersion)
	}
	// Add a 4th event to target DB, then re-run migrateLegacyDBIfNeeded -> must be a no-op!
	if _, err := st.db.ExecContext(ctx, `
		INSERT INTO usage_events VALUES
			('ag:a2:1', 'antigravity', 'a2', 'koku', 'gemini-4-neon-high', 1764322000, '2026-11-28', 17, 10, 10, 0, 0, 0, 0.001, '/deleted/a2.jsonl');
	`); err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	if err := migrateLegacyDBIfNeeded(legacyPath, targetPath); err != nil {
		t.Fatalf("idempotent migrateLegacyDBIfNeeded: %v", err)
	}
	st2, err := Open(Options{DBPath: targetPath, Sources: &emptySrc, Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	data2, err := st2.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if data2.Summary.EventCount != 4 || data2.Summary.TotalTokens != 5820 {
		t.Fatalf("re-migration overwrote target DB: events=%d total=%d, want 4 and 5820", data2.Summary.EventCount, data2.Summary.TotalTokens)
	}

	// Also exercise copyMigrateSQLite fallback directly.
	fallbackTarget := filepath.Join(tmp, "fallback", "koku.sqlite")
	if err := os.MkdirAll(filepath.Dir(fallbackTarget), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyMigrateSQLite(legacyPath, fallbackTarget); err != nil {
		t.Fatalf("copyMigrateSQLite: %v", err)
	}
	st3, err := Open(Options{DBPath: fallbackTarget, Sources: &emptySrc, Location: loc})
	if err != nil {
		t.Fatalf("Open fallback migrated DB: %v", err)
	}
	defer st3.Close()
	data3, err := st3.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if data3.Summary.EventCount != 3 || data3.Summary.TotalTokens != 5800 {
		t.Fatalf("fallback migrated DB mismatch: events=%d total=%d, want 3 and 5800", data3.Summary.EventCount, data3.Summary.TotalTokens)
	}
}

func TestOpenDefaultPathAutoMigratesLegacyDB(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, loc)

	switch runtime.GOOS {
	case "windows":
		t.Setenv("USERPROFILE", tmp)
		t.Setenv("AppData", filepath.Join(tmp, "AppData", "Roaming"))
		t.Setenv("LocalAppData", filepath.Join(tmp, "AppData", "Local"))
	case "darwin":
		t.Setenv("HOME", tmp)
	default:
		t.Setenv("HOME", tmp)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
		t.Setenv("XDG_CACHE_HOME", filepath.Join(tmp, "cache"))
	}

	legacyPath := legacyDBPath()
	targetPath := DefaultDBPath()
	if legacyPath == "" || targetPath == "" || legacyPath == targetPath {
		t.Fatalf("unexpected paths: legacy=%q target=%q", legacyPath, targetPath)
	}
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// Seed a v4 DB at legacyPath.
	emptySrc := SourcePaths{}
	seed, err := Open(Options{DBPath: legacyPath, Sources: &emptySrc, Location: loc})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.db.ExecContext(ctx, `UPDATE meta SET value = '4' WHERE key = 'schema_version'`); err != nil {
		seed.Close()
		t.Fatal(err)
	}
	if _, err := seed.db.ExecContext(ctx, `
		INSERT INTO usage_events VALUES
			('claude:auto:1', 'claude', 'auto', 'koku', 'claude-opus-5-5', 1764320400, '2026-11-28', 17, 400, 100, 500, 0, 0, 0.01, '/deleted/auto.jsonl')
	`); err != nil {
		seed.Close()
		t.Fatal(err)
	}
	seed.Close()

	// Open with empty DBPath must auto-migrate legacyPath -> targetPath.
	st, err := Open(Options{Sources: &emptySrc, Location: loc})
	if err != nil {
		t.Fatalf("Open default path: %v", err)
	}
	defer st.Close()

	if st.DBPath() != targetPath {
		t.Fatalf("opened DBPath = %q, want %q", st.DBPath(), targetPath)
	}
	data, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if data.Summary.EventCount != 1 || data.Summary.TotalTokens != 1000 {
		t.Fatalf("auto-migrated default DB mismatch: events=%d total=%d, want 1 and 1000", data.Summary.EventCount, data.Summary.TotalTokens)
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("legacy DB must not be deleted: %v", err)
	}
}

func TestDefaultDBPathAndSourceEnvOverrides(t *testing.T) {
	darwinDB := defaultDBPathForOS("darwin", "/Users/sin", "/Users/sin/Library/Application Support")
	wantDarwin := filepath.Join("/Users/sin", "Library", "Application Support", "com.sin6626.koku", "koku.sqlite")
	if darwinDB != wantDarwin {
		t.Fatalf("darwin DB path = %q, want %q", darwinDB, wantDarwin)
	}

	winDB := defaultDBPathForOS("windows", `C:\Users\sin`, `C:\Users\sin\AppData\Roaming`)
	wantWin := filepath.Join(`C:\Users\sin\AppData\Roaming`, "Koku", "koku.sqlite")
	if winDB != wantWin {
		t.Fatalf("windows DB path = %q, want %q", winDB, wantWin)
	}

	linuxDB := defaultDBPathForOS("linux", "/home/sin", "/home/sin/.config")
	wantLinux := filepath.Join("/home/sin/.config", "Koku", "koku.sqlite")
	if linuxDB != wantLinux {
		t.Fatalf("linux DB path = %q, want %q", linuxDB, wantLinux)
	}

	fallbackDB := defaultDBPathForOS("linux", "/home/sin", "")
	wantFallback := filepath.Join("/home/sin", ".config", "koku", "koku.sqlite")
	if fallbackDB != wantFallback {
		t.Fatalf("fallback DB path = %q, want %q", fallbackDB, wantFallback)
	}

	legacyDarwin := legacyDBPathForOS("darwin", "/Users/sin", "/Users/sin/Library/Caches")
	wantLegacyDarwin := filepath.Join("/Users/sin", "Library", "Caches", "com.sin6626.koku", "koku.sqlite")
	if legacyDarwin != wantLegacyDarwin {
		t.Fatalf("legacy darwin DB path = %q, want %q", legacyDarwin, wantLegacyDarwin)
	}

	legacyWin := legacyDBPathForOS("windows", `C:\Users\sin`, `C:\Users\sin\AppData\Local`)
	wantLegacyWin := filepath.Join(`C:\Users\sin\AppData\Local`, "Koku", "koku.sqlite")
	if legacyWin != wantLegacyWin {
		t.Fatalf("legacy windows DB path = %q, want %q", legacyWin, wantLegacyWin)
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

	wantOrcaSessions := ""
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		wantOrcaSessions = filepath.Join(cfgDir, "orca", "agy-sessions")
	}
	if src.AntigravityOrcaSessionsDir != wantOrcaSessions {
		t.Fatalf("AntigravityOrcaSessionsDir = %q, want %q", src.AntigravityOrcaSessionsDir, wantOrcaSessions)
	}

	if got := defaultOrcaSessionsDir("/Users/sin", "/Users/sin/Library/Application Support"); got != filepath.Join("/Users/sin/Library/Application Support", "orca", "agy-sessions") {
		t.Fatalf("darwin orca sessions dir = %q", got)
	}
	if got := defaultOrcaSessionsDir(`C:\Users\sin`, `C:\Users\sin\AppData\Roaming`); got != filepath.Join(`C:\Users\sin\AppData\Roaming`, "orca", "agy-sessions") {
		t.Fatalf("windows orca sessions dir = %q", got)
	}
	if got := defaultOrcaSessionsDir("/home/sin", ""); got != filepath.Join("/home/sin", ".config", "orca", "agy-sessions") {
		t.Fatalf("fallback orca sessions dir = %q", got)
	}
}

func TestScanAntigravityOrcaSessionsMultiDirDedupSplitAndRetention(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 13, 21, 0, 0, 0, loc)

	orcaRoot := filepath.Join(tmp, "orca", "agy-sessions")
	sess1 := filepath.Join(orcaRoot, "hash1111")
	sess2 := filepath.Join(orcaRoot, "hash2222")

	// Seed a real temporary Orca bot directory with bot.json to verify "Orca · 久遠真" attribution.
	botDir := filepath.Join(tmp, ".orca", "bots", "kuon")
	mustWrite(t, filepath.Join(botDir, "bot.json"), `{"name":"久遠真"}`)

	// Session 1:
	// - conv-tr1: has BOTH transcript.jsonl AND conversations/conv-tr1.db (transcript MUST win, no double counting!)
	//   workspace points to Orca bot dir -> "Orca · 久遠真"
	// - conv-db-only: has ONLY conversations/conv-db-only.db (must be recovered via protobuf fallback)
	//   workspace points to Orca git worktree -> "koku"
	botSlash := filepath.ToSlash(botDir)
	if len(botSlash) > 0 && botSlash[0] != '/' {
		botSlash = "/" + botSlash
	}
	mustCreateSummariesDB(t, filepath.Join(sess1, "conversation_summaries.db"), map[string]string{
		"conv-tr1":     `["file://` + botSlash + `"]`,
		"conv-db-only": `["file:///Users/sin/orca/workspaces/koku/feat-orca"]`,
	})
	tr1Path := filepath.Join(sess1, "brain", "conv-tr1", ".system_generated", "logs", "transcript.jsonl")
	tr1Line1 := `{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-12T10:00:00Z","model":"gemini-4-neon-high","input_tokens":1000,"cache_read_tokens":2000,"output_tokens":500}` + "\n"
	mustWrite(t, tr1Path, tr1Line1)

	// Duplicate conv-tr1.db inside sess1 (same-session dedup) and conv-tr2.db in legacy CLI conv dir (cross-root dedup)
	// with intentionally different token counts to prove both are skipped whenever transcript.jsonl exists in any brain root.
	tsDec12 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC).Unix()
	mustCreateConversationDB(t, filepath.Join(sess1, "conversations", "conv-tr1.db"), 1, tsDec12, "gemini-4-neon", "Gemini 4 Neon (High)", 99999, 99999, 99999, 0)
	cliConvDir := filepath.Join(tmp, "legacy-cli-conv")
	mustCreateConversationDB(t, filepath.Join(cliConvDir, "conv-tr2.db"), 1, tsDec12, "gemini-4-hydrogen", "Gemini 4 Hydrogen (High)", 88888, 88888, 88888, 0)
	// Fallback-only conv-db-only.db: 400 + 100 + 500 = 1000 tokens
	mustCreateConversationDB(t, filepath.Join(sess1, "conversations", "conv-db-only.db"), 2, tsDec12+60, "gemini-4-neon", "Gemini 4 Neon (High)", 400, 100, 500, 50)

	// Session 2:
	// - conv-tr2: transcript.jsonl mapped to "plate", plus an empty summary for conv-tr1 to prove empty URI never clobbers real project.
	mustCreateSummariesDB(t, filepath.Join(sess2, "conversation_summaries.db"), map[string]string{
		"conv-tr1": ``,
		"conv-tr2": `["file:///Users/sin/Documents/Project/PlateCompany/plate"]`,
	})
	tr2Path := filepath.Join(sess2, "brain", "conv-tr2", ".system_generated", "logs", "transcript.jsonl")
	tr2Line1 := `{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-13T08:00:00Z","model":"gemini-4-hydrogen-high","input_tokens":300,"cache_read_tokens":600,"output_tokens":100}` + "\n"
	mustWrite(t, tr2Path, tr2Line1)

	// Also verify missing Orca root degrades gracefully before pointing at orcaRoot.
	missingSrc := SourcePaths{
		AntigravityOrcaSessionsDir: filepath.Join(tmp, "does-not-exist", "agy-sessions"),
	}
	missingStore, err := Open(Options{DBPath: filepath.Join(tmp, "missing.sqlite"), Sources: &missingSrc, Location: loc})
	if err != nil {
		t.Fatalf("Open missing orca dir: %v", err)
	}
	if meta, err := missingStore.ScanIncremental(ctx); err != nil || meta.TotalEvents != 0 {
		missingStore.Close()
		t.Fatalf("missing orca dir scan failed: meta=%+v err=%v", meta, err)
	}
	missingStore.Close()

	// Also put a stray regular file under orcaRoot to ensure non-dir entries are ignored.
	mustWrite(t, filepath.Join(orcaRoot, "README.txt"), "ignore me")

	sources := SourcePaths{
		AntigravityCLIConvDir:      cliConvDir,
		AntigravityOrcaSessionsDir: orcaRoot,
	}
	st, err := Open(Options{
		DBPath:   filepath.Join(tmp, "ledger", "koku.sqlite"),
		Sources:  &sources,
		Location: loc,
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// 1. Initial scan across both session directories:
	//    tr1 (3500) + conv-db-only (1000) + tr2 (1000) = 5500 tokens, 3 events, 3 files scanned (conv-tr1.db skipped!).
	m1, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental #1: %v", err)
	}
	if m1.FilesScanned != 3 || m1.FilesUpdated != 3 || m1.TotalEvents != 3 {
		t.Fatalf("unexpected scan #1 meta: %+v", m1)
	}

	data1, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatalf("Query #1: %v", err)
	}
	if data1.Summary.TotalTokens != 5500 || data1.Summary.EventCount != 3 {
		t.Fatalf("scan #1 summary = %+v, want 5500 tokens and 3 events", data1.Summary)
	}
	byProj := make(map[string]int64)
	for _, p := range data1.Projects {
		byProj[p.ProjectName] = p.TotalTokens
	}
	if byProj["Orca · 久遠真"] != 3500 || byProj["koku"] != 1000 || byProj["plate"] != 1000 {
		t.Fatalf("unexpected project attribution: %+v", byProj)
	}

	// 2. Second scan with 0 changes -> all 3 files skipped without re-parsing.
	m2, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental #2: %v", err)
	}
	if m2.FilesSkipped != 3 || m2.FilesUpdated != 0 {
		t.Fatalf("expected 3 skipped on noop scan, got %+v", m2)
	}

	// 3. Split-append with deliberate mid-line cut on tr2Path.
	tr2Line2 := `{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-12-13T09:00:00Z","model":"gemini-4-hydrogen-high","input_tokens":200,"cache_read_tokens":200,"output_tokens":100}` + "\n"
	mustAppend(t, tr2Path, tr2Line2[:42])
	m3, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental partial: %v", err)
	}
	if m3.TotalEvents != 3 {
		t.Fatalf("partial line must not emit event; total=%d", m3.TotalEvents)
	}

	mustAppend(t, tr2Path, tr2Line2[42:])
	m4, err := st.ScanIncremental(ctx)
	if err != nil {
		t.Fatalf("ScanIncremental completed append: %v", err)
	}
	if m4.TotalEvents != 4 {
		t.Fatalf("completed append must emit 1 event; total=%d", m4.TotalEvents)
	}
	data4, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatalf("Query after append: %v", err)
	}
	// 5500 + 500 = 6000
	if data4.Summary.TotalTokens != 6000 {
		t.Fatalf("after split-append total = %d, want 6000", data4.Summary.TotalTokens)
	}

	// 4. Delete entire session 1 directory and run ForceFullRescan:
	//    session 1's historical events (conv-tr1: 3500, conv-db-only: 1000) MUST be preserved,
	//    while session 2 is re-parsed cleanly -> total stays 6000 with 4 events.
	if err := os.RemoveAll(sess1); err != nil {
		t.Fatal(err)
	}
	mFull, err := st.ForceFullRescan(ctx)
	if err != nil {
		t.Fatalf("ForceFullRescan after deleting session 1: %v", err)
	}
	if mFull.FilesScanned != 1 || mFull.TotalEvents != 4 {
		t.Fatalf("unexpected ForceFullRescan meta after deleting sess1: %+v", mFull)
	}
	dataFull, err := st.Query(ctx, model.QueryFilter{Range: model.RangeAll, Now: now})
	if err != nil {
		t.Fatalf("Query after ForceFullRescan: %v", err)
	}
	if dataFull.Summary.TotalTokens != 6000 || dataFull.Summary.EventCount != 4 {
		t.Fatalf("ForceFullRescan lost deleted session history: total=%d events=%d, want 6000 and 4",
			dataFull.Summary.TotalTokens, dataFull.Summary.EventCount)
	}
}

func mustCreateSummariesDB(t *testing.T, dbPath string, entries map[string]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id TEXT PRIMARY KEY, workspace_uris TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for cid, uris := range entries {
		if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES (?, ?)`, cid, uris); err != nil {
			t.Fatal(err)
		}
	}
}

func mustCreateConversationDB(t *testing.T, dbPath string, stepIdx int64, tsSec int64, modelBase, modelDisplay string, inp, outTok, cacheRead, thinking uint64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER NOT NULL, metadata BLOB);
		CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
	`); err != nil {
		t.Fatal(err)
	}

	tsBlob := appendTestVarint(nil, 1, uint64(tsSec))
	usageBlob := appendTestVarint(nil, 2, inp)
	usageBlob = appendTestVarint(usageBlob, 3, outTok)
	usageBlob = appendTestVarint(usageBlob, 5, cacheRead)
	usageBlob = appendTestVarint(usageBlob, 9, thinking)
	stepMeta := appendTestBytes(nil, 1, tsBlob)
	stepMeta = appendTestBytes(stepMeta, 9, usageBlob)
	stepMeta = appendTestBytes(stepMeta, 20, appendTestVarint(nil, 3, 0))

	inner := appendTestBytes(nil, 19, []byte(modelBase))
	inner = appendTestBytes(inner, 21, []byte(modelDisplay))
	genBlob := appendTestBytes(nil, 1, inner)

	if _, err := db.Exec(`INSERT INTO gen_metadata(idx, data) VALUES(0, ?)`, genBlob); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO steps(idx, step_type, metadata) VALUES(?, 15, ?)`, stepIdx, stepMeta); err != nil {
		t.Fatal(err)
	}
}

func appendTestVarint(b []byte, fieldNum, val uint64) []byte {
	b = binary.AppendUvarint(b, (fieldNum<<3)|0)
	return binary.AppendUvarint(b, val)
}

func appendTestBytes(b []byte, fieldNum uint64, payload []byte) []byte {
	b = binary.AppendUvarint(b, (fieldNum<<3)|2)
	b = binary.AppendUvarint(b, uint64(len(payload)))
	return append(b, payload...)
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
