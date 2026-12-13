package antigravity

import (
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/sin6626/koku/internal/pricing"
	_ "modernc.org/sqlite"
)

func TestParseTranscriptAndWorkspaceMap(t *testing.T) {
	tmp := t.TempDir()

	// Create mock conversation_summaries.db
	sumDBPath := filepath.Join(tmp, "conversation_summaries.db")
	db, err := sql.Open("sqlite", sumDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (conversation_id TEXT PRIMARY KEY, workspace_uris TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES ('conv-abc', '["file:///Users/sin/Documents/Project/SinProject/koku"]')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	ws := LoadWorkspaceMap(sumDBPath)
	if ws["conv-abc"] != "koku" {
		t.Fatalf("workspace map conv-abc = %q, want koku", ws["conv-abc"])
	}

	// A second DB with an empty workspace_uris for the same conv-abc must not clobber "koku".
	emptyDBPath := filepath.Join(tmp, "conversation_summaries_empty.db")
	db2, err := sql.Open("sqlite", emptyDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Exec(`CREATE TABLE conversation_summaries (conversation_id TEXT PRIMARY KEY, workspace_uris TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Exec(`INSERT INTO conversation_summaries VALUES ('conv-abc', '')`); err != nil {
		t.Fatal(err)
	}
	db2.Close()

	wsMerged := LoadWorkspaceMap(sumDBPath, emptyDBPath)
	if wsMerged["conv-abc"] != "koku" {
		t.Fatalf("merged workspace map conv-abc = %q, want koku", wsMerged["conv-abc"])
	}

	// Create transcript.jsonl at brain/conv-abc/.system_generated/logs/transcript.jsonl
	trPath := filepath.Join(tmp, "brain", "conv-abc", ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(trPath), 0o755); err != nil {
		t.Fatal(err)
	}
	l1 := `{"step_index":1,"type":"USER_INPUT","created_at":"2026-11-28T10:00:00Z"}` + "\n"
	l2 := `{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-11-28T10:00:05Z","model":"gemini-4-neon-high","input_tokens":1200,"cache_read_tokens":8000,"output_tokens":300}` + "\n"
	if err := os.WriteFile(trPath, []byte(l1+l2), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ParseTranscriptFile(trPath, 0, ws, pricing.DefaultTable())
	if err != nil {
		t.Fatalf("ParseTranscriptFile: %v", err)
	}
	if len(res.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(res.Events))
	}
	ev := res.Events[0]
	if ev.EventKey != "antigravity:conv-abc:2" || ev.ProjectName != "koku" || ev.Model != "gemini-4-neon-high" ||
		ev.InputTokens != 1200 || ev.CacheReadTokens != 8000 || ev.OutputTokens != 300 {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestParseConversationDBProtobuf(t *testing.T) {
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "conv-ide-1.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER NOT NULL, metadata BLOB);
		CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB);
	`)
	if err != nil {
		t.Fatal(err)
	}

	// Build protobuf blobs matching Antigravity schema:
	// steps.metadata:
	//   1 -> Timestamp { 1: 1795876613 }
	//   9 -> Usage { 2: 19083, 3: 900, 5: 12000, 9: 483 }
	//   20 -> TrajectoryRef { 3: 0 }
	tsBlob := appendVarintField(nil, 1, 1795876613)
	usageBlob := appendVarintField(nil, 2, 19083)
	usageBlob = appendVarintField(usageBlob, 3, 900)
	usageBlob = appendVarintField(usageBlob, 5, 12000)
	usageBlob = appendVarintField(usageBlob, 9, 483)
	stepMeta := appendBytesField(nil, 1, tsBlob)
	stepMeta = appendBytesField(stepMeta, 9, usageBlob)
	stepMeta = appendBytesField(stepMeta, 20, appendVarintField(nil, 3, 0))

	// gen_metadata.data:
	//   1 -> Inner { 19: "gemini-4-neon", 21: "Gemini 4 Neon (High)" }
	inner := appendBytesField(nil, 19, []byte("gemini-4-neon"))
	inner = appendBytesField(inner, 21, []byte("Gemini 4 Neon (High)"))
	genBlob := appendBytesField(nil, 1, inner)

	if _, err := db.Exec(`INSERT INTO gen_metadata(idx, data) VALUES(0, ?)`, genBlob); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO steps(idx, step_type, metadata) VALUES(2, 15, ?)`, stepMeta); err != nil {
		t.Fatal(err)
	}
	db.Close()

	events, err := ParseConversationDB(dbPath, map[string]string{"conv-ide-1": "plate"}, pricing.DefaultTable())
	if err != nil {
		t.Fatalf("ParseConversationDB: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	ev := events[0]
	if ev.EventKey != "antigravity:conv-ide-1:2" || ev.Model != "gemini-4-neon-high" ||
		ev.ProjectName != "plate" || ev.InputTokens != 19083 || ev.OutputTokens != 900 ||
		ev.CacheReadTokens != 12000 || ev.ReasoningTokens != 483 {
		t.Fatalf("unexpected DB event: %+v", ev)
	}
}

func appendVarintField(b []byte, fieldNum uint64, val uint64) []byte {
	b = binary.AppendUvarint(b, (fieldNum<<3)|0)
	b = binary.AppendUvarint(b, val)
	return b
}

func appendBytesField(b []byte, fieldNum uint64, payload []byte) []byte {
	b = binary.AppendUvarint(b, (fieldNum<<3)|2)
	b = binary.AppendUvarint(b, uint64(len(payload)))
	return append(b, payload...)
}
