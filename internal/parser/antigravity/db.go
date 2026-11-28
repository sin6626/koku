package antigravity

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/pricing"
)

const plannerResponseStepType = 15

// ParseConversationDB parses an Antigravity conversations/<conv_id>.db SQLite
// file in read-only mode to recover PLANNER_RESPONSE token usage for sessions
// that lack a transcript.jsonl file (e.g. older sessions or Antigravity IDE).
//
// Protobuf wire layout verified directly against local transcript.jsonl + .db pairs:
//   - steps.metadata (step_type == 15):
//     field 1 -> Timestamp { 1: seconds, 2: nanos }
//     field 9 -> Usage { 2: input_tokens, 3: output_tokens, 5: cache_read_tokens, 9: thinking_tokens }
//     field 20 -> TrajectoryRef { 3: gen_metadata_idx (defaults to 0) }
//   - gen_metadata.data:
//     field 1 -> Inner { 4: Usage (fallback), 19: model_base (string), 21: model_display (string) }
func ParseConversationDB(dbPath string, workspaces map[string]string, prices *pricing.Table) ([]model.UsageEvent, error) {
	convID := strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))
	projectName := model.OtherProjectName
	if workspaces != nil {
		if p, ok := workspaces[convID]; ok && p != "" {
			projectName = p
		}
	}

	db, cleanup, err := openReadOnlySQLite(dbPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		db.Close()
		cleanup()
	}()

	// Load gen_metadata map: idx -> decoded model + fallback usage.
	genMap := make(map[int64]protoGenMeta)
	if rows, err := db.Query(`SELECT idx, data FROM gen_metadata`); err == nil {
		for rows.Next() {
			var idx int64
			var blob []byte
			if err := rows.Scan(&idx, &blob); err != nil {
				continue
			}
			genMap[idx] = decodeGenMetadata(blob)
		}
		rows.Close()
	}

	rows, err := db.Query(`SELECT idx, metadata FROM steps WHERE step_type = ? ORDER BY idx ASC`, plannerResponseStepType)
	if err != nil {
		// Some empty/stub DBs may not have the steps table initialized.
		return nil, nil
	}
	defer rows.Close()

	var events []model.UsageEvent
	for rows.Next() {
		var stepIdx int64
		var metaBlob []byte
		if err := rows.Scan(&stepIdx, &metaBlob); err != nil {
			continue
		}
		if len(metaBlob) == 0 {
			continue
		}
		sm := decodeStepMetadata(metaBlob)
		gm := genMap[sm.genIdx]

		usage := sm.usage
		if usage.input == 0 && usage.output == 0 && usage.cacheRead == 0 {
			usage = gm.usage
		}
		if usage.input+usage.output+usage.cacheRead <= 0 {
			continue
		}
		if sm.tsSec <= 0 {
			continue
		}

		modelName := normalizeDBModelName(gm.modelDisplay, gm.modelBase)
		if modelName == "" {
			modelName = "gemini-unknown"
		}

		ev := model.UsageEvent{
			EventKey:         fmt.Sprintf("antigravity:%s:%d", convID, stepIdx),
			Provider:         model.ProviderAntigravity,
			SessionID:        convID,
			ProjectName:      projectName,
			Model:            modelName,
			Timestamp:        time.Unix(sm.tsSec, sm.tsNanos).UTC(),
			InputTokens:      max(0, usage.input),
			OutputTokens:     max(0, usage.output),
			CacheReadTokens:  max(0, usage.cacheRead),
			CacheWriteTokens: 0,
			ReasoningTokens:  max(0, usage.thinking),
			CostUSD:          prices.CostUSD(modelName, usage.input, usage.output, usage.cacheRead, 0),
			SourcePath:       dbPath,
		}
		events = append(events, ev)
	}
	return events, nil
}

type protoUsage struct {
	input     int64
	output    int64
	cacheRead int64
	thinking  int64
}

type protoStepMeta struct {
	tsSec   int64
	tsNanos int64
	usage   protoUsage
	genIdx  int64
}

