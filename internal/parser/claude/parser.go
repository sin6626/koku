package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/parser"
	"github.com/sin6626/koku/internal/pricing"
)

// State persists resumable per-file context across incremental scans.
type State struct {
	SessionID string `json:"session_id,omitempty"`
	CWD       string `json:"cwd,omitempty"`
}

// Result holds events and updated checkpoint state from a single incremental pass.
type Result struct {
	Events     []model.UsageEvent
	NextOffset int64
	StateJSON  string
}

type rawLine struct {
	UUID      string      `json:"uuid"`
	SessionID string      `json:"sessionId"`
	CWD       string      `json:"cwd"`
	Timestamp string      `json:"timestamp"`
	Message   *rawMessage `json:"message"`
}

type rawMessage struct {
	ID    string    `json:"id"`
	Model string    `json:"model"`
	Usage *rawUsage `json:"usage"`
}

type rawUsage struct {
	InputTokens              int64                   `json:"input_tokens"`
	OutputTokens             int64                   `json:"output_tokens"`
	CacheCreationInputTokens int64                   `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64                   `json:"cache_read_input_tokens"`
	OutputTokensDetails      *rawOutputTokensDetails `json:"output_tokens_details"`
}

type rawOutputTokensDetails struct {
	ThinkingTokens int64 `json:"thinking_tokens"`
}

// ParseFile incrementally parses a Claude Code session JSONL file starting at offset.
// Multiple streaming lines sharing the same message.id collapse to the final line's usage.
func ParseFile(path string, offset int64, stateJSON string, prices *pricing.Table) (Result, error) {
	var st State
	if stateJSON != "" {
		_ = json.Unmarshal([]byte(stateJSON), &st)
	}
	if st.SessionID == "" {
		st.SessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	fallbackProjectDir := inferClaudeProjectDir(path)

	// Deduplicate streaming updates within the same batch while preserving order.
	eventIndex := make(map[string]int)
	var events []model.UsageEvent

	nextOffset, err := parser.ReadCompleteLines(path, offset, func(lineStart int64, line []byte) error {
		// Fast path: skip lines without usage or session metadata.
		hasUsage := bytes.Contains(line, []byte(`"usage"`))
		if !hasUsage && st.CWD != "" && st.SessionID != "" {
			return nil
		}

		var r rawLine
		if err := json.Unmarshal(line, &r); err != nil {
			return nil // ignore malformed/non-JSON lines defensively
		}
		if r.SessionID != "" {
			st.SessionID = r.SessionID
		}
		if r.CWD != "" {
			st.CWD = r.CWD
		}
		if !hasUsage || r.Message == nil || r.Message.Usage == nil {
			return nil
		}

		u := r.Message.Usage
		modelName := strings.TrimSpace(r.Message.Model)
		if modelName == "<synthetic>" && u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadInputTokens == 0 && u.CacheCreationInputTokens == 0 {
			return nil
		}
		total := u.InputTokens + u.OutputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
		if total <= 0 {
			return nil
		}

		ts, ok := parseTimestamp(r.Timestamp)
		if !ok {
			return nil
		}

		sessionID := st.SessionID
		if sessionID == "" {
			sessionID = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}

		msgKey := strings.TrimSpace(r.Message.ID)
		if msgKey == "" {
			msgKey = strings.TrimSpace(r.UUID)
		}
		if msgKey == "" {
			msgKey = fmt.Sprintf("off_%d", lineStart)
		}
		eventKey := fmt.Sprintf("claude:%s:%s", sessionID, msgKey)

		projSource := st.CWD
		if projSource == "" {
			projSource = fallbackProjectDir
		}
		projectName := model.NormalizeProjectName(projSource)

		var reasoning int64
		if u.OutputTokensDetails != nil {
			reasoning = max(0, u.OutputTokensDetails.ThinkingTokens)
		}

		ev := model.UsageEvent{
			EventKey:         eventKey,
			Provider:         model.ProviderClaude,
			SessionID:        sessionID,
			ProjectName:      projectName,
			Model:            modelName,
			Timestamp:        ts,
			InputTokens:      max(0, u.InputTokens),
			OutputTokens:     max(0, u.OutputTokens),
			CacheReadTokens:  max(0, u.CacheReadInputTokens),
			CacheWriteTokens: max(0, u.CacheCreationInputTokens),
			ReasoningTokens:  reasoning,
			CostUSD:          prices.CostUSD(modelName, u.InputTokens, u.OutputTokens, u.CacheReadInputTokens, u.CacheCreationInputTokens),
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

	nextStateBytes, _ := json.Marshal(st)
	return Result{
		Events:     events,
		NextOffset: nextOffset,
		StateJSON:  string(nextStateBytes),
	}, err
}

func inferClaudeProjectDir(path string) string {
	dir := filepath.Dir(path)
	for i := 0; i < 4; i++ {
		base := filepath.Base(dir)
		if base == "" || base == "." || base == "/" || base == string(filepath.Separator) {
			break
		}
		if strings.HasPrefix(base, "-") || model.IsWindowsEncodedClaudeDir(base) {
			return base
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return filepath.Base(filepath.Dir(path))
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
