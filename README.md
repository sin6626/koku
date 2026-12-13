<div align="center">

<img src="assets/icon/koku-icon-badge.png" alt="Koku App Icon" width="96" height="96" />

# Koku

**A lightweight, zero-background native desktop app (macOS & Windows) for tracking local AI token usage.**

[English](README.md) · [简体中文](README.zh-CN.md)

[![macOS](https://img.shields.io/badge/macOS-13%2B-111827?style=flat-square&logo=apple&logoColor=white)](https://github.com/sin6626/koku)
[![Windows](https://img.shields.io/badge/Windows-10%2F11-0078D4?style=flat-square&logo=windows&logoColor=white)](https://github.com/sin6626/koku)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20by%20egoist-2F6FED?style=flat-square)](https://github.com/egoist/mygo)
[![CGO](https://img.shields.io/badge/CGO-disabled-3D8F78?style=flat-square)](#build--run-zero-cgo)
[![License](https://img.shields.io/badge/License-MIT-6B7280?style=flat-square)](LICENSE)

</div>

---

## Screenshots

<table>
  <tr>
    <td align="center" width="50%"><strong>Light Mode — Model Shade Ladders &amp; Daily Heatmap</strong></td>
    <td align="center" width="50%"><strong>Dark Mode — Native Calendar Popover &amp; Hourly Trend</strong></td>
  </tr>
  <tr>
    <td>
      <img src="assets/screenshots/heatmap-light.png" alt="Koku Light Mode with Model Shade Ladders and Daily Heatmap" width="100%" />
    </td>
    <td>
      <img src="assets/screenshots/calendar-dark.png" alt="Koku Dark Mode with Calendar Popover and Hourly Trend" width="100%" />
    </td>
  </tr>
</table>

---

## Highlights

- **Zero background residency**: No daemon, no LoginItem, no startup task, and no menu bar / tray process. Open Koku when you want to check usage; close the window and it exits completely (`0` residual processes, `0.0%` idle CPU).
- **100% local & privacy-first**: Zero network requests, zero traffic interception, and zero credential access. Koku only performs read-only scans on local session logs written by your official CLI/IDE tools.
- **Fast & durable local SQLite ledger**: Tracks per-file unique ID (POSIX `inode` / Windows `FileIndex`), `size`, `mtime`, `parsed_offset`, and `state_json`; seeks directly on append without breaking trailing partial lines; deduplicates across forked/archived logs via `event_key` `UPSERT`; rescans 600+ unchanged files in ~10ms. Historical events from deleted source logs are preserved permanently across incremental refreshes, forced full rescans, and forward schema upgrades.
- **Native GPU UI on macOS & Windows**: Written in pure Go (`CGO_ENABLED=0`) on top of **[MyGo](https://github.com/egoist/mygo)** by [@egoist](https://github.com/egoist)—no Electron, no WebView, no Xcode, and no C toolchain required. Follows system appearance by default with an in-app Auto / Light / Dark switcher and three restrained physics-based spring presets (`Snappy`, `Smooth`, `Gentle`).
- **Complete daily inspection workflow**:
  - **Calendar popover & chart drill-down**: Day / Week / Month / All granularities, `< >` period stepping, native month calendar popover with active-day indicators and quick presets (Today / Yesterday / 2 Days Ago), plus click-to-drill-down from multi-day bars straight into hourly detail.
  - **GitHub-style daily token heatmap**: 7-row x 26-week (Half Year) / 52-week (Full Year) contribution grid with quantile-scaled 5-level restrained greens, synced with active filters, hover breakdown, and click-to-jump into any day.
  - **Four-dimensional cross-filtering**: Combine **Time x Provider x Model x Project**, toggle Token / Cost sorting independently for models and projects, inspect period-over-period KPI deltas, and copy a clean Markdown summary (`⌘C` / `Ctrl+C`).
  - **Restrained visual semantics**: Deterministic same-family model shade ladders (Antigravity pine-green, Claude terracotta, Codex slate-blue) paired with an independent neutral graphite/slate ramp for project rankings.

---

## How It Works

1. **Read official local logs**: Claude Code, Codex, and Antigravity persist per-turn model `usage` counters locally to support session history and `--resume`. Koku reads those default directories under `os.UserHomeDir()` (honoring `CLAUDE_CONFIG_DIR` and `CODEX_HOME` when set) plus Orca-isolated Antigravity session directories under `os.UserConfigDir()/orca/agy-sessions/` in read-only mode.
2. **Clean & deduplicate**: Normalizes provider-specific quirks—collapsing Claude streaming/forked duplicates, computing positive deltas and subtracting `cached_input_tokens` from raw Codex `input_tokens`, and decoding Antigravity `.db` protobuf `gen_metadata` via read-only snapshots whenever `transcript.jsonl` is absent.
3. **Persistent ledger & pricing**: Stores normalized events in the persistent application data directory using pure-Go `modernc.org/sqlite` (automatically migrating any pre-v5 cache database without deleting the old file), maps Git worktrees and Orca bot workspaces (both POSIX and Windows paths) to clean project names, and estimates equivalent API cost (USD) and cache savings from built-in official rates. Deleting old session `.jsonl` files to free disk space never erases recorded history—even after a forced full rescan or schema upgrade.
4. **Native GPU rendering**: Renders natively on macOS (Metal) and Windows (Direct3D) via [MyGo](https://github.com/egoist/mygo) and exits cleanly on `OnWindowAllClosed`.

---

## Supported Data Sources & Local Paths

| Provider | Local Paths (read-only) | Deduplication & Normalization |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl` (or `$CLAUDE_CONFIG_DIR/projects`, main sessions + `subagents/*.jsonl`) | Deduplicated via `claude:<session_id>:<message.id>` `UPSERT` |
| **Codex** | `~/.codex/sessions/**/*.jsonl`, `~/.codex/archived_sessions/**/*.jsonl` (or `$CODEX_HOME`) | Positive delta from `total_token_usage`; subtracts `cached_input_tokens` from raw `input_tokens`; archive-safe |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`, Orca isolated sessions (`~/Library/Application Support/orca/agy-sessions/*/` on macOS, `%AppData%\orca\agy-sessions\*\` on Windows), + fallback `conversations/*.db` (CLI, IDE & Orca) | Pure-Go protobuf decoding for `.db` sessions lacking `transcript.jsonl`; strict read-only snapshot for active WAL; cross-directory `convID` deduplication |

- Git worktrees (`~/orca/workspaces/<repo>/<branch>`, `<repo>/.claude/worktrees/<wt>`, Windows `C:\Users\<user>\orca\workspaces\<repo>\<branch>`) automatically collapse to their main repository name.
- Persistent local SQLite ledger (automatically migrated on first launch from legacy `Caches` / `%LocalAppData%` paths):
  - **macOS**: `~/Library/Application Support/com.sin6626.koku/koku.sqlite`
  - **Windows**: `%AppData%\Koku\koku.sqlite`
- Theme preference:
  - **macOS**: `~/Library/Application Support/com.sin6626.koku/preferences.json`
  - **Windows**: `%AppData%\Koku\preferences.json`
- Optional custom pricing overrides: `~/.config/koku/pricing.json` (a forced full rescan recalculates cost for both on-disk logs and preserved historical records).

---

## Build & Run (Zero CGO)

Requires **Go 1.27+**. Zero CGO, no Xcode, and no MinGW/MSVC toolchain required.

### macOS (`darwin/arm64` or `darwin/amd64`)

```sh
# Run static checks, unit tests, and race detector
make vet test
go test -race ./...

# Verify incremental vs. full scan consistency against your local logs
make check

# Build signed dist/Koku.app (pure Go + system codesign)
make app

# Launch Koku.app (or drag dist/Koku.app into /Applications)
open dist/Koku.app
```

### Windows (`windows/amd64` or `windows/arm64`)

```powershell
# Run static checks and unit tests
$env:CGO_ENABLED = "0"
go vet ./...
go test -count=1 ./...

# Build dist/Koku.exe (Windows GUI subsystem, no console window, embedded icon & PerMonitorV2 DPI manifest)
./scripts/build-windows.ps1 -Arch amd64

# Or package a release archive (dist/Koku-<version>-windows-amd64.zip)
./scripts/build-windows.ps1 -Arch amd64 -PackageArchive
```

Cross-compiling `dist/Koku.exe` from macOS / Linux is also supported via `make win` (or `bash ./scripts/build-windows.sh`).

One-off appearance override without modifying saved preferences:

```sh
./dist/Koku.app/Contents/MacOS/Koku --theme=light   # macOS: light | dark | system
.\dist\Koku.exe --theme=dark                        # Windows: light | dark | system
```

---

## Keyboard Shortcuts

| macOS | Windows | Action |
| --- | --- | --- |
| `[` / `]` | `[` / `]` | Step period backward / forward |
| `T` | `T` | Jump back to today / current period |
| `⌘C` | `Ctrl+C` | Copy current view Markdown summary to clipboard |
| `⌘R` | `Ctrl+R` | Incremental refresh |
| `⇧⌘R` | `Ctrl+Shift+R` | Force full rescan (re-parse on-disk logs, preserve deleted-source history) |
| `Esc` | `Esc` | Close calendar popover |
| `⌘W` / `⌘Q` | `Ctrl+W` / `Alt+F4` | Close window and quit completely |

---

## Built With & Acknowledgements

- **[MyGo](https://github.com/egoist/mygo)** by **[@egoist](https://github.com/egoist)** — pure-Go cross-platform native GPU UI framework powering Koku's rendering, layout, charts, and spring animations on macOS and Windows.
- **[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)** — pure-Go SQLite driver enabling `CGO_ENABLED=0` local caching.

---

## License

[MIT](LICENSE)
