package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/parser/antigravity"
	"github.com/sin6626/koku/internal/parser/claude"
	"github.com/sin6626/koku/internal/parser/codex"
	"github.com/sin6626/koku/internal/pricing"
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

// ForceFullRescan clears file_state and re-parses every log file currently
// present on disk from byte 0 while preserving all historical usage_events
// whose source files have been deleted. Preserved historical rows also have
// their cost_usd recalculated against the current pricing table without
// altering any token counts or metadata.
func (s *Store) ForceFullRescan(ctx context.Context) (model.ScanMeta, error) {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.scanLocked(ctx, true)
}

func (s *Store) scanLocked(ctx context.Context, forceFull bool) (model.ScanMeta, error) {
	started := time.Now()

	prices := s.Pricing()
	if forceFull && !s.customPricing {
		if reloaded, err := pricing.LoadWithOverride(pricing.DefaultOverridePath()); err == nil && reloaded != nil {
			prices = reloaded
			s.prices.Store(reloaded)
		}
	}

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
		outcomes[0] = s.scanClaude(ctx, prevStates, prices)
	}()
	go func() {
		defer wg.Done()
		outcomes[1] = s.scanCodex(ctx, prevStates, prices)
	}()
	go func() {
		defer wg.Done()
		outcomes[2] = s.scanAntigravity(ctx, prevStates, prices)
	}()
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return model.ScanMeta{}, err
	}

	meta, err := s.commitScan(ctx, outcomes[:], forceFull, prices, started)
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

