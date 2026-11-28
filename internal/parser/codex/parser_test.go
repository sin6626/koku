package codex

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sin6626/koku/internal/pricing"
)

func TestParseFileDeltaDedupAndIncrementalResume(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout-2026-11-28T10-00-00-sess-codex-1.jsonl")
	lines := []string{
		`{"timestamp":"2026-11-28T10:00:00Z","type":"session_meta","payload":{"id":"sess-codex-1","cwd":"/Users/sin/orca/workspaces/Suzuri/css-fix"}}` + "\n",
		`{"timestamp":"2026-11-28T10:00:01Z","type":"turn_context","payload":{"model":" gpt-6.2-astra ","cwd":"/Users/sin/orca/workspaces/Suzuri/css-fix"}}` + "\n",
		// First token_count: raw input 1000 includes cached 400 -> non-cached input = 600, cached = 400, output = 100
		`{"timestamp":"2026-11-28T10:00:05Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"cache_write_input_tokens":0,"output_tokens":100,"reasoning_output_tokens":30,"total_tokens":1100}}}}` + "\n",
		// Duplicate broadcast with identical totals -> must be skipped
		`{"timestamp":"2026-11-28T10:00:06Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"cache_write_input_tokens":0,"output_tokens":100,"reasoning_output_tokens":30,"total_tokens":1100}}}}` + "\n",
		// Second token_count: delta raw input = 500, delta cached = 300 -> non-cached = 200, cached = 300, output = 50, reasoning = 10
		`{"timestamp":"2026-11-28T10:00:10Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1500,"cached_input_tokens":700,"cache_write_input_tokens":0,"output_tokens":150,"reasoning_output_tokens":40,"total_tokens":1650}}}}` + "\n",
	}

	// Write first 3 lines, parse incrementally, then append lines 4 and 5
	if err := os.WriteFile(p, []byte(lines[0]+lines[1]+lines[2]), 0o644); err != nil {
		t.Fatal(err)
	}
	prices := pricing.DefaultTable()
	r1, err := ParseFile(p, 0, "", prices)
	if err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if len(r1.Events) != 1 {
		t.Fatalf("pass 1 events = %d, want 1", len(r1.Events))
	}
	e1 := r1.Events[0]
	if e1.Model != "gpt-6.2-astra" || e1.ProjectName != "Suzuri" || e1.InputTokens != 600 || e1.CacheReadTokens != 400 || e1.OutputTokens != 100 || e1.ReasoningTokens != 30 {
		t.Fatalf("unexpected e1: %+v", e1)
	}
	if e1.TotalTokens() != 1100 {
		t.Fatalf("e1 TotalTokens = %d, want 1100", e1.TotalTokens())
	}

	// Append duplicate + next delta
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(lines[3] + lines[4])
	f.Close()

	r2, err := ParseFile(p, r1.NextOffset, r1.StateJSON, prices)
	if err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	if len(r2.Events) != 1 {
		t.Fatalf("pass 2 events = %d, want 1 (duplicate must be ignored)", len(r2.Events))
	}
	e2 := r2.Events[0]
	if e2.InputTokens != 200 || e2.CacheReadTokens != 300 || e2.OutputTokens != 50 || e2.ReasoningTokens != 10 {
		t.Fatalf("unexpected e2 delta: %+v", e2)
	}
	if e1.TotalTokens()+e2.TotalTokens() != 1650 {
		t.Fatalf("cumulative total = %d, want 1650", e1.TotalTokens()+e2.TotalTokens())
	}

	// Verify full parse from offset 0 matches incremental pass1 + pass2 identically
	full, err := ParseFile(p, 0, "", prices)
	if err != nil {
		t.Fatalf("full parse: %v", err)
	}
	if len(full.Events) != 2 || full.Events[0] != e1 || full.Events[1] != e2 {
		t.Fatalf("full parse mismatch:\nfull=%+v\ninc=%+v", full.Events, append(r1.Events, r2.Events...))
	}
}
