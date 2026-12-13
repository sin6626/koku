package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sin6626/koku/internal/pricing"
	_ "modernc.org/sqlite"
)

// SchemaVersion tracks the SQLite ledger schema and parser version.
// Upgrades are strictly non-destructive forward migrations: historical
// usage_events rows are preserved while file_state is reset so files still
// present on disk are re-parsed cleanly.
const SchemaVersion = "5"

// SourcePaths defines all local log roots scanned by Koku.
type SourcePaths struct {
	ClaudeProjectsDir          string
	CodexSessionsDir           string
	CodexArchivedDir           string
	AntigravityBrainDir        string
	AntigravityCLISummariesDB  string
	AntigravityCLIConvDir      string
	AntigravityIDESummariesDB  string
	AntigravityIDEConvDir      string
	AntigravityOrcaSessionsDir string
}

// DefaultSourcePaths returns the standard local log paths for Claude Code,
// Codex, and Antigravity under the current user's home and config directories,
// honoring CLAUDE_CONFIG_DIR and CODEX_HOME environment overrides when set.
func DefaultSourcePaths() SourcePaths {
	home, _ := os.UserHomeDir()
	cfgDir, _ := os.UserConfigDir()
	claudeRoot := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR"))
	if claudeRoot == "" {
		claudeRoot = filepath.Join(home, ".claude")
	}
	codexRoot := strings.TrimSpace(os.Getenv("CODEX_HOME"))
	if codexRoot == "" {
		codexRoot = filepath.Join(home, ".codex")
	}
	return SourcePaths{
		ClaudeProjectsDir:          filepath.Join(claudeRoot, "projects"),
		CodexSessionsDir:           filepath.Join(codexRoot, "sessions"),
		CodexArchivedDir:           filepath.Join(codexRoot, "archived_sessions"),
		AntigravityBrainDir:        filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		AntigravityCLISummariesDB:  filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db"),
		AntigravityCLIConvDir:      filepath.Join(home, ".gemini", "antigravity-cli", "conversations"),
		AntigravityIDESummariesDB:  filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db"),
		AntigravityIDEConvDir:      filepath.Join(home, ".gemini", "antigravity", "conversations"),
		AntigravityOrcaSessionsDir: defaultOrcaSessionsDir(home, cfgDir),
	}
}

func defaultOrcaSessionsDir(home, userConfigDir string) string {
	if userConfigDir != "" {
		return filepath.Join(userConfigDir, "orca", "agy-sessions")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "orca", "agy-sessions")
}

// DefaultDBPath returns the platform-appropriate persistent SQLite ledger path:
//   - macOS: ~/Library/Application Support/com.sin6626.koku/koku.sqlite
//   - Windows / other OS: <os.UserConfigDir()>/Koku/koku.sqlite (e.g. %AppData%\Koku\koku.sqlite)
func DefaultDBPath() string {
	home, _ := os.UserHomeDir()
	cfgDir, _ := os.UserConfigDir()
	return defaultDBPathForOS(runtime.GOOS, home, cfgDir)
}

func defaultDBPathForOS(goos, home, userConfigDir string) string {
	if goos == "darwin" {
		if home == "" {
			return ""
		}
		return filepath.Join(home, "Library", "Application Support", "com.sin6626.koku", "koku.sqlite")
	}
	if userConfigDir != "" {
		return filepath.Join(userConfigDir, "Koku", "koku.sqlite")
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "koku", "koku.sqlite")
}

// legacyDBPath returns the pre-v5 cache directory path so existing users'
// historical ledgers are migrated automatically into DefaultDBPath.
func legacyDBPath() string {
	home, _ := os.UserHomeDir()
	cacheDir, _ := os.UserCacheDir()
	return legacyDBPathForOS(runtime.GOOS, home, cacheDir)
}

