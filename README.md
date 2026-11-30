<div align="center">

<img src="assets/icon/koku-icon-badge.png" alt="Koku App Icon" width="96" height="96" />

# Koku（刻）

**A lightweight, zero-background native macOS app for tracking local AI token usage.**

轻量、零后台常驻的 macOS 本地 AI Token 用量统计工具 —— 随开随看，关窗即彻底释放全部内存。

[![macOS](https://img.shields.io/badge/macOS-13%2B-111827?style=flat-square&logo=apple&logoColor=white)](https://github.com/sin6626/koku)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20Metal%20GPU-2F6FED?style=flat-square)](https://github.com/egoist/mygo)
[![CGO](https://img.shields.io/badge/CGO-disabled-3D8F78?style=flat-square)](#build--run-no-xcode-required)
[![License](https://img.shields.io/badge/License-MIT-6B7280?style=flat-square)](#license)

</div>

---

## Screenshots

<table>
  <tr>
    <td align="center" width="50%">
      <strong>Light Mode — Model Shade Ladders &amp; GitHub-Style Heatmap</strong><br/>
      <sub>浅色模式：模型同族色阶、独立项目灰阶与每日消耗热力图</sub>
    </td>
    <td align="center" width="50%">
      <strong>Dark Mode — Native Calendar Popover &amp; Hourly Trend</strong><br/>
      <sub>深色模式：弹出式月历选择器、活跃日微点与按小时趋势</sub>
    </td>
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

- **Zero background residency**：No daemon, no LoginItem, no menu bar icon. Closing the window immediately exits the process (`0` residual processes, `0.0%` idle CPU).
- **100% local & privacy-first**：Never calls the network, never intercepts traffic, and never touches your login credentials. Strictly read-only scanning of local session files written by your official CLI/IDE tools.
- **Fast & lossless incremental SQLite cache**：Tracks `inode + size + mtime + parsed_offset + state_json` per source file, seeks on append without breaking incomplete trailing lines, deduplicates across forked/archived files via `event_key` `UPSERT`, and rescans 600+ unchanged files in ~10ms.
- **Restrained Apple-native Metal GPU UI**：Built in pure Go (`CGO_ENABLED=0`) with [MyGo](https://github.com/egoist/mygo) (no Electron, no WebView). Follows macOS system appearance by default with an in-app `自动 / 浅色 / 深色` toggle and three physics-based spring presets (`Snappy`, `Smooth`, `Gentle`).
- **Complete daily inspection workflow**：
  - **Calendar popover & chart drill-down**：`日` / `周` / `月` / `全部` granularities, `< >` period stepping, native month calendar popover with active-day dots and `今天 / 昨天 / 前天` quick picks, plus click-to-drill-down from week/month/all bars straight into daily hourly detail.
  - **GitHub-style daily token heatmap**：7-row × `半年 (26w)` / `全年 (52w)` contribution grid with quantile-scaled 5-level restrained greens, synced with active filters, hover breakdown, and click-to-jump into any day.
  - **Four-dimensional cross-filtering**：Combine **Time × Provider × Model × Project**, switch `Token / 金额` sorting independently for models and projects, inspect period-over-period KPI deltas, and copy a clean Markdown summary (`⌘C`).
  - **Clear visual semantics**：Deterministic same-family model shade ladders (Antigravity pine-green, Claude terracotta, Codex slate-blue) paired with an independent neutral graphite/slate ramp for project rankings.

---

## How It Works

1. **Read official local logs**：Claude Code, Codex, and Antigravity persist per-turn model `usage` counters locally to support session history and `--resume`. Koku reads those files directly under `os.UserHomeDir()` in read-only mode.
2. **Clean & deduplicate**：Normalizes provider quirks—collapsing Claude streaming/forked duplicates, taking positive deltas and subtracting `cached_input_tokens` from raw Codex `input_tokens`, and decoding Antigravity `.db` protobuf `gen_metadata` via read-only snapshots when `transcript.jsonl` is absent.
3. **Incremental cache & pricing**：Stores normalized events in `~/Library/Caches/com.sin6626.koku/koku.sqlite` (pure-Go `modernc.org/sqlite`), maps worktrees and Orca bot directories to clean project names, and estimates equivalent API cost (USD) and cache savings from built-in official rates.
4. **Native GPU rendering**：Renders directly on macOS Metal with zero WebView overhead and quits cleanly via `OnWindowAllClosed`.

---

## Supported Data Sources

| Provider | Local Paths (read-only) | Deduplication & Normalization |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl` (main sessions + `subagents/*.jsonl`) | Deduplicated via `claude:<session_id>:<message.id>` `UPSERT` |
| **Codex** | `~/.codex/sessions/**/*.jsonl`, `~/.codex/archived_sessions/**/*.jsonl` | Positive delta from `total_token_usage`; subtracts `cached_input_tokens` from raw `input_tokens`; archive-safe |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` + fallback `conversations/*.db` (CLI & IDE) | Pure-Go protobuf decoding for `.db` sessions lacking `transcript.jsonl`; strict read-only snapshot for active WAL |

- Worktrees (`~/orca/workspaces/<repo>/<branch>`, `<repo>/.claude/worktrees/<wt>`) automatically collapse to their main repository name.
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

One-off appearance override without changing saved preferences:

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

## License

MIT