func (s *Store) scanClaude(ctx context.Context, prev map[string]fileStateRow, prices *pricing.Table) providerScanOutcome {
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

		res, err := claude.ParseFile(path, offset, stateJSON, prices)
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

func (s *Store) scanCodex(ctx context.Context, prev map[string]fileStateRow, prices *pricing.Table) providerScanOutcome {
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

		res, err := codex.ParseFile(path, offset, stateJSON, prices)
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

func (s *Store) scanAntigravity(ctx context.Context, prev map[string]fileStateRow, prices *pricing.Table) providerScanOutcome {
	var out providerScanOutcome

	orcaSessionDirs := collectSubdirs(s.sources.AntigravityOrcaSessionsDir)

	summaryDBs := make([]string, 0, 2+len(orcaSessionDirs))
	summaryDBs = append(summaryDBs,
		s.sources.AntigravityIDESummariesDB,
		s.sources.AntigravityCLISummariesDB,
	)
	brainDirs := make([]string, 0, 1+len(orcaSessionDirs))
	if s.sources.AntigravityBrainDir != "" {
		brainDirs = append(brainDirs, s.sources.AntigravityBrainDir)
	}
	convDirs := make([]string, 0, 2+len(orcaSessionDirs))
	convDirs = append(convDirs,
		s.sources.AntigravityCLIConvDir,
		s.sources.AntigravityIDEConvDir,
	)
	for _, sessDir := range orcaSessionDirs {
		summaryDBs = append(summaryDBs, filepath.Join(sessDir, "conversation_summaries.db"))
		brainDirs = append(brainDirs, filepath.Join(sessDir, "brain"))
		convDirs = append(convDirs, filepath.Join(sessDir, "conversations"))
	}

	var (
		workspaces       map[string]string
		workspacesLoaded bool
	)
	getWorkspaces := func() map[string]string {
		if !workspacesLoaded {
			workspaces = antigravity.LoadWorkspaceMap(summaryDBs...)
			workspacesLoaded = true
		}
		return workspaces
	}

	// 1. Primary source: transcript.jsonl under brain/*/.system_generated/logs/
	//    across ~/.gemini/antigravity-cli/brain and Orca agy-sessions/*/brain.
	transcriptConvIDs := make(map[string]struct{})
	for _, brainDir := range brainDirs {
		for _, convDir := range collectSubdirs(brainDir) {
			if ctx.Err() != nil {
				return out
			}
			path := filepath.Join(convDir, ".system_generated", "logs", "transcript.jsonl")
			st, ok := statFile(path)
			if !ok {
				continue
			}
			convID := antigravity.ConversationIDFromTranscript(path)
			transcriptConvIDs[convID] = struct{}{}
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

			res, err := antigravity.ParseTranscriptFile(path, offset, getWorkspaces(), prices)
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
	//    (older CLI sessions, Antigravity IDE sessions, and Orca isolated sessions).
	for _, dir := range convDirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return out
			}
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".db" {
				continue
			}
			dbPath := filepath.Join(dir, entry.Name())
			convID := strings.TrimSuffix(entry.Name(), ".db")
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

			events, err := antigravity.ParseConversationDB(dbPath, getWorkspaces(), prices)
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

func collectSubdirs(root string) []string {
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		p := filepath.Join(root, entry.Name())
		if entry.IsDir() {
			dirs = append(dirs, p)
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				dirs = append(dirs, p)
			}
		}
	}
	return dirs
}

func (s *Store) commitScan(ctx context.Context, outcomes []providerScanOutcome, forceFull bool, prices *pricing.Table, started time.Time) (model.ScanMeta, error) {
	scanID := s.nextScanID(ctx)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ScanMeta{}, err
	}
	defer tx.Rollback()

	if forceFull {
		// Clear only file_state cursors so every file still on disk is re-parsed
		// from byte 0. Never execute a global DELETE FROM usage_events so
		// historical events from deleted source files remain permanently intact.
		if _, err := tx.ExecContext(ctx, `DELETE FROM file_state`); err != nil {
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

	presentPaths := make(map[string]struct{})
	deletePathSeen := make(map[string]struct{})
	var deletePaths []string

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
			presentPaths[upd.Path] = struct{}{}
			if forceFull || upd.ResetSource {
				if _, seen := deletePathSeen[upd.Path]; !seen {
					deletePathSeen[upd.Path] = struct{}{}
					deletePaths = append(deletePaths, upd.Path)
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

	// Phase 1: delete stale rows for all present (on forceFull) or reset source paths
	// BEFORE upserting any events, so cross-file shared event_keys are never dropped
	// by a subsequent file's delete.
	for _, p := range deletePaths {
		if _, err := deleteSourceStmt.ExecContext(ctx, p); err != nil {
			return model.ScanMeta{}, err
		}
	}

	// Phase 2: upsert deduplicated events from all updated files.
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

	// Phase 3: on forceFull, refresh cost_usd for preserved historical rows whose
	// source files are no longer on disk, leaving token counts and metadata untouched.
	if forceFull && prices != nil {
		if err := repricePreservedEventsTx(ctx, tx, prices, presentPaths, dedupEvents); err != nil {
			return model.ScanMeta{}, err
		}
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

func repricePreservedEventsTx(
	ctx context.Context,
	tx *sql.Tx,
	prices *pricing.Table,
	presentPaths map[string]struct{},
	upserted map[string]model.UsageEvent,
) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT event_key, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd, source_path
		FROM usage_events
	`)
	if err != nil {
		return err
	}

	type costPatch struct {
		eventKey string
		costUSD  float64
	}
	var patches []costPatch

	for rows.Next() {
		var (
			eventKey   string
			modelName  string
			inTok      int64
			outTok     int64
			crTok      int64
			cwTok      int64
			oldCost    float64
			sourcePath string
		)
		if err := rows.Scan(&eventKey, &modelName, &inTok, &outTok, &crTok, &cwTok, &oldCost, &sourcePath); err != nil {
			rows.Close()
			return err
		}
		if _, onDisk := presentPaths[sourcePath]; onDisk {
			continue
		}
		if _, fresh := upserted[eventKey]; fresh {
			continue
		}
		newCost := prices.CostUSD(modelName, inTok, outTok, crTok, cwTok)
		if math.Abs(newCost-oldCost) > 1e-12 {
			patches = append(patches, costPatch{eventKey: eventKey, costUSD: newCost})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	if len(patches) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `UPDATE usage_events SET cost_usd = ? WHERE event_key = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range patches {
		if _, err := stmt.ExecContext(ctx, p.costUSD, p.eventKey); err != nil {
			return err
		}
	}
	return nil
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
	return fileStatInfo{
		Inode:   fileUniqueID(path, info),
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
