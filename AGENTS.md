# Koku — Agent 协作与工程规范

本仓库为 Sin 的个人开源项目 **Koku**（轻量零后台常驻的跨平台 macOS & Windows 本地 AI Token 用量统计 App，MIT 开源协议），由 **久遠真** 统筹推进。

## 核心产品约束

1. **零后台常驻**：严禁引入后台常驻 daemon、LoginItem 或常驻菜单栏进程；关闭窗口/退出应用即彻底释放所有资源。
2. **数据源边界（一期）**：仅解析官订阅三家源头的本地落盘文件，绝不额外扫描上层编排壳（Orca / T3 / Paseo）以免重复统计：
   - **Claude Code**：`~/.claude/projects/**/*.jsonl`（覆盖主会话与独立 `subagents/*.jsonl`，通过全局 `claude:<session_id>:<message.id>` 去重）
   - **Codex**：`~/.codex/sessions/**/*.jsonl` 与 `~/.codex/archived_sessions/**/*.jsonl`
   - **Antigravity**：`~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` 与 Orca 会话隔离目录 `<os.UserConfigDir()>/orca/agy-sessions/*/brain/*/.system_generated/logs/transcript.jsonl`（macOS 为 `~/Library/Application Support/orca/agy-sessions/`，Windows 为 `%AppData%\orca\agy-sessions\`；并对缺失 transcript 的 CLI/IDE/Orca `conversations/*.db` 做纯 Go protobuf 只读补解）
3. **增量扫描与历史持久化铁律（又快又不漏、永不抹除历史）**：
   - 本地账本使用 SQLite，按文件路径记录 `inode/FileIndex + size + mtime + parsed_offset`。
   - 仅追加写入时 `seek` 到 `parsed_offset` 增量读取；文件缩小、替换或 inode 变化时整文件重扫。
   - 按 `event_key` 做 `UPSERT` 去重，确保文件归档移动不重算、不漏算。
   - 保留手动「强制全量重扫」入口：**严禁执行全局 `DELETE FROM usage_events` 或 `DROP TABLE usage_events`**！全量重扫仅清空 `file_state` 并按现存文件路径先批量删除再统一 `UPSERT`（防止跨文件共享 `event_key` 被误删），同时对已删源文件的历史事件永久保留并按最新单价重算 `cost_usd`；Schema 升级一律采用非破坏性向前迁移（`migrateSchema` 幂等补列 + 仅重置 `file_state`）。
4. **技术栈**：纯 Go（`CGO_ENABLED=0`，Go 1.27+）+ **MyGo (`github.com/egoist/mygo`) 原生 GPU 自绘 UI (`package ui` / `ui/chart`)**。
5. **视觉底色**：苹果原生克制工具风，**同时支持浅色与深色 UI**（默认跟随 macOS 系统主题自动切换，且应用内提供「跟随系统 / 浅色 / 深色」手动切换并持久化），简洁易用第一，拒绝浮夸光效、霓虹或花哨动效。
6. **分支与提交规范**：
   - 直接在 `main` 分支推进（按项目主指示）。
   - 使用 **英文 Conventional Commits** 格式（例如 `feat: ...`、`fix: ...`、`docs: ...`、`chore: ...`）；已有历史提交不改写。
   - 个人项目**不添加** `Co-Authored-By` 共同作者署名。
   - 整套产品（含 Phase 2/3 真机验收）完成前仅做本地提交，验收通过后统一执行一次 `git push origin main`。
7. **无 Xcode 依赖打包约束**：
   - 严禁下载完整版 Xcode（保护本机磁盘）；本地仅使用纯 Go（`CGO_ENABLED=0`）与系统自带 `codesign` / `iconutil` 构建与验证，后续通过 GitHub Actions 自动打包发布。

## 开发环境与构建约束（Phase 0/1 已核实）

- **Go 工具链**：Homebrew 安装 `go1.27.4 darwin/arm64`（`/opt/homebrew/bin/go`），满足 `github.com/egoist/mygo@v0.10.0`（声明 `go 1.27.3`）要求。
- **核心依赖**：`github.com/egoist/mygo v0.10.0`（纯 Go `purego` 调 Metal / AppKit）+ `modernc.org/sqlite v1.63.0`（纯 Go SQLite），全程保持 `CGO_ENABLED=0`。
- **打包与 CI**：
  - macOS 本地零 Xcode 打包：`bash ./scripts/build-macos.sh`（或 `make app` / `make zip`），输出 `dist/Koku.app`（`CGO_ENABLED=0`，`assets/icon/koku.icns` + ad-hoc `codesign`，`dist/` 已被 `.gitignore` 忽略）。
  - Windows 零 CGO 打包：`scripts/build-windows.sh` / `scripts/build-windows.ps1`（或 `make win` / `make zip-windows`），通过纯 Go `scripts/gen_winres.go` 将 `assets/icon/koku.ico` + PerMonitorV2 DPI 清单 + 版本信息写入临时 `.syso` 并以 `-ldflags "-s -w -H=windowsgui"` 编译无黑框控制台的 `dist/Koku.exe`。
  - GitHub Actions：`.github/workflows/ci.yml`（`macos-latest` + `windows-latest` 双平台矩阵自动 vet/test/build）与 `.github/workflows/release.yml`（`v*` tag / 手动触发自动构建 macOS `arm64`/`amd64` `.zip` + `.dmg` 与 Windows `amd64`/`arm64` `.zip`，统一生成 `SHA256SUMS.txt` 发布 Release）。
- **跨平台持久化账本与偏好路径**：
  - SQLite 持久化账本（`SchemaVersion = "5"`，非破坏性向前迁移）：macOS 存放在 `~/Library/Application Support/com.sin6626.koku/koku.sqlite`；Windows / 其他 OS 使用 `os.UserConfigDir()`（Windows 为 `%AppData%\Koku\koku.sqlite`）。首次启动若新路径不存在且旧缓存路径（macOS `~/Library/Caches/com.sin6626.koku/koku.sqlite` / Windows `%LocalAppData%\Koku\koku.sqlite`）存在，优先通过 `VACUUM INTO`（失败则安全拷贝主库及 `-wal`/`-shm`）自动无损迁移，且绝不删除旧路径文件。
  - 用户偏好持久化（`internal/config`，默认 `theme_mode: "system"`）：macOS 保持 `~/Library/Application Support/com.sin6626.koku/preferences.json` 不变；Windows 使用 `os.UserConfigDir()`（`%AppData%\Koku\preferences.json`）。
  - 文件唯一标识（`internal/store`）：非 Windows 使用 `fileid_unix.go`（`syscall.Stat_t.Ino`），Windows 使用纯标准库 `fileid_windows.go`（`CreateFile` + `GetFileInformationByHandle` 的 `FileIndexHigh/Low`，零 CGO）。
  - 日志源环境变量覆盖：`DefaultSourcePaths()` 支持 `CLAUDE_CONFIG_DIR` 与 `CODEX_HOME`。
- **零后台与主题 API**：
  - 零后台：注册 `mygo.App.OnWindowAllClosed(func() { mygo.App.Quit() })` 确保关窗即彻底退出。
  - 双主题：`mygo.Theme.SetSource(mygo.ThemeSystem | mygo.ThemeLight | mygo.ThemeDark)` + `mygo.Theme.IsDark()` + `ui.Context.SetTheme(...)`。
- **关键数据语义约定**：
  - `UsageEvent` 统一口径：`InputTokens` 为**非缓存输入**，`TotalTokens = Input + Output + CacheRead + CacheWrite`（`ReasoningTokens` 属于 `OutputTokens` 子项，不重复叠加）。
  - **Codex** 原始 `input_tokens` 包含 `cached_input_tokens`，解析器自动扣除 `cached_input_tokens` 避免双计。
  - **Antigravity** 除 `~/.gemini/antigravity-cli/` 的 `transcript.jsonl` 外，同步动态扫描 `<os.UserConfigDir()>/orca/agy-sessions/<session-hash>/`（汇总 `conversation_summaries.db`、`brain/*/.system_generated/logs/transcript.jsonl` 与 `conversations/*.db`），并对缺失 transcript 的 `~/.gemini/antigravity-cli/conversations/*.db`、`~/.gemini/antigravity/conversations/*.db` 与 Orca `agy-sessions/*/conversations/*.db` 做纯 Go protobuf wire 解码只读补解（静态库使用 `immutable=1`，含活跃 `-wal` 时拷贝只读快照，绝不触碰目标文件）。
  - **项目归属归并与持久化账本（SchemaVersion = 5）**：除 Git worktree / `Documents/Project/<Org>/<repo>` 归并外，自动识别 `~/.orca/bots/<slug>` 并读取 `bot.json` 展示为 `Orca · <name>`（回退 `Orca · <slug>`），避免真实 bot 工作区落入 `其他 / 个人空间`；v5 起彻底废除破坏性 `DROP TABLE usage_events`，保证老会话 `.jsonl` 被用户删除后历史 Token 统计永久留存。
  - **视觉色系与交互约定（v0.3）**：模型拆解与 Tooltip 使用同族确定性明度色阶（`Palette.ModelColor`），项目排行使用独立中性石墨/石板灰阶梯（`Palette.ProjectRankColor`），两者严格区隔；支持四维联动筛选（时间 × 源头 × 模型 × 项目）、顶栏弹出式月历选择器（`internal/ui/calendar.go`，含活跃日微点与快捷今天/昨天/前天）、GitHub 绿墙样式每日 Token 热力图（`internal/ui/heatmap.go`，半年/全年切换、分位数 5 档绿阶、筛选联动、Hover 明细与点击跳日视图）、柱体点击下钻、环比变化、`Token / 金额` 排序切换与 `⌘C` 视图摘要复制。
  - **真机验证边界**：用户活跃在电脑前时，严禁通过 `cua-driver` 或拉起桌面 GUI 窗口抢占屏幕/键鼠，仅执行无头 `go vet / test / build` 与打包，由用户亲自验证。
  - **校验命令**：`CGO_ENABLED=0 go vet ./...`、`CGO_ENABLED=0 go test ./...`、`go test -race ./...`、`CGO_ENABLED=0 go build ./...`、`CGO_ENABLED=0 go run ./cmd/koku-check`。

## 资产目录

- `assets/icon/koku-icon-1024.png`：方案 D 定稿 1024×1024 PNG 应用图标。
- `assets/icon/koku.icns`：macOS 标准多分辨率 `.icns` 图标。
- `assets/icon/koku.ico`：Windows 标准多分辨率 `.ico` 图标（16/32/48/64/128/256px）。
- `LICENSE`：标准 MIT 开源协议（Copyright (c) 2026 sin6626）。
- `docs/`：产品架构与交互设计文档。

## 维护要求

- 重大架构决策、数据格式变化或阶段切换时，同步更新本文件。
- 磁盘与内存珍贵（16GB Mac Mini），开发与测试结束后及时关闭启动的本地进程，避免遗留大体积临时构建产物。
