package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sin6626/koku/internal/pricing"
	_ "modernc.org/sqlite"
)

// SchemaVersion increments whenever parser semantics or SQLite schema change,
// triggering an automatic clean rebuild of the local cache on next startup.
const SchemaVersion = "4"

// SourcePaths defines all local log roots scanned by Koku.
type SourcePaths struct {
	ClaudeProjectsDir         string
	CodexSessionsDir          string
	CodexArchivedDir          string
	AntigravityBrainDir       string
	AntigravityCLISummariesDB string
	AntigravityCLIConvDir     string
	AntigravityIDESummariesDB string
	AntigravityIDEConvDir     string
}

// DefaultSourcePaths returns the standard local log paths for Claude Code,
// Codex, and Antigravity under the current user's home directory, honoring
// CLAUDE_CONFIG_DIR and CODEX_HOME environment overrides when set.
func DefaultSourcePaths() SourcePaths {
	home, _ := os.UserHomeDir()
	claudeRoot := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	if claudeRoot == "" {
		claudeRoot = filepath.Join(home, ".claude")
	}
	codexRoot := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexRoot == "" {
		codexRoot = filepath.Join(home, ".codex")
	}
	return SourcePaths{
		ClaudeProjectsDir:         filepath.Join(claudeRoot, "projects"),
		CodexSessionsDir:          filepath.Join(codexRoot, "sessions"),
		CodexArchivedDir:          filepath.Join(codexRoot, "archived_sessions"),
		AntigravityBrainDir:       filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		AntigravityCLISummariesDB: filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db"),
		AntigravityCLIConvDir:     filepath.Join(home, ".gemini", "antigravity-cli", "conversations"),
		AntigravityIDESummariesDB: filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db"),
		AntigravityIDEConvDir:     filepath.Join(home, ".gemini", "antigravity", "conversations"),
	}
}

// DefaultDBPath returns the platform-appropriate local SQLite cache path:
//   - macOS: ~/Library/Caches/com.sin6626.koku/koku.sqlite (preserved for existing users)
//   - Windows / other OS: <os.UserCacheDir()>/Koku/koku.sqlite (e.g. %LocalAppData%\Koku\koku.sqlite)
func DefaultDBPath() string {
	home, _ := os.UserHomeDir()
	cacheDir, _ := os.UserCacheDir()
	return defaultDBPathForOS(runtime.GOOS, home, cacheDir)
}

func defaultDBPathForOS(goos, home, userCacheDir string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Caches", "com.sin6626.koku", "koku.sqlite")
	}
	if userCacheDir != "" {
		return filepath.Join(userCacheDir, "Koku", "koku.sqlite")
	}
	return filepath.Join(home, ".cache", "koku", "koku.sqlite")
}

// Options configures a Store instance.
type Options struct {
	DBPath   string
	Sources  *SourcePaths
	Pricing  *pricing.Table
	Location *time.Location
}

// Store manages the local SQLite cache and concurrent incremental log scanner.
type Store struct {
	db      *sql.DB
	dbPath  string
	sources SourcePaths
	prices  *pricing.Table
	loc     *time.Location
	scanMu  sync.Mutex
}

// Open opens (or creates) the SQLite cache and ensures its schema matches SchemaVersion.
func Open(opts Options) (*Store, error) {
	dbPath := opts.DBPath
	if dbPath == "" {
		dbPath = DefaultDBPath()
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}

	sources := DefaultSourcePaths()
	if opts.Sources != nil {
		sources = *opts.Sources
	}

	prices := opts.Pricing
	if prices == nil {
		var err error
		prices, err = pricing.LoadWithOverride(pricing.DefaultOverridePath())
		if err != nil {
			prices = pricing.DefaultTable()
		}
	}

	loc := opts.Location
	if loc == nil {
		loc = time.Local
	}

	dsn := dbPath + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles writes serially; keep a single pooled connection to avoid lock contention.
	db.SetMaxOpenConns(1)

	s := &Store{
		db:      db,
		dbPath:  dbPath,
		sources: sources,
		prices:  prices,
		loc:     loc,
	}

	if err := s.initSchema(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite database cleanly.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Pricing returns the active pricing table used by the store.
func (s *Store) Pricing() *pricing.Table {
	return s.prices
}

func (s *Store) initSchema(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meta (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create meta table: %w", err)
	}

	var storedVersion string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&storedVersion)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read schema_version: %w", err)
	}

	if storedVersion != SchemaVersion {
		if err := s.rebuildSchema(ctx); err != nil {
			return err
		}
	} else {
		if err := s.ensureTables(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) rebuildSchema(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmts := []string{
		`DROP TABLE IF EXISTS usage_events`,
		`DROP TABLE IF EXISTS file_state`,
		`CREATE TABLE file_state (
			path TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			inode INTEGER NOT NULL,
			size INTEGER NOT NULL,
			mtime_ns INTEGER NOT NULL,
			parsed_offset INTEGER NOT NULL,
			state_json TEXT NOT NULL,
			last_seen_scan_id INTEGER NOT NULL
		)`,
		`CREATE TABLE usage_events (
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
			reasoning_tokens INTEGER NOT NULL,
			cost_usd REAL NOT NULL,
			source_path TEXT NOT NULL
		)`,
		`CREATE INDEX idx_usage_day_provider ON usage_events(day_local, provider)`,
		`CREATE INDEX idx_usage_ts ON usage_events(ts_unix)`,
		`CREATE INDEX idx_usage_project ON usage_events(project_name)`,
		`CREATE INDEX idx_usage_source_path ON usage_events(source_path)`,
		`INSERT INTO meta(key, value) VALUES('schema_version', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		`INSERT INTO meta(key, value) VALUES('scan_id', '0') ON CONFLICT(key) DO UPDATE SET value = '0'`,
	}

	for i, q := range stmts {
		if i == len(stmts)-2 {
			if _, err := tx.ExecContext(ctx, q, SchemaVersion); err != nil {
				return fmt.Errorf("rebuild schema stmt %d: %w", i, err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("rebuild schema stmt %d: %w", i, err)
			}
		}
	}
	return tx.Commit()
}

func (s *Store) ensureTables(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS file_state (
			path TEXT PRIMARY KEY,
			provider TEXT NOT NULL,
			inode INTEGER NOT NULL,
			size INTEGER NOT NULL,
			mtime_ns INTEGER NOT NULL,
			parsed_offset INTEGER NOT NULL,
			state_json TEXT NOT NULL,
			last_seen_scan_id INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS usage_events (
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
			reasoning_tokens INTEGER NOT NULL,
			cost_usd REAL NOT NULL,
			source_path TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_usage_day_provider ON usage_events(day_local, provider)`,
		`CREATE INDEX IF NOT EXISTS idx_usage_ts ON usage_events(ts_unix)`,
		`CREATE INDEX IF NOT EXISTS idx_usage_project ON usage_events(project_name)`,
		`CREATE INDEX IF NOT EXISTS idx_usage_source_path ON usage_events(source_path)`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) getMeta(ctx context.Context, key string) string {
	var v string
	_ = s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) nextScanID(ctx context.Context) int64 {
	raw := s.getMeta(ctx, "scan_id")
	n, _ := strconv.ParseInt(raw, 10, 64)
	return n + 1
}
