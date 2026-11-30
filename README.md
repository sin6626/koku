# Koku（刻）

A lightweight, zero-background macOS native app for tracking local AI token usage across **Claude Code**, **Codex**, and **Antigravity**.

轻量、零后台常驻的 macOS 本地 AI Token 用量统计工具：平时不挂后台、不占菜单栏、不吃内存，打开秒看数据，关窗即彻底退出释放全部资源。

## Highlights

- **Zero background residency**: No daemon, no LoginItem, no menu bar agent. Closing the window immediately quits the process (`0` residual processes, `0.0%` idle CPU).
- **100% local & privacy-first**: Reads only local official log files on disk—no network calls, no telemetry, no account login, and no double-counting of upper orchestrators (Orca / T3 / Paseo).
- **Fast & lossless incremental SQLite cache**: Tracks `inode + size + mtime + parsed_offset + state_json` per file, seeks on append, safeguards incomplete trailing lines, deduplicates across forked/archived files via `event_key` `UPSERT`, auto-rebuilds on schema upgrades, and offers one-click **Force Full Rescan** (`⇧⌘R`).
- **Native Metal GPU UI with Light & Dark themes**: Pure Go (`CGO_ENABLED=0`) powered by [MyGo](https://github.com/egoist/mygo). Follows macOS system appearance by default with an in-app `自动 / 浅色 / 深色` toggle persisted to `~/Library/Application Support/com.sin6626.koku/preferences.json`.
- **Full daily workflow & four-dimensional exploration (`v0.3`)**:
  - **Calendar popover & chart drill-down**: `日` (hourly), `周` (Mon–Sun calendar week), `月` (calendar month), and `全部` (auto day/week/month) with `< >` period stepping, a native light/dark **Calendar Popover** (month paging, active-day dots, `今天 / 昨天 / 前天` quick picks, disabled future dates), and click-to-drill-down from week/month/all bars straight into day/week/month detail.
  - **GitHub-style daily token heatmap**: 7-row × 26-week (`半年`) / 52-week (`全年`) daily contribution grid with 5 restrained light/dark green levels (quantile-scaled), synced with active Provider/Model/Project filters, displaying active days / streak / peak, hover details, and click-to-jump into any day's hourly breakdown.
  - **Four-dimensional cross-filtering**: Combine **Time × Provider × Model × Project** (`仅看此模型` inside expanded model details + clickable project rows + removable filter chips).
  - **Restrained visual hierarchy**: Deterministic **same-family model shade ladders** (Antigravity pine-green, Claude terracotta, Codex slate-blue) distinguish sibling models at a glance, while Project Ranking uses an **independent neutral graphite/slate ramp** with text-only provider breakdowns on hover/selection.
  - **Bill-grade hover tooltip**: Smart left/right-flipping tooltip showing exact time window, total tokens, USD cost, request count, `Input / Output / Cache Read / Cache Write / Reasoning` split, and Top 4 models (`+N 其他模型`).
  - **Period-over-period comparison & sorting**: Subtle previous-period deltas (`较昨日` / `较前日` / `较上周` / `较上月`) on KPI cards, independent `Token / 金额` sort toggles on Models and Projects cards, and one-click Markdown summary copy (`⌘C`).

## Data Sources

| Provider | Local Paths | Notes |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl` (main sessions + `subagents/*.jsonl`) | Streaming chunks and forked/resumed session duplicates collapsed via `claude:<session_id>:<message.id>` |
| **Codex** | `~/.codex/sessions/**/*.jsonl`, `~/.codex/archived_sessions/**/*.jsonl` | Delta-computed from `total_token_usage`, subtracts `cached_input_tokens` from raw `input_tokens`, deduplicates archive moves |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` + read-only fallback on `conversations/*.db` (CLI & IDE) | Pure-Go protobuf decoding for `.db` sessions lacking `transcript.jsonl`; strict read-only (`immutable=1` / snapshot copy for active WAL) |

Worktrees (`~/orca/workspaces/<repo>/<branch>`, `<repo>/.claude/worktrees/<wt>`) automatically collapse to their main repository name, and Orca bot workspaces (`~/.orca/bots/<slug>`) resolve cleanly via `bot.json` (`Orca · <name>`).

Custom API pricing overrides can optionally be placed in `~/.config/koku/pricing.json`.

## Build & Run (No Xcode Required)

Requires **Go 1.27+** on macOS (`darwin/arm64` or `darwin/amd64`).

```sh
# Run unit tests, race checks & static checks
make vet test
go test -race ./...

# Run real-data incremental vs full consistency verification against local logs
make check

# Build signed dist/Koku.app (pure Go + system codesign, no Xcode)
make app

# Launch Koku.app
open dist/Koku.app
```

You can also pass `--theme=light|dark|system` (or `KOKU_THEME=...`) for a one-off session appearance override without modifying saved preferences.

## Keyboard Shortcuts

- `[` / `]`: Step period backward / forward
- `T`: Jump back to today / current period
- `⌘C`: Copy current view Markdown summary to clipboard
- `⌘R`: Incremental refresh
- `⇧⌘R`: Force full rescan
- `⌘W` / `⌘Q`: Close window and quit completely

## License

MIT
