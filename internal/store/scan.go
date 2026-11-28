package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/parser/antigravity"
	"github.com/sin6626/koku/internal/parser/claude"
	"github.com/sin6626/koku/internal/parser/codex"
)

type fileStateRow struct {
	Path         string
	Provider     model.Provider
	Inode        int64
	Size         int64
	MtimeNS      int64
	ParsedOffset int64
	StateJSON    string
}

type fileStatInfo struct {
	Inode   int64
	Size    int64
	MtimeNS int64
}

type scanUpdate struct {
	Path        string
	Provider    model.Provider
	Stat        fileStatInfo
	NextOffset  int64
	StateJSON   string
	ResetSource bool // true when inode changed or file shrank
	Events      []model.UsageEvent
}

type providerScanOutcome struct {
	filesScanned int
	skippedPaths []string
	updates      []scanUpdate
}

// ScanIncremental performs a fast concurrent incremental scan across all three
// local providers and commits changes in a single SQLite transaction.
func (s *Store) ScanIncremental(ctx context.Context) (model.ScanMeta, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.scanLocked(ctx, false)
}

// ForceFullRescan wipes file_state and usage_events inside a transaction and
// rebuilds all records from byte 0 across all providers.
func (s *Store) ForceFullRescan(ctx context.Context) (model.ScanMeta, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.scanLocked(ctx, true)
}

func (s *Store) scanLocked(ctx context.Context, forceFull bool) (model.ScanMeta, error) {
	started := time.Now()

	prevStates := make(map[string]fileStateRow)
	if !forceFull {
		var err error
		prevStates, err = s.loadFileStates(ctx)
		if err != nil {
			return model.ScanMeta{}, err
		}
	}

	var (
		wg       sync.WaitGroup
		outcomes [3]providerScanOutcome
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		outcomes[0] = s.scanClaude(ctx, prevStates)
	}()
	go func() {
		defer wg.Done()
		outcomes[1] = s.scanCodex(ctx, prevStates)
	}()
	go func() {
		defer wg.Done()
		outcomes[2] = s.scanAntigravity(ctx, prevStates)
	}()
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return model.ScanMeta{}, err
	}

	meta, err := s.commitScan(ctx, outcomes[:], forceFull, started)
	if err != nil {
		return model.ScanMeta{}, err
	}
	return meta, nil
}

func (s *Store) loadFileStates(ctx context.Context) (map[string]fileStateRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, provider, inode, size, mtime_ns, parsed_offset, state_json FROM file_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]fileStateRow)
	for rows.Next() {
		var r fileStateRow
		var prov string
		if err := rows.Scan(&r.Path, &prov, &r.Inode, &r.Size, &r.MtimeNS, &r.ParsedOffset, &r.StateJSON); err != nil {
			return nil, err
		}
		r.Provider = model.Provider(prov)
		out[r.Path] = r
	}
	return out, rows.Err()
}

func (s *Store) scanClaude(ctx context.Context, prev map[string]fileStateRow) providerScanOutcome {
	var out providerScanOutcome
	if s.sources.ClaudeProjectsDir == "" {
		return out
	}
	// Recursively include both top-level session JSONLs and nested subagents/*.jsonl.
	files := collectJSONLRecursive(s.sources.ClaudeProjectsDir)
	if len(files) == 0 {
		return out
	}

	for _, path := range files {
		if ctx.Err() != nil {
			return out
		}
		st, ok := statFile(path)
		if !ok {
			continue
		}
		out.filesScanned++

		old, hasOld := prev[path]
		if hasOld && old.Inode == st.Inode && old.Size == st.Size && old.MtimeNS == st.MtimeNS {
			out.skippedPaths = append(out.skippedPaths, path)
			continue
		}

		offset := int64(0)
		stateJSON := ""
		reset := false
		if hasOld && old.Inode == st.Inode && st.Size >= old.ParsedOffset {
			offset = old.ParsedOffset
			stateJSON = old.StateJSON
		} else if hasOld {
			reset = true
		}

		res, err := claude.ParseFile(path, offset, stateJSON, s.prices)
		if err != nil {
			continue
		}
		out.updates = append(out.updates, scanUpdate{
			Path:        path,
			Provider:    model.ProviderClaude,
			Stat:        st,
			NextOffset:  res.NextOffset,
			StateJSON:   res.StateJSON,
			ResetSource: reset,
			Events:      res.Events,
		})
	}
	return out
}

