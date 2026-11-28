package codex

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

// TokenTotals mirrors Codex's cumulative total_token_usage snapshot.
type TokenTotals struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

// State persists Codex parsing context across incremental file appends.
type State struct {
	SessionID    string      `json:"session_id,omitempty"`
	CWD          string      `json:"cwd,omitempty"`
	Model        string      `json:"model,omitempty"`
	HasLastTotal bool        `json:"has_last_total,omitempty"`
	LastTotal    TokenTotals `json:"last_total,omitempty"`
}

// Result holds events and updated checkpoint state from a single incremental pass.
type Result struct {
	Events     []model.UsageEvent
	NextOffset int64
	StateJSON  string
}

type rawEnvelope struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type sessionMetaPayload struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
}

type turnContextPayload struct {
	Model string `json:"model"`
	CWD   string `json:"cwd"`
}

type eventMsgPayload struct {
	Type string          `json:"type"`
	Info *tokenCountInfo `json:"info"`
}

type tokenCountInfo struct {
	TotalTokenUsage *TokenTotals `json:"total_token_usage"`
	LastTokenUsage  *TokenTotals `json:"last_token_usage"`
}

// ParseFile incrementally parses a Codex rollout JSONL file starting at offset.
//
// Codex emits cumulative total_token_usage snapshots and may broadcast identical
// snapshots multiple times. We persist the previous snapshot in State and emit
// only positive deltas. Because Codex's input_tokens includes cached_input_tokens,
// we subtract cached_input_tokens to produce normalized non-cached InputTokens.
func ParseFile(path string, offset int64, stateJSON string, prices *pricing.Table) (Result, error) {
	var st State
	if stateJSON != "" {
		_ = json.Unmarshal([]byte(stateJSON), &st)
	}

	var events []model.UsageEvent
	eventIndex := make(map[string]int)

	nextOffset, err := parser.ReadCompleteLines(path, offset, func(_ int64, line []byte) error {
		// Fast filter to avoid decoding huge response_item / tool output lines.
		if !bytes.Contains(line, []byte(`"token_count"`)) &&
			!bytes.Contains(line, []byte(`"session_meta"`)) &&
			!bytes.Contains(line, []byte(`"turn_context"`)) {
			return nil
		}

		var env rawEnvelope
		if err := json.Unmarshal(line, &env); err != nil {
			return nil
		}

		switch env.Type {
		case "session_meta":
			var p sessionMetaPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				if p.ID != "" {
					st.SessionID = p.ID
				} else if p.SessionID != "" {
					st.SessionID = p.SessionID
				}
				if p.CWD != "" {
					st.CWD = p.CWD
				}
			}
			return nil

		case "turn_context":
			var p turnContextPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				if m := strings.TrimSpace(p.Model); m != "" {
					st.Model = m
				}
				if p.CWD != "" {
					st.CWD = p.CWD
				}
			}
			return nil

		case "event_msg":
			var p eventMsgPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil || p.Type != "token_count" || p.Info == nil {
				return nil
			}
			if p.Info.TotalTokenUsage == nil {
				return nil
			}
			cur := *p.Info.TotalTokenUsage
			if cur.TotalTokens <= 0 && cur.InputTokens <= 0 && cur.OutputTokens <= 0 {
				return nil
			}

			var dRawInput, dCached, dCacheWrite, dOutput, dReasoning int64
			if !st.HasLastTotal {
				dRawInput = max(0, cur.InputTokens)
				dCached = max(0, cur.CachedInputTokens)
				dCacheWrite = max(0, cur.CacheWriteInputTokens)
				dOutput = max(0, cur.OutputTokens)
				dReasoning = max(0, cur.ReasoningOutputTokens)
			} else if cur == st.LastTotal ||
				(cur.TotalTokens == st.LastTotal.TotalTokens &&
					cur.InputTokens == st.LastTotal.InputTokens &&
					cur.OutputTokens == st.LastTotal.OutputTokens &&
					cur.CachedInputTokens == st.LastTotal.CachedInputTokens &&
					cur.CacheWriteInputTokens == st.LastTotal.CacheWriteInputTokens) {
				// Duplicate token_count broadcast; ignore.
				return nil
			} else if cur.TotalTokens > st.LastTotal.TotalTokens ||
				cur.InputTokens > st.LastTotal.InputTokens ||
				cur.OutputTokens > st.LastTotal.OutputTokens {
				dRawInput = max(0, cur.InputTokens-st.LastTotal.InputTokens)
				dCached = max(0, cur.CachedInputTokens-st.LastTotal.CachedInputTokens)
				dCacheWrite = max(0, cur.CacheWriteInputTokens-st.LastTotal.CacheWriteInputTokens)
				dOutput = max(0, cur.OutputTokens-st.LastTotal.OutputTokens)
				dReasoning = max(0, cur.ReasoningOutputTokens-st.LastTotal.ReasoningOutputTokens)
			} else {
				// Counter regressed (rare reset); fall back to last_token_usage if available.
				src := cur
				if p.Info.LastTokenUsage != nil && p.Info.LastTokenUsage.TotalTokens > 0 {
					src = *p.Info.LastTokenUsage
				}
				dRawInput = max(0, src.InputTokens)
				dCached = max(0, src.CachedInputTokens)
				dCacheWrite = max(0, src.CacheWriteInputTokens)
				dOutput = max(0, src.OutputTokens)
				dReasoning = max(0, src.ReasoningOutputTokens)
			}

			st.LastTotal = cur
			st.HasLastTotal = true

			// Normalize: in Codex Responses API usage, input_tokens includes cached_input_tokens.
			if dCached > dRawInput {
				dCached = dRawInput
			}
			dNonCachedInput := dRawInput - dCached

			if dNonCachedInput+dCached+dCacheWrite+dOutput <= 0 {
				return nil
			}

			ts, ok := parseTimestamp(env.Timestamp)
			if !ok {
				return nil
			}

			sessionID := st.SessionID
			if sessionID == "" {
				sessionID = inferSessionIDFromPath(path)
			}
			modelName := strings.TrimSpace(st.Model)
			if modelName == "" {
				modelName = "codex-unknown"
			}

			eventKey := fmt.Sprintf("codex:%s:%d:%d", sessionID, ts.UnixMilli(), cur.TotalTokens)
			ev := model.UsageEvent{
				EventKey:         eventKey,
				Provider:         model.ProviderCodex,
				SessionID:        sessionID,
				ProjectName:      model.NormalizeProjectName(st.CWD),
				Model:            modelName,
				Timestamp:        ts,
				InputTokens:      dNonCachedInput,
				OutputTokens:     dOutput,
				CacheReadTokens:  dCached,
				CacheWriteTokens: dCacheWrite,
				ReasoningTokens:  dReasoning,
				CostUSD:          prices.CostUSD(modelName, dNonCachedInput, dOutput, dCached, dCacheWrite),
				SourcePath:       path,
			}

			if idx, exists := eventIndex[eventKey]; exists {
				events[idx] = ev
			} else {
				eventIndex[eventKey] = len(events)
				events = append(events, ev)
			}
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

func inferSessionIDFromPath(path string) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	// rollout-2026-11-27T22-06-37-01a21d54-5b78-7e10-8c66-6816b3ea79a8
	if len(base) > 36 {
		return base[len(base)-36:]
	}
	return base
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
