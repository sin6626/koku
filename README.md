<div align="center">

<img src="assets/icon/koku-icon-badge.png" alt="Koku App Icon" width="96" height="96" />

# Koku

**A lightweight, zero-background native macOS app for tracking local AI token usage.**

[English](README.md) · [简体中文](README.zh-CN.md)

[![macOS](https://img.shields.io/badge/macOS-13%2B-111827?style=flat-square&logo=apple&logoColor=white)](https://github.com/sin6626/koku)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20by%20egoist-2F6FED?style=flat-square)](https://github.com/egoist/mygo)
[![CGO](https://img.shields.io/badge/CGO-disabled-3D8F78?style=flat-square)](#build--run-no-xcode-required)
[![License](https://img.shields.io/badge/License-MIT-6B7280?style=flat-square)](#license)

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

- **Zero background residency**: No daemon, no LoginItem, no menu bar process. Open Koku when you want to check usage; close the window and it exits completely (`0` residual processes, `0.0%` idle CPU).
- **100% local & privacy-first**: Zero network requests, zero traffic interception, and zero credential access. Koku only performs read-only scans on local session logs written by your official CLI/IDE tools.
- **Fast & lossless incremental SQLite cache**: Tracks `inode + size + mtime + parsed_offset + state_json` per source file, seeks directly on append without breaking trailing partial lines, deduplicates across forked/archived logs via `event_key` `UPSERT`, and rescans 600+ unchanged files in ~10ms.
- **Native Metal GPU UI**: Written in pure Go (`CGO_ENABLED=0`) on top of **[MyGo](https://github.com/egoist/mygo)** by [@egoist](https://github.com/egoist)—no Electron, no WebView, and no Xcode required. Follows macOS system appearance by default with an in-app Auto / Light / Dark switcher and three restrained physics-based spring presets (`Snappy`, `Smooth`, `Gentle`).
- **Complete daily inspection workflow**:
  - **Calendar popover & chart drill-down**: Day / Week / Month / All granularities, `< >` period stepping, native month calendar popover with active-day indicators and quick presets (Today / Yesterday / 2 Days Ago), plus click-to-drill-down from multi-day bars straight into hourly detail.
  - **GitHub-style daily token heatmap**: 7-row x 26-week (Half Year) / 52-week (Full Year) contribution grid with quantile-scaled 5-level restrained greens, synced with active filters, hover breakdown, and click-to-jump into any day.
  - **Four-dimensional cross-filtering**: Combine **Time x Provider x Model x Project**, toggle Token / Cost sorting independently for models and projects, inspect period-over-period KPI deltas, and copy a clean Markdown summary (`⌘C`).
  - **Restrained visual semantics**: Deterministic same-family model shade ladders (Antigravity pine-green, Claude terracotta, Codex slate-blue) paired with an independent neutral graphite/slate ramp for project rankings.

---

## How It Works

1. **Read official local logs**: Claude Code, Codex, and Antigravity persist per-turn model `usage` counters locally to support session history and `--resume`. Koku reads those default directories under `os.UserHomeDir()` in read-only mode.
2. **Clean & deduplicate**: Normalizes provider-specific quirks—collapsing Claude streaming/forked duplicates, computing positive deltas and subtracting `cached_input_tokens` from raw Codex `input_tokens`, and decoding Antigravity `.db` protobuf `gen_metadata` via read-only snapshots whenever `transcript.jsonl` is absent.
3. **Incremental cache & pricing**: Stores normalized events in `~/Library/Caches/com.sin6626.koku/koku.sqlite` using pure-Go `modernc.org/sqlite`, maps Git worktrees and Orca bot workspaces to clean project names, and estimates equivalent API cost (USD) and cache savings from built-in official rates.
4. **Native GPU rendering**: Renders directly on macOS Metal via [MyGo](https://github.com/egoist/mygo) and exits cleanly on `OnWindowAllClosed`.

---

## Supported Data Sources

| Provider | Local Paths (read-only) | Deduplication & Normalization |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl` (main sessions + `subagents/*.jsonl`) | Deduplicated via `claude:<session_id>:<message.id>` `UPSERT` |
| **Codex** | `~/.codex/sessions/**/*.jsonl`, `~/.codex/archived_sessions/**/*.jsonl` | Positive delta from `total_token_usage`; subtracts `cached_input_tokens` from raw `input_tokens`; archive-safe |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` + fallback `conversations/*.db` (CLI & IDE) | Pure-Go protobuf decoding for `.db` sessions lacking `transcript.jsonl`; strict read-only snapshot for active WAL |

- Git worktrees (`~/orca/workspaces/<repo>/<branch>`, `<repo>/.claude/worktrees/<wt>`) automatically collapse to their main repository name.
- Optional custom pricing overrides can be placed at `~/.config/koku/pricing.json`.
- Theme preference is stored at `~/Library/Application Support/com.sin6626.koku/preferences.json`.

---

## Build & Run (No Xcode Required)

Requires **Go 1.27+** on macOS (`darwin/arm64` or `darwin/amd64`). No Xcode installation needed.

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

One-off appearance override without modifying saved preferences:

```sh
./dist/Koku.app/Contents/MacOS/Koku --theme=light   # light | dark | system
```

---

## Keyboard Shortcuts

| Shortcut | Action |
| --- | --- |
| `[` / `]` | Step period backward / forward |
| `T` | Jump back to today / current period |
| `⌘C` | Copy current view Markdown summary to clipboard |
| `⌘R` | Incremental refresh |
| `⇧⌘R` | Force full rescan (rebuild local cache) |
| `Esc` | Close calendar popover |
| `⌘W` / `⌘Q` | Close window and quit completely |

---

## Built With & Acknowledgements

- **[MyGo](https://github.com/egoist/mygo)** by **[@egoist](https://github.com/egoist)** — pure-Go cross-platform native GPU UI framework powering Koku's Metal rendering, layout, charts, and spring animations.
- **[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)** — pure-Go SQLite driver enabling `CGO_ENABLED=0` local caching.

---

## License

MIT
