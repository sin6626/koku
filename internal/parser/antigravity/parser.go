package antigravity

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/parser"
	"github.com/sin6626/koku/internal/pricing"
	_ "modernc.org/sqlite"
)

// Result holds events and updated checkpoint state from a single incremental pass.
type Result struct {
	Events     []model.UsageEvent
	NextOffset int64
	StateJSON  string
}

type transcriptLine struct {
	StepIndex        int64  `json:"step_index"`
	Type             string `json:"type"`
	CreatedAt        string `json:"created_at"`
	Model            string `json:"model"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	ThinkingTokens   int64  `json:"thinking_tokens"`
}

// LoadWorkspaceMap reads conversation_id -> normalized project name from one or
// more Antigravity conversation_summaries.db databases in strict read-only mode
// without touching source .db/-wal/-shm files.
func LoadWorkspaceMap(dbPaths ...string) map[string]string {
	out := make(map[string]string)
	for _, dbPath := range dbPaths {
		if dbPath == "" {
			continue
		}
		if _, err := os.Stat(dbPath); err != nil {
			continue
		}
		db, cleanup, err := openReadOnlySQLite(dbPath)
		if err != nil {
			continue
		}
		rows, err := db.Query(`SELECT conversation_id, workspace_uris FROM conversation_summaries`)
		if err == nil {
			for rows.Next() {
				var convID, urisRaw string
				if err := rows.Scan(&convID, &urisRaw); err != nil {
					continue
				}
				if convID == "" {
					continue
				}
				proj := projectFromWorkspaceURIs(urisRaw)
				if proj == "" {
					continue
				}
				if existing, exists := out[convID]; !exists || existing == model.OtherProjectName || proj != model.OtherProjectName {
					out[convID] = proj
				}
			}
			rows.Close()
		}
		db.Close()
		cleanup()
	}
	return out
}

func projectFromWorkspaceURIs(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return model.OtherProjectName
	}
	var uris []string
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &uris); err == nil && len(uris) > 0 {
			for _, u := range uris {
				p := model.NormalizeProjectName(u)
				if p != model.OtherProjectName {
					return p
				}
			}
			return model.NormalizeProjectName(uris[0])
		}
	}
	return model.NormalizeProjectName(raw)
}

// ConversationIDFromTranscript extracts <conv_id> from
// .../brain/<conv_id>/.system_generated/logs/transcript.jsonl.
func ConversationIDFromTranscript(path string) string {
	// .../brain/<conv_id>/.system_generated/logs/transcript.jsonl
	logsDir := filepath.Dir(path)
	sysGenDir := filepath.Dir(logsDir)
	convDir := filepath.Dir(sysGenDir)
	id := filepath.Base(convDir)
	if id == "." || id == "/" || id == string(filepath.Separator) || id == "" {
		return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return id
}

// ParseTranscriptFile incrementally parses an Antigravity transcript.jsonl file
// starting from byte offset.
func ParseTranscriptFile(path string, offset int64, workspaces map[string]string, prices *pricing.Table) (Result, error) {
	convID := ConversationIDFromTranscript(path)
	projectName := model.OtherProjectName
	if workspaces != nil {
		if p, ok := workspaces[convID]; ok && p != "" {
			projectName = p
		}
	}

	var events []model.UsageEvent
	eventIndex := make(map[string]int)

	nextOffset, err := parser.ReadCompleteLines(path, offset, func(lineStart int64, line []byte) error {
		if !bytes.Contains(line, []byte(`"PLANNER_RESPONSE"`)) {
			return nil
		}
		var r transcriptLine
		if err := json.Unmarshal(line, &r); err != nil {
			return nil
		}
		if r.Type != "PLANNER_RESPONSE" {
			return nil
		}

		inp := max(0, r.InputTokens)
		out := max(0, r.OutputTokens)
		cr := max(0, r.CacheReadTokens)
		cw := max(0, r.CacheWriteTokens)
		if inp+out+cr+cw <= 0 {
			return nil
		}

		ts, ok := parseTimestamp(r.CreatedAt)
		if !ok {
			return nil
		}

		modelName := strings.TrimSpace(r.Model)
		if modelName == "" {
			modelName = "gemini-unknown"
		}

		stepKey := fmt.Sprintf("%d", r.StepIndex)
		if r.StepIndex == 0 && lineStart > 0 {
			stepKey = fmt.Sprintf("off_%d", lineStart)
		}
		eventKey := fmt.Sprintf("antigravity:%s:%s", convID, stepKey)

		ev := model.UsageEvent{
			EventKey:         eventKey,
			Provider:         model.ProviderAntigravity,
			SessionID:        convID,
			ProjectName:      projectName,
			Model:            modelName,
			Timestamp:        ts,
			InputTokens:      inp,
			OutputTokens:     out,
			CacheReadTokens:  cr,
			CacheWriteTokens: cw,
			ReasoningTokens:  max(0, r.ThinkingTokens),
			CostUSD:          prices.CostUSD(modelName, inp, out, cr, cw),
			SourcePath:       path,
		}

		if idx, exists := eventIndex[eventKey]; exists {
			events[idx] = ev
		} else {
			eventIndex[eventKey] = len(events)
			events = append(events, ev)
		}
		return nil
	})

	return Result{
		Events:     events,
		NextOffset: nextOffset,
		StateJSON:  "{}",
	}, err
}

// openReadOnlySQLite opens a SQLite file without modifying or touching the
// source .db, -wal, or -shm files on disk.
//
// When no non-empty -wal file exists, immutable=1 lets SQLite read directly
// with zero filesystem side effects. When an active non-empty -wal exists,
// we snapshot .db and -wal into a private temp dir and open the snapshot so
// uncheckpointed WAL frames are visible without touching the live directory.
func openReadOnlySQLite(path string) (*sql.DB, func(), error) {
	noop := func() {}
	walInfo, walErr := os.Stat(path + "-wal")
	hasLiveWAL := walErr == nil && !walInfo.IsDir() && walInfo.Size() > 0

	if !hasLiveWAL {
		q := url.Values{}
		q.Set("mode", "ro")
		q.Set("immutable", "1")
		q.Add("_pragma", "query_only(1)")
		db, err := sql.Open("sqlite", sqliteFileURI(path, q))
		return db, noop, err
	}

	tmpDir, err := os.MkdirTemp("", "koku-ro-sqlite-*")
	if err != nil {
		return nil, noop, err
	}
	cleanup := func() {
		_ = os.RemoveAll(tmpDir)
	}
	dstDB := filepath.Join(tmpDir, "snap.db")
	if err := copyFileContents(path, dstDB); err != nil {
		cleanup()
		return nil, noop, err
	}
	if err := copyFileContents(path+"-wal", dstDB+"-wal"); err != nil {
		// If WAL vanished mid-copy (just checkpointed), continue with main DB.
		_ = os.Remove(dstDB + "-wal")
	}

	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(2000)")
	db, err := sql.Open("sqlite", sqliteFileURI(dstDB, q))
	if err != nil {
		cleanup()
		return nil, noop, err
	}
	return db, cleanup, nil
}

// sqliteFileURI builds an RFC-compliant SQLite file: URI for both POSIX paths
// (/path/to/db) and Windows drive paths (C:\path\to\db -> file:///C:/path/to/db).
func sqliteFileURI(path string, q url.Values) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{
		Scheme:   "file",
		Path:     slash,
		RawQuery: q.Encode(),
	}
	return u.String()
}

func copyFileContents(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}

func parseTimestamp(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	return time.Time{}, false
}