type protoGenMeta struct {
	modelBase    string
	modelDisplay string
	usage        protoUsage
}

func decodeStepMetadata(buf []byte) protoStepMeta {
	var out protoStepMeta
	walkProto(buf, func(fieldNum uint64, wireType uint64, varint uint64, bytesVal []byte) {
		switch {
		case fieldNum == 1 && wireType == 2:
			walkProto(bytesVal, func(fn uint64, wt uint64, v uint64, _ []byte) {
				if wt == 0 && fn == 1 {
					out.tsSec = int64(v)
				} else if wt == 0 && fn == 2 {
					out.tsNanos = int64(v)
				}
			})
		case fieldNum == 9 && wireType == 2:
			out.usage = decodeProtoUsage(bytesVal)
		case fieldNum == 20 && wireType == 2:
			walkProto(bytesVal, func(fn uint64, wt uint64, v uint64, _ []byte) {
				if wt == 0 && fn == 3 {
					out.genIdx = int64(v)
				}
			})
		}
	})
	return out
}

func decodeGenMetadata(buf []byte) protoGenMeta {
	var out protoGenMeta
	walkProto(buf, func(fieldNum uint64, wireType uint64, _ uint64, bytesVal []byte) {
		if fieldNum == 1 && wireType == 2 {
			walkProto(bytesVal, func(fn uint64, wt uint64, _ uint64, b []byte) {
				switch {
				case fn == 4 && wt == 2:
					out.usage = decodeProtoUsage(b)
				case fn == 19 && wt == 2:
					out.modelBase = strings.TrimSpace(string(b))
				case fn == 21 && wt == 2:
					out.modelDisplay = strings.TrimSpace(string(b))
				}
			})
		}
	})
	return out
}

func decodeProtoUsage(buf []byte) protoUsage {
	var u protoUsage
	walkProto(buf, func(fieldNum uint64, wireType uint64, varint uint64, _ []byte) {
		if wireType != 0 {
			return
		}
		switch fieldNum {
		case 2:
			u.input = int64(varint)
		case 3:
			u.output = int64(varint)
		case 5:
			u.cacheRead = int64(varint)
		case 9:
			u.thinking = int64(varint)
		}
	})
	return u
}

// walkProto performs a minimal, allocation-free protobuf wire walk.
func walkProto(buf []byte, fn func(fieldNum uint64, wireType uint64, varint uint64, bytesVal []byte)) {
	pos := 0
	n := len(buf)
	for pos < n {
		tag, next, ok := readVarint(buf, pos)
		if !ok {
			return
		}
		pos = next
		fieldNum := tag >> 3
		wireType := tag & 7
		switch wireType {
		case 0: // varint
			v, next, ok := readVarint(buf, pos)
			if !ok {
				return
			}
			pos = next
			fn(fieldNum, wireType, v, nil)
		case 1: // 64-bit
			if pos+8 > n {
				return
			}
			pos += 8
		case 2: // length-delimited
			ln, next, ok := readVarint(buf, pos)
			if !ok || ln > uint64(n-next) {
				return
			}
			pos = next
			val := buf[pos : pos+int(ln)]
			pos += int(ln)
			fn(fieldNum, wireType, 0, val)
		case 5: // 32-bit
			if pos+4 > n {
				return
			}
			pos += 4
		default:
			return
		}
	}
}

func readVarint(buf []byte, pos int) (val uint64, next int, ok bool) {
	var shift uint
	for pos < len(buf) {
		b := buf[pos]
		pos++
		val |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return val, pos, true
		}
		shift += 7
		if shift >= 64 {
			return 0, pos, false
		}
	}
	return 0, pos, false
}

// normalizeDBModelName converts display names like "Gemini 4 Neon (High)" into
// canonical transcript-compatible slugs like "gemini-4-neon-high".
func normalizeDBModelName(display, base string) string {
	src := strings.TrimSpace(display)
	if src == "" {
		return strings.TrimSpace(base)
	}
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(src) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return strings.TrimSpace(base)
	}
	return slug
}
