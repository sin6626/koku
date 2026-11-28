# Koku（刻）

A lightweight, zero-background macOS native app for tracking local AI token usage across **Claude Code**, **Codex**, and **Antigravity**.

轻量、零后台常驻的 macOS 本地 AI Token 用量统计工具：平时不挂后台、不占菜单栏、不吃内存，打开秒看数据，关窗即彻底退出释放全部资源。

## Highlights

- **Zero background residency**: No daemon, no LoginItem, no menu bar agent. Closing the window immediately quits the process (`0` residual processes).
- **100% local & privacy-first**: Reads only local official log files on disk—no network calls, no telemetry, no account login, and no double-counting of upper orchestrators (Orca / T3 / Paseo).
- **Fast & lossless incremental SQLite cache**: Tracks `inode + size + mtime + parsed_offset + state_json` per file, seeks on append, safeguards incomplete trailing lines, deduplicates across forked/archived files via `event_key` `UPSERT`, and offers one-click **Force Full Rescan** (`⇧⌘R`).
- **Native Metal GPU UI with Light & Dark themes**: Pure Go (`CGO_ENABLED=0`) powered by [MyGo](https://github.com/egoist/mygo). Follows macOS system appearance by default with an in-app `Auto / Light / Dark` toggle persisted to `~/Library/Application Support/com.sin6626.koku/preferences.json`.
- **Actionable breakdowns**:
  - Time windows: `Today` (hourly), `Week` (7 days), `Month` (30 days), `All` (auto day/week/month)
  - Provider filter pills (`Claude Code`, `Codex`, `Antigravity`) + clickable project filter
  - KPI strip: Total Tokens (Input / Output / Cache Read / Cache Write), Equivalent API Cost (USD), and Cache Hit Rate + Estimated Savings
  - Interactive stacked trend chart with hover inspection
  - Expandable per-model breakdown and worktree-merged repository ranking

## Data Sources

| Provider | Local Paths | Notes |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl` (main sessions + `subagents/*.jsonl`) | Streaming chunks and forked/resumed session duplicates collapsed via `claude:<session_id>:<message.id>` |
| **Codex** | `~/.codex/sessions/**/*.jsonl`, `~/.codex/archived_sessions/**/*.jsonl` | Delta-computed from `total_token_usage`, subtracts `cached_input_tokens` from raw `input_tokens`, deduplicates archive moves |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` + read-only fallback on `conversations/*.db` (CLI & IDE) | Pure-Go protobuf decoding for `.db` sessions lacking `transcript.jsonl`; strict read-only (`immutable=1` / snapshot copy for active WAL) |

Custom API pricing overrides can optionally be placed in `~/.config/koku/pricing.json`.

## Build & Run (No Xcode Required)

Requires **Go 1.27+** on macOS (`darwin/arm64` or `darwin/amd64`).

```sh
# Run unit tests & static checks
make vet test

# Run real-data incremental vs full consistency verification against local logs
make check

# Build signed dist/Koku.app (pure Go + system codesign, no Xcode)
make app

# Launch Koku.app
open dist/Koku.app
```

You can also pass `--theme=light|dark|system` (or `KOKU_THEME=...`) for a one-off session appearance override without modifying saved preferences.

## Keyboard Shortcuts

- `⌘R`: Incremental refresh
- `⇧⌘R`: Force full rescan
- `⌘W` / `⌘Q`: Close window and quit completely

## License

MIT
