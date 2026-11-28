# Koku（刻）

轻量、零后台常驻的 macOS 本地 AI Token 用量统计小工具。

> 不挂后台、不吃内存，想看的时候打开瞄一眼，关掉即彻底释放资源。

## 定位与原则

- **零后台常驻**：无常驻 daemon、无菜单栏驻留进程，按需打开，关闭即退出。
- **直读官方本地源头**：一期支持 **Claude Code**、**Codex**、**Antigravity** 三家官方 CLI/本地落盘数据，不重复统计上层壳（如 Orca / T3）。
- **增量缓存、既快又不漏**：基于文件指纹（inode + size + mtime）与字节偏移量增量解析，配合本地 SQLite UPSERT 去重与全量重扫兜底。
- **原生 GPU 轻量界面**：基于纯 Go 跨端框架 [MyGo](https://github.com/egoist/mygo)（macOS Metal 自绘，无 WebView / 无 Electron），苹果原生浅色克制工具风。

## 核心能力（规划）

- 今日 / 本周 / 本月 / 全部总 Token 概览（区分 Input / Output / Cache Read / Cache Write 与缓存命中率）
- 按官方 API 单价折算的等价账单（USD）
- 按天 / 按小时趋势柱状图（按三家来源堆叠）
- 按工具与模型拆解明细
- 按项目 / 仓库消耗排行

## 状态

设计阶段（`/brainstorming` 架构与界面原型对齐中）。