func legacyDBPathForOS(goos, home, userCacheDir string) string {
	if goos == "darwin" {
		if home == "" {
			return ""
		}
		return filepath.Join(home, "Library", "Caches", "com.sin6626.koku", "koku.sqlite")
	}
	if userCacheDir != "" {
		return filepath.Join(userCacheDir, "Koku", "koku.sqlite")
	}
	if home == "" {
		return ""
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

// Store manages the local SQLite ledger and concurrent incremental log scanner.
type Store struct {
	db            *sql.DB
	dbPath        string
	sources       SourcePaths
	prices        atomic.Pointer[pricing.Table]
	customPricing bool
	loc           *time.Location
	scanMu        sync.Mutex
}

// Open opens (or creates) the SQLite ledger and ensures its schema matches SchemaVersion.
func Open(opts Options) (*Store, error) {
	dbPath := opts.DBPath
	if dbPath == "" {
		dbPath = DefaultDBPath()
		if legacyPath := legacyDBPath(); legacyPath != "" && legacyPath != dbPath {
			if err := migrateLegacyDBIfNeeded(legacyPath, dbPath); err != nil {
				return nil, fmt.Errorf("migrate legacy db: %w", err)
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create ledger dir: %w", err)
	}

	sources := DefaultSourcePaths()
	if opts.Sources != nil {
		sources = *opts.Sources
	}

	customPricing := opts.Pricing != nil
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
		db:            db,
		dbPath:        dbPath,
		sources:       sources,
		customPricing: customPricing,
		loc:           loc,
	}
	s.prices.Store(prices)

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
	return s.prices.Load()
}

// DBPath returns the SQLite file path currently opened by the store.
func (s *Store) DBPath() string {
	return s.dbPath
}

// migrateLegacyDBIfNeeded performs a one-time, non-destructive copy of a
// pre-v5 cache database into the persistent application data location.
// The legacy file is never deleted so older versions remain unaffected.
func migrateLegacyDBIfNeeded(legacyPath, targetPath string) error {
	if legacyPath == "" || targetPath == "" || legacyPath == targetPath {
		return nil
	}
	if _, err := os.Stat(targetPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	legacyInfo, err := os.Stat(legacyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if legacyInfo.IsDir() || legacyInfo.Size() == 0 {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}

	if err := vacuumMigrateSQLite(legacyPath, targetPath); err == nil {
		return nil
	}
	return copyMigrateSQLite(legacyPath, targetPath)
}

// vacuumMigrateSQLite creates a clean, self-contained single-file copy of
// legacyPath (including any committed WAL transactions) via VACUUM INTO and
// atomically renames it into targetPath without modifying or deleting legacyPath.
func vacuumMigrateSQLite(legacyPath, targetPath string) error {
	tmpPath := targetPath + ".migrate.tmp"
	_ = os.Remove(tmpPath)

	legacyDB, err := sql.Open("sqlite", legacyPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	legacyDB.SetMaxOpenConns(1)

	escaped := strings.ReplaceAll(tmpPath, "'", "''")
	_, execErr := legacyDB.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped))
	closeErr := legacyDB.Close()
	if execErr != nil {
		_ = os.Remove(tmpPath)
		return execErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}

	fi, err := os.Stat(tmpPath)
	if err != nil || fi.Size() == 0 {
		_ = os.Remove(tmpPath)
		if err != nil {
			return err
		}
		return errors.New("vacuum output is empty")
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// copyMigrateSQLite is a safe fallback when VACUUM INTO fails (for example due
// to read-only permissions or locks on the legacy directory). It copies the
// main file and any sibling -wal/-shm files without touching the legacy files.
func copyMigrateSQLite(legacyPath, targetPath string) error {
	walCopied := false
	shmCopied := false
	cleanup := func() {
		if walCopied {
			_ = os.Remove(targetPath + "-wal")
		}
		if shmCopied {
			_ = os.Remove(targetPath + "-shm")
		}
	}

	if fi, err := os.Stat(legacyPath + "-wal"); err == nil && !fi.IsDir() && fi.Size() > 0 {
		if err := copyFileAtomic(legacyPath+"-wal", targetPath+"-wal"); err != nil {
			cleanup()
			return err
		}
		walCopied = true
	}
	if fi, err := os.Stat(legacyPath + "-shm"); err == nil && !fi.IsDir() && fi.Size() > 0 {
		if err := copyFileAtomic(legacyPath+"-shm", targetPath+"-shm"); err != nil {
			cleanup()
			return err
		}
		shmCopied = true
	}
	if err := copyFileAtomic(legacyPath, targetPath); err != nil {
		cleanup()
		return err
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".migrate.tmp"
	_ = os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

type columnSpec struct {
	Name       string
	Definition string
}

var usageEventsColumns = []columnSpec{
	{Name: "provider", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "session_id", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "project_name", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "model", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "ts_unix", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "day_local", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "hour_local", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "input_tokens", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "output_tokens", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "cache_read_tokens", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "cache_write_tokens", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "reasoning_tokens", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "cost_usd", Definition: "REAL NOT NULL DEFAULT 0"},
	{Name: "source_path", Definition: "TEXT NOT NULL DEFAULT ''"},
}

var fileStateColumns = []columnSpec{
	{Name: "provider", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "inode", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "size", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "mtime_ns", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "parsed_offset", Definition: "INTEGER NOT NULL DEFAULT 0"},
	{Name: "state_json", Definition: "TEXT NOT NULL DEFAULT ''"},
	{Name: "last_seen_scan_id", Definition: "INTEGER NOT NULL DEFAULT 0"},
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

	if err := s.ensureBaseTables(ctx); err != nil {
		return err
	}
	if storedVersion != SchemaVersion {
		if err := s.migrateSchema(ctx, storedVersion); err != nil {
			return err
		}
		return nil
	}
	return s.ensureIndexes(ctx)
}

// migrateSchema performs a strictly non-destructive forward migration to
// SchemaVersion: missing columns and indexes are added idempotently, all
// historical usage_events rows are preserved, and only file_state cursors are
// cleared so files still on disk are re-parsed cleanly by the current parser.
func (s *Store) migrateSchema(ctx context.Context, storedVersion string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := ensureColumnsTx(ctx, tx, "usage_events", usageEventsColumns); err != nil {
		return fmt.Errorf("migrate usage_events columns: %w", err)
	}
	if err := ensureColumnsTx(ctx, tx, "file_state", fileStateColumns); err != nil {
		return fmt.Errorf("migrate file_state columns: %w", err)
	}
	if err := ensureIndexesTx(ctx, tx); err != nil {
		return fmt.Errorf("migrate indexes: %w", err)
	}

	// Reset file_state cursors on upgrade without deleting any usage_events rows.
	if storedVersion != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM file_state`); err != nil {
			return fmt.Errorf("reset file_state during migration: %w", err)
		}
	}
	if err := setMetaTx(ctx, tx, "schema_version", SchemaVersion); err != nil {
		return fmt.Errorf("update schema_version: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO meta(key, value) VALUES('scan_id', '0')`); err != nil {
		return fmt.Errorf("init scan_id: %w", err)
	}
	return tx.Commit()
}

func (s *Store) ensureBaseTables(ctx context.Context) error {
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
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

var ledgerIndexStmts = []string{
	`CREATE INDEX IF NOT EXISTS idx_usage_day_provider ON usage_events(day_local, provider)`,
	`CREATE INDEX IF NOT EXISTS idx_usage_ts ON usage_events(ts_unix)`,
	`CREATE INDEX IF NOT EXISTS idx_usage_project ON usage_events(project_name)`,
	`CREATE INDEX IF NOT EXISTS idx_usage_source_path ON usage_events(source_path)`,
}

func (s *Store) ensureIndexes(ctx context.Context) error {
	for _, q := range ledgerIndexStmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func ensureIndexesTx(ctx context.Context, tx *sql.Tx) error {
	for _, q := range ledgerIndexStmts {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

func ensureColumnsTx(ctx context.Context, tx *sql.Tx, table string, expected []columnSpec) error {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	existing := make(map[string]struct{})
	for rows.Next() {
		var (
			cid      int
			name     string
			colType  string
			notNull  int
			dflt     sql.NullString
			pk       int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		existing[strings.ToLower(name)] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, col := range expected {
		if _, ok := existing[strings.ToLower(col.Name)]; ok {
			continue
		}
		q := fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, col.Name, col.Definition)
		if _, err := tx.ExecContext(ctx, q); err != nil {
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