func (s *Store) scanCodex(ctx context.Context, prev map[string]fileStateRow) providerScanOutcome {
	var out providerScanOutcome
	files := collectJSONLRecursive(s.sources.CodexSessionsDir)
	files = append(files, collectJSONLRecursive(s.sources.CodexArchivedDir)...)

	for _, path := range files {
		if ctx.Err() != nil {
			return out
		}
		st, ok := statFile(path)
		if !ok {
			continue
		}
		out.filesScanned++

		old, hasOld := prev[path]
		if hasOld && old.Inode == st.Inode && old.Size == st.Size && old.MtimeNS == st.MtimeNS {
			out.skippedPaths = append(out.skippedPaths, path)
			continue
		}

		offset := int64(0)
		stateJSON := ""
		reset := false
		if hasOld && old.Inode == st.Inode && st.Size >= old.ParsedOffset {
			offset = old.ParsedOffset
			stateJSON = old.StateJSON
		} else if hasOld {
			reset = true
		}

		res, err := codex.ParseFile(path, offset, stateJSON, s.prices)
		if err != nil {
			continue
		}
		out.updates = append(out.updates, scanUpdate{
			Path:        path,
			Provider:    model.ProviderCodex,
			Stat:        st,
			NextOffset:  res.NextOffset,
			StateJSON:   res.StateJSON,
			ResetSource: reset,
			Events:      res.Events,
		})
	}
	return out
}

func (s *Store) scanAntigravity(ctx context.Context, prev map[string]fileStateRow) providerScanOutcome {
	var out providerScanOutcome

	workspaces := antigravity.LoadWorkspaceMap(
		s.sources.AntigravityIDESummariesDB,
		s.sources.AntigravityCLISummariesDB,
	)

	// 1. Primary source: transcript.jsonl under brain/*/.system_generated/logs/
	transcriptConvIDs := make(map[string]struct{})
	if s.sources.AntigravityBrainDir != "" {
		pattern := filepath.Join(s.sources.AntigravityBrainDir, "*", ".system_generated", "logs", "transcript.jsonl")
		files, _ := filepath.Glob(pattern)
		for _, path := range files {
			if ctx.Err() != nil {
				return out
			}
			convID := antigravity.ConversationIDFromTranscript(path)
			transcriptConvIDs[convID] = struct{}{}

			st, ok := statFile(path)
			if !ok {
				continue
			}
			out.filesScanned++

			old, hasOld := prev[path]
			if hasOld && old.Inode == st.Inode && old.Size == st.Size && old.MtimeNS == st.MtimeNS {
				out.skippedPaths = append(out.skippedPaths, path)
				continue
			}

			offset := int64(0)
			reset := false
			if hasOld && old.Inode == st.Inode && st.Size >= old.ParsedOffset {
				offset = old.ParsedOffset
			} else if hasOld {
				reset = true
			}

			res, err := antigravity.ParseTranscriptFile(path, offset, workspaces, s.prices)
			if err != nil {
				continue
			}
			out.updates = append(out.updates, scanUpdate{
				Path:        path,
				Provider:    model.ProviderAntigravity,
				Stat:        st,
				NextOffset:  res.NextOffset,
				StateJSON:   res.StateJSON,
				ResetSource: reset,
				Events:      res.Events,
			})
		}
	}

	// 2. Fallback source: conversations/*.db for sessions lacking transcript.jsonl
	//    (older CLI sessions and Antigravity IDE sessions).
	dbDirs := []string{s.sources.AntigravityCLIConvDir, s.sources.AntigravityIDEConvDir}
	for _, dir := range dbDirs {
		if dir == "" {
			continue
		}
		dbFiles, _ := filepath.Glob(filepath.Join(dir, "*.db"))
		for _, dbPath := range dbFiles {
			if ctx.Err() != nil {
				return out
			}
			convID := strings.TrimSuffix(filepath.Base(dbPath), filepath.Ext(dbPath))
			if _, covered := transcriptConvIDs[convID]; covered {
				continue
			}

			st, ok := statSQLiteFile(dbPath)
			if !ok {
				continue
			}
			out.filesScanned++

			old, hasOld := prev[dbPath]
			if hasOld && old.Inode == st.Inode && old.Size == st.Size && old.MtimeNS == st.MtimeNS {
				out.skippedPaths = append(out.skippedPaths, dbPath)
				continue
			}

			events, err := antigravity.ParseConversationDB(dbPath, workspaces, s.prices)
			if err != nil {
				continue
			}
			out.updates = append(out.updates, scanUpdate{
				Path:        dbPath,
				Provider:    model.ProviderAntigravity,
				Stat:        st,
				NextOffset:  st.Size,
				StateJSON:   `{"kind":"sqlite_db"}`,
				ResetSource: hasOld && old.Inode != st.Inode,
				Events:      events,
			})
		}
	}

	return out
}

