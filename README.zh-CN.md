<div align="center">

<img src="assets/icon/koku-icon-badge.png" alt="Koku 应用图标" width="96" height="96" />

# Koku（刻）

**轻量、零后台常驻的跨平台原生本地 AI Token 用量统计工具（支持 macOS 与 Windows）。**

[English](README.md) · [简体中文](README.zh-CN.md)

[![macOS](https://img.shields.io/badge/macOS-13%2B-111827?style=flat-square&logo=apple&logoColor=white)](https://github.com/sin6626/koku)
[![Windows](https://img.shields.io/badge/Windows-10%2F11-0078D4?style=flat-square&logo=windows&logoColor=white)](https://github.com/sin6626/koku)
[![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev)
[![MyGo](https://img.shields.io/badge/UI-MyGo%20by%20egoist-2F6FED?style=flat-square)](https://github.com/egoist/mygo)
[![CGO](https://img.shields.io/badge/CGO-disabled-3D8F78?style=flat-square)](#构建与运行零-cgo)
[![License](https://img.shields.io/badge/License-MIT-6B7280?style=flat-square)](LICENSE)

</div>

---

## 界面预览

<table>
  <tr>
    <td align="center" width="50%"><strong>浅色模式 — 模型同族色阶与每日消耗热力图</strong></td>
    <td align="center" width="50%"><strong>深色模式 — 弹出式月历选择器与按小时趋势</strong></td>
  </tr>
  <tr>
    <td>
      <img src="assets/screenshots/heatmap-light.png" alt="Koku 浅色模式：模型同族色阶与每日热力图" width="100%" />
    </td>
    <td>
      <img src="assets/screenshots/calendar-dark.png" alt="Koku 深色模式：弹出式月历与按小时趋势" width="100%" />
    </td>
  </tr>
</table>

---

## 核心特性

- **零后台常驻**：无后台守护进程、无开机自启、无菜单栏或系统托盘驻留。想看的时候打开瞄一眼，关闭窗口即彻底退出并释放全部内存（`0` 残留进程，静止 `0.0%` CPU）。
- **100% 本地与隐私优先**：全程不联网、不抓包、不碰登录凭证，仅以只读方式扫描官方 CLI/IDE 落盘在本机硬盘的会话日志，绝不重复计算上层编排壳（如 Orca / T3 / Paseo）。
- **极速且持久可靠的本地 SQLite 账本**：按源文件记录唯一标识（POSIX `inode` / Windows `FileIndex`）、`size`、`mtime`、`parsed_offset` 与 `state_json`，追加写入直接 `seek` 增量读取并保护末尾半行，按唯一事件键 `UPSERT` 跨文件去重，600+ 未变更文件二次刷新仅需约 10ms。即使后续清理删除了老会话 `.jsonl` 源文件，已入库的历史 Token 统计在增量刷新、全量重扫与 Schema 升级中均会永久保留。
- **macOS 与 Windows 原生 GPU 界面**：基于 **[@egoist](https://github.com/egoist)** 开发的纯 Go 跨端框架 **[MyGo](https://github.com/egoist/mygo)**（`CGO_ENABLED=0`，无 Electron、无 WebView、无需 Xcode / C 工具链）构建。默认跟随系统外观，内置「自动 / 浅色 / 深色」三态切换与三套克制的物理弹簧动效（`Snappy`、`Smooth`、`Gentle`）。
- **完整的日常统计与下钻体验**：
  - **弹出式月历与图表下钻**：支持 `日 / 周 / 月 / 全部` 四档粒度、`< >` 自由翻期、原生弹出月历（带活跃日微点与「今天 / 昨天 / 前天」快捷项），且支持点击周/月/全部柱体直接下钻到单日按小时明细。
  - **GitHub 绿墙样式每日热力图**：7 行 × 半年（26 周）/ 全年（52 周）每日消耗格子墙，按分位数自动映射 5 档克制绿阶，联动当前筛选条件，悬停查看当日明细，点击任意日期直接跳入当天视图。
  - **四维联动筛选与排序**：支持 **时间 × 源头 × 模型 × 项目** 四维组合下钻、模型与项目独立切换 `Token / 金额` 排序、KPI 周期环比变化提示，以及一键复制 Markdown 摘要（`⌘C` / `Ctrl+C`）。
  - **克制清晰的视觉语义**：同系列模型共享主题色系并以明度色阶区分（Antigravity 青松绿、Claude 暖陶土、Codex 雾霭蓝），项目排行使用独立中性石墨灰阶梯，彻底避免撞色。

---

## 工作原理

1. **只读三家本地落盘日志**：Claude Code、Codex 与 Antigravity 为了支持会话历史与 `--resume`，会在用户家目录（`os.UserHomeDir()`）及 Orca 隔离会话目录（`os.UserConfigDir()/orca/agy-sessions/`）下保存每轮模型调用的 `usage` 计数。Koku 直接以只读模式读取这些默认目录（支持 `CLAUDE_CONFIG_DIR` 与 `CODEX_HOME` 环境变量覆盖）。
2. **清洗与去重**：针对三家不同格式做精确归一化——合并 Claude 流式与分叉重复记录、对 Codex `total_token_usage` 取正向差值并从原始 `input_tokens` 扣除已包含的 `cached_input_tokens`、对缺失 `transcript.jsonl` 的 Antigravity `.db` 使用纯 Go Protobuf 只读快照补解。
3. **持久化账本与等价折算**：归一化事件写入持久化应用数据目录中的 SQLite 账本（纯 Go `modernc.org/sqlite`，旧版本存放在缓存目录的数据库会在首次启动时自动无损迁移，且不删除旧文件），自动将 macOS 与 Windows 的 Git worktree 及 Orca bot 目录归并为清晰的项目名，并按内置官方公开单价折算等价 API 账单（USD）与缓存节省金额。清理磁盘上的历史 `.jsonl` 日志后，Koku 仍会永久保留已统计的历史记录。
4. **原生 GPU 渲染**：通过 **[MyGo](https://github.com/egoist/mygo)** 在 macOS（Metal）与 Windows（Direct3D）原生绘制界面，注册 `OnWindowAllClosed` 实现关窗即彻底退出。

---

## 支持的数据源与本地路径

| 源头 | 本地只读路径 | 去重与口径说明 |
| --- | --- | --- |
| **Claude Code** | `~/.claude/projects/**/*.jsonl`（或 `$CLAUDE_CONFIG_DIR/projects`，含主会话与 `subagents/*.jsonl`） | 通过 `claude:<session_id>:<message.id>` 执行 `UPSERT` 防重 |
| **Codex** | `~/.codex/sessions/**/*.jsonl`、`~/.codex/archived_sessions/**/*.jsonl`（或 `$CODEX_HOME`） | 基于 `total_token_usage` 正向差值记账，自动扣除 `cached_input_tokens`，归档迁移不重算 |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`、Orca 隔离会话目录（macOS `~/Library/Application Support/orca/agy-sessions/*/`、Windows `%AppData%\orca\agy-sessions\*\`）+ 兜底 `conversations/*.db`（CLI / IDE / Orca） | 纯 Go Protobuf 解码缺失 `transcript.jsonl` 的 `.db` 会话；活跃 WAL 库通过只读快照读取，不锁主程序；跨目录按 `convID` 防重 |

- Git worktree（如 `~/orca/workspaces/<repo>/<branch>`、`<repo>/.claude/worktrees/<wt>` 及 Windows 路径 `C:\Users\<user>\orca\workspaces\<repo>\<branch>`）会自动归并回主仓库名称。
- 本地持久化 SQLite 账本路径（首次启动时自动从旧版 `Caches` / `%LocalAppData%` 路径无损迁移，且保留原文件）：
  - **macOS**：`~/Library/Application Support/com.sin6626.koku/koku.sqlite`
  - **Windows**：`%AppData%\Koku\koku.sqlite`
- 外观主题偏好路径：
  - **macOS**：`~/Library/Application Support/com.sin6626.koku/preferences.json`
  - **Windows**：`%AppData%\Koku\preferences.json`
- 如需自定义单价，可在 `~/.config/koku/pricing.json` 中放置覆盖配置（执行全量重扫时会同步按最新单价重算现存与已保留历史事件的折算金额）。

---

## 构建与运行（零 CGO）

需要 **Go 1.27+**，全程 `CGO_ENABLED=0`，无需 Xcode 或 C 编译器工具链。

### macOS（`darwin/arm64` 或 `darwin/amd64`）

```sh
# 运行静态检查、单元测试与竞态检测
make vet test
go test -race ./...

# 使用本机真实日志校验增量扫描与全量扫描 0 差异
make check

# 构建已签名的 dist/Koku.app（纯 Go + 系统自带 codesign）
make app

# 启动 Koku.app（或将 dist/Koku.app 拖入 /Applications）
open dist/Koku.app
```

### Windows（`windows/amd64` 或 `windows/arm64`）

```powershell
# 运行静态检查与单元测试
$env:CGO_ENABLED = "0"
go vet ./...
go test -count=1 ./...

# 构建 dist/Koku.exe（纯 GUI 子系统无黑框控制台，内置多分辨率图标与 PerMonitorV2 高分屏清单）
./scripts/build-windows.ps1 -Arch amd64

# 构建并打包发布压缩包（dist/Koku-<版本号>-windows-amd64.zip）
./scripts/build-windows.ps1 -Arch amd64 -PackageArchive
```

也支持在 macOS / Linux 下通过 `make win`（或 `bash ./scripts/build-windows.sh`）直接交叉编译带嵌入图标的 `dist/Koku.exe`。

支持通过启动参数临时指定外观主题（不改写本地偏好）：

```sh
./dist/Koku.app/Contents/MacOS/Koku --theme=light   # macOS：light | dark | system
.\dist\Koku.exe --theme=dark                        # Windows：light | dark | system
```

---

## 快捷键

| macOS | Windows | 功能 |
| --- | --- | --- |
| `[` / `]` | `[` / `]` | 向前 / 向后翻一个周期 |
| `T` | `T` | 快速回到今天 / 当前周期 |
| `⌘C` | `Ctrl+C` | 复制当前视图的 Markdown 摘要到剪贴板 |
| `⌘R` | `Ctrl+R` | 增量刷新 |
| `⇧⌘R` | `Ctrl+Shift+R` | 强制全量重扫（重扫磁盘现存日志，保留已删源文件历史记录） |
| `Esc` | `Esc` | 关闭弹出月历 |
| `⌘W` / `⌘Q` | `Ctrl+W` / `Alt+F4` | 关闭窗口并彻底退出进程 |

---

## 技术栈与致谢

- **[MyGo](https://github.com/egoist/mygo)**（作者：**[@egoist](https://github.com/egoist)**）—— 纯 Go 跨端原生 GPU UI 框架，驱动 Koku 在 macOS 与 Windows 上的原生渲染、布局、图表与物理弹簧动效。
- **[modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite)** —— 纯 Go SQLite 驱动，实现零 CGO 本地增量缓存。

---

## 开源协议

[MIT](LICENSE)
