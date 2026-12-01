package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sin6626/koku/internal/pricing"
)

func TestParseFileStreamingDedupAndPartialLine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "-Users-sin-Documents-Project-SinProject-koku")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "sess-1.jsonl")

	line1 := `{"type":"assistant","uuid":"u1","sessionId":"sess-1","cwd":"/Users/sin/orca/workspaces/koku/main","timestamp":"2026-11-28T10:00:00Z","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":20,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"output_tokens_details":{"thinking_tokens":5}}}}` + "\n"
	// Same msg_1 streamed final line with updated output_tokens
	line2 := `{"type":"assistant","uuid":"u2","sessionId":"sess-1","cwd":"/Users/sin/orca/workspaces/koku/main","timestamp":"2026-11-28T10:00:01Z","message":{"id":"msg_1","model":"claude-opus-5-5","usage":{"input_tokens":10,"output_tokens":80,"cache_read_input_tokens":100,"cache_creation_input_tokens":50,"output_tokens_details":{"thinking_tokens":15}}}}` + "\n"
	// Synthetic zero-token line should be ignored
	line3 := `{"type":"assistant","uuid":"u3","sessionId":"sess-1","timestamp":"2026-11-28T10:00:02Z","message":{"id":"msg_syn","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}` + "\n"
	// Message without message.id falls back to uuid
	line4 := `{"type":"assistant","uuid":"u4","sessionId":"sess-1","timestamp":"2026-11-28T10:00:03Z","message":{"model":"claude-sonnet-5-5","usage":{"input_tokens":5,"output_tokens":15}}}` + "\n"

	// Write line1 + line2 + line3 + HALF of line4 (no newline)
	half := line4[:40]
	if err := os.WriteFile(p, []byte(line1+line2+line3+half), 0o644); err != nil {
		t.Fatal(err)
	}

	prices := pricing.DefaultTable()
	res1, err := ParseFile(p, 0, "", prices)
	if err != nil {
		t.Fatalf("ParseFile pass 1: %v", err)
	}
	if len(res1.Events) != 1 {
		t.Fatalf("pass 1 events = %d, want 1", len(res1.Events))
	}
	ev := res1.Events[0]
	if ev.EventKey != "claude:sess-1:msg_1" || ev.OutputTokens != 80 || ev.ReasoningTokens != 15 || ev.ProjectName != "koku" {
		t.Fatalf("unexpected pass 1 event: %+v", ev)
	}
	wantOffset1 := int64(len(line1) + len(line2) + len(line3))
	if res1.NextOffset != wantOffset1 {
		t.Fatalf("pass 1 NextOffset = %d, want %d (must stop before incomplete line)", res1.NextOffset, wantOffset1)
	}

	// Finish writing line4
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line4[40:]); err != nil {
		t.Fatal(err)
	}
	f.Close()

	res2, err := ParseFile(p, res1.NextOffset, res1.StateJSON, prices)
	if err != nil {
		t.Fatalf("ParseFile pass 2: %v", err)
	}
	if len(res2.Events) != 1 {
		t.Fatalf("pass 2 events = %d, want 1", len(res2.Events))
	}
	ev2 := res2.Events[0]
	if ev2.EventKey != "claude:sess-1:u4" || ev2.ProjectName != "koku" || ev2.OutputTokens != 15 {
		t.Fatalf("unexpected pass 2 event (state CWD must persist): %+v", ev2)
	}
	if res2.NextOffset != int64(len(line1)+len(line2)+len(line3)+len(line4)) {
		t.Fatalf("pass 2 NextOffset = %d, want full file length", res2.NextOffset)
	}
}

func TestParseFileWindowsEncodedProjectDirFallback(t *testing.T) {
	subDir := filepath.Join(t.TempDir(), "C--Users-sin-Projects-koku", "sess-win", "subagents")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(subDir, "agent-1.jsonl")
	line := `{"type":"assistant","uuid":"u-win","sessionId":"sess-win","timestamp":"2026-12-01T08:00:00Z","message":{"id":"msg_win","model":"claude-opus-5-5","usage":{"input_tokens":20,"output_tokens":30}}}` + "\n"
	if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ParseFile(p, 0, "", pricing.DefaultTable())
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(res.Events))
	}
	if res.Events[0].ProjectName != "koku" {
		t.Fatalf("ProjectName = %q, want koku", res.Events[0].ProjectName)
	}
}