func (s *Store) commitScan(ctx context.Context, outcomes []providerScanOutcome, forceFull bool, started time.Time) (model.ScanMeta, error) {
	scanID := s.nextScanID(ctx)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer tx.Rollback()

	if forceFull {
		if _, err := tx.ExecContext(ctx, `DELETE FROM file_state`); err != nil {
			return model.ScanMeta{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM usage_events`); err != nil {
			return model.ScanMeta{}, err
		}
	}

	upsertEventStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO usage_events (
			event_key, provider, session_id, project_name, model,
			ts_unix, day_local, hour_local,
			input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens,
			cost_usd, source_path
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(event_key) DO UPDATE SET
			provider = excluded.provider,
			session_id = excluded.session_id,
			project_name = excluded.project_name,
			model = excluded.model,
			ts_unix = excluded.ts_unix,
			day_local = excluded.day_local,
			hour_local = excluded.hour_local,
			input_tokens = excluded.input_tokens,
			output_tokens = excluded.output_tokens,
			cache_read_tokens = excluded.cache_read_tokens,
			cache_write_tokens = excluded.cache_write_tokens,
			reasoning_tokens = excluded.reasoning_tokens,
			cost_usd = excluded.cost_usd,
			source_path = excluded.source_path
	`)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer upsertEventStmt.Close()

	upsertStateStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO file_state (
			path, provider, inode, size, mtime_ns, parsed_offset, state_json, last_seen_scan_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET
			provider = excluded.provider,
			inode = excluded.inode,
			size = excluded.size,
			mtime_ns = excluded.mtime_ns,
			parsed_offset = excluded.parsed_offset,
			state_json = excluded.state_json,
			last_seen_scan_id = excluded.last_seen_scan_id
	`)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer upsertStateStmt.Close()

	touchStateStmt, err := tx.PrepareContext(ctx, `UPDATE file_state SET last_seen_scan_id = ? WHERE path = ?`)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer touchStateStmt.Close()

	deleteSourceStmt, err := tx.PrepareContext(ctx, `DELETE FROM usage_events WHERE source_path = ?`)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer deleteSourceStmt.Close()

	var meta model.ScanMeta
	// Deduplicate cross-file duplicate event_keys (e.g. Claude forked/resumed sessions)
	// before hitting SQLite to cut cold full-scan write volume by ~3x.
	dedupEvents := make(map[string]model.UsageEvent)
	var dedupOrder []string
	var updatesToRecord []scanUpdate

	for _, oc := range outcomes {
		meta.FilesScanned += oc.filesScanned
		meta.FilesSkipped += len(oc.skippedPaths)
		meta.FilesUpdated += len(oc.updates)

		for _, p := range oc.skippedPaths {
			if _, err := touchStateStmt.ExecContext(ctx, scanID, p); err != nil {
				return model.ScanMeta{}, err
			}
		}

		for _, upd := range oc.updates {
			if upd.ResetSource {
				if _, err := deleteSourceStmt.ExecContext(ctx, upd.Path); err != nil {
					return model.ScanMeta{}, err
				}
			}
			for _, ev := range upd.Events {
				if _, seen := dedupEvents[ev.EventKey]; !seen {
					dedupOrder = append(dedupOrder, ev.EventKey)
				}
				dedupEvents[ev.EventKey] = ev
			}
			updatesToRecord = append(updatesToRecord, upd)
		}
	}

	for _, key := range dedupOrder {
		ev := dedupEvents[key]
		localTS := ev.Timestamp.In(s.loc)
		dayLocal := localTS.Format("2006-01-02")
		hourLocal := localTS.Hour()
		if _, err := upsertEventStmt.ExecContext(ctx,
			ev.EventKey,
			string(ev.Provider),
			ev.SessionID,
			ev.ProjectName,
			ev.Model,
			ev.Timestamp.Unix(),
			dayLocal,
			hourLocal,
			ev.InputTokens,
			ev.OutputTokens,
			ev.CacheReadTokens,
			ev.CacheWriteTokens,
			ev.ReasoningTokens,
			ev.CostUSD,
			ev.SourcePath,
		); err != nil {
			return model.ScanMeta{}, err
		}
		meta.EventsUpserted++
	}

	for _, upd := range updatesToRecord {
		if _, err := upsertStateStmt.ExecContext(ctx,
			upd.Path,
			string(upd.Provider),
			upd.Stat.Inode,
			upd.Stat.Size,
			upd.Stat.MtimeNS,
			upd.NextOffset,
			upd.StateJSON,
			scanID,
		); err != nil {
			return model.ScanMeta{}, err
		}
	}

	// Clean stale file_state rows for deleted/moved files without deleting historical usage_events.
	if _, err := tx.ExecContext(ctx, `DELETE FROM file_state WHERE last_seen_scan_id < ?`, scanID); err != nil {
		return model.ScanMeta{}, err
	}

	elapsedMS := time.Since(started).Milliseconds()
	nowRFC := time.Now().UTC().Format(time.RFC3339)

	if err := setMetaTx(ctx, tx, "scan_id", strconv.FormatInt(scanID, 10)); err != nil {
		return model.ScanMeta{}, err
	}
	if err := setMetaTx(ctx, tx, "last_scan_ms", strconv.FormatInt(elapsedMS, 10)); err != nil {
		return model.ScanMeta{}, err
	}
	if forceFull {
		if err := setMetaTx(ctx, tx, "last_full_scan_at", nowRFC); err != nil {
			return model.ScanMeta{}, err
		}
	}

	if err := tx.Commit(); err != nil {
		return model.ScanMeta{}, err
	}

	meta.LastScanMS = elapsedMS
	if raw := s.getMeta(ctx, "last_full_scan_at"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			meta.LastFullScanAt = t
		}
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_events`).Scan(&meta.TotalEvents)
	return meta, nil
}

func setMetaTx(ctx context.Context, tx *sql.Tx, k, v string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v)
	return err
}

func collectJSONLRecursive(root string) []string {
	if root == "" {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".jsonl") {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func statFile(path string) (fileStatInfo, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fileStatInfo{}, false
	}
	var inode int64
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st != nil {
		inode = int64(st.Ino)
	}
	return fileStatInfo{
		Inode:   inode,
		Size:    info.Size(),
		MtimeNS: info.ModTime().UnixNano(),
	}, true
}

// statSQLiteFile incorporates sibling non-empty -wal file size and mtime so
// active WAL-mode updates trigger a re-scan while ignoring empty 0-byte -wal files.
func statSQLiteFile(path string) (fileStatInfo, bool) {
	st, ok := statFile(path)
	if !ok {
		return fileStatInfo{}, false
	}
	if wal, err := os.Stat(path + "-wal"); err == nil && !wal.IsDir() && wal.Size() > 0 {
		st.Size += wal.Size()
		if wm := wal.ModTime().UnixNano(); wm > st.MtimeNS {
			st.MtimeNS = wm
		}
	}
	return st, true
}

// FormatSummaryLine formats a concise diagnostic summary of ScanMeta.
func FormatSummaryLine(m model.ScanMeta) string {
	return fmt.Sprintf("scanned=%d updated=%d skipped=%d upserted=%d total=%d elapsed=%dms",
		m.FilesScanned, m.FilesUpdated, m.FilesSkipped, m.EventsUpserted, m.TotalEvents, m.LastScanMS)
}
