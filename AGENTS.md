# Koku — Agent 协作与工程规范

本仓库为 Sin 的个人开源项目 **Koku**（轻量零后台常驻的 macOS 本地 AI Token 用量统计 App），由 **久遠真** 统筹推进。

## 核心产品约束

1. **零后台常驻**：严禁引入后台常驻 daemon、LoginItem 或常驻菜单栏进程；关闭窗口/退出应用即彻底释放所有资源。
2. **数据源边界（一期）**：仅解析官订阅三家源头的本地落盘文件，绝不额外扫描上层编排壳（Orca / T3 / Paseo）以免重复统计：
   - **Claude Code**：`~/.claude/projects/*/*.jsonl`
   - **Codex**：`~/.codex/sessions/**/*.jsonl` 与 `~/.codex/archived_sessions/**/*.jsonl`
   - **Antigravity**：`~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`（并对缺失 transcript 的 `.db` 做补充解析）
3. **增量缓存铁律（又快又不漏）**：
   - 本地缓存使用 SQLite，按文件路径记录 `inode + size + mtime + parsed_offset`。
   - 仅追加写入时 `seek` 到 `parsed_offset` 增量读取；文件缩小、替换或 inode 变化时整文件重扫。
   - 按 `source + session_id + event_key` 做 `UPSERT` 去重，确保文件归档移动不重算、不漏算。
   - 保留手动「强制全量重扫」入口，且 parser schema 升级时自动重建缓存。
4. **技术栈**：纯 Go（`CGO_ENABLED=0`，Go 1.27+）+ **MyGo (`github.com/egoist/mygo`) 原生 GPU 自绘 UI (`package ui` / `ui/chart`)**。
5. **视觉底色**：苹果原生克制工具风，**同时支持浅色与深色 UI**（默认跟随 macOS 系统主题自动切换，且应用内提供「跟随系统 / 浅色 / 深色」手动切换并持久化），简洁易用第一，拒绝浮夸光效、霓虹或花哨动效。
6. **分支与提交规范**：
   - 直接在 `main` 分支推进（按项目主指示）。
   - 使用 Conventional Commits 格式，描述信息使用中文。
   - 个人项目**不添加** `Co-Authored-By` 共同作者署名。

## 资产目录

- `assets/icon/koku-icon-1024.png`：方案 D 定稿 1024×1024 PNG 应用图标。
- `assets/icon/koku.icns`：macOS 标准多分辨率 `.icns` 图标。
- `docs/`：产品架构与交互设计文档。

## 维护要求

- 重大架构决策、数据格式变化或阶段切换时，同步更新本文件。
- 磁盘与内存珍贵（16GB Mac Mini），开发与测试结束后及时关闭启动的本地进程，避免遗留大体积临时构建产物。
