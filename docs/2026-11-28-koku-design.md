# Koku（刻）产品与架构设计文档

- **日期**：2026-11-28
- **状态**：已定稿（Sin 批准按此审美推进，补充支持浅色/深色双主题与系统跟随）
- **仓库**：`https://github.com/sin6626/koku`（本地 `/Users/sin/Documents/Project/SinProject/koku`，`main` 分支）
- **图标资产**：方案 D 质感计量柱（`assets/icon/koku-icon-1024.png`、`assets/icon/koku.icns`）

---

## 1. 产品意图与定位

为 Sin 打造一个**极轻量、零后台常驻**的 macOS 本地 AI Token 统计小工具：平时不挂后台、不占菜单栏、不吃 16GB 内存；需要盘点 Token 消耗时随手打开，1 秒内看清「今天 / 本周 / 本月 / 全部」烧了多少 Token、三家官订阅源头各占多少、折合官方 API 多少钱、哪个仓库最费 Token，看完关窗即彻底退出释放资源。

### Goals（目标）
1. **秒开与零常驻**：启动瞬间先出缓存结果，后台毫秒级补扫增量并平滑刷新；关闭主窗口即完全退出进程。
2. **三家官方源头精准统计**：直读本地 **Claude Code**、**Codex**、**Antigravity** 原始日志，绝不重复计算 Orca / T3 / Paseo 等上层编排壳。
3. **增量缓存既快又不漏**：文件追加走字节偏移 `seek` 增量读，截断/替换自动重扫，文件归档移动靠唯一事件键 `UPSERT` 防重，提供一键「强制全量重扫」兜底。
4. **苹果原生浅色克制体验**：纯 Go + **MyGo (`github.com/egoist/mygo`)** 原生 GPU（Metal）自绘界面，单窗口清爽直给，易用性与信息清晰度排第一。

### Non-Goals（一期不做）
- 不做后台守护进程、系统菜单栏常驻图标、开机自启或定时弹窗通知。
- 不接入云端同步、账号登录、团队报表或实时网络抓包代理。
- 不统计 Orca / T3 / Paseo 等上层封装层日志。
- 不做复杂多级设置面板或深层单条对话正文阅读器（一期聚焦用量聚合与项目/模型排行）。

### Anti-Goals（坚决避免）
- 绝不引入 Electron / Chromium / WebView 导致启动慢、吃几百 MB 内存。
- 绝不做炫酷赛博黑底霓虹、花哨动效或塞满十几个小卡片的信息过载仪表盘。
- 绝不因为单纯依赖 `mtime` 导致漏账或重复记账。

---

## 2. 视觉方向（Interface Craft 五透镜）

- **Product**：开发者在日常高强度用多款 AI 编程工具间隙，随手打开核对 5 秒钟就关掉的本地 Token 计量账本。
- **Character**：**苹果原生克制**、**账单级清晰**、**安静的留白感**。
- **World**：macOS 系统设置、屏幕使用时间（Screen Time）与精密纸面账单，**完整支持浅色与深色双主题**（默认跟随 macOS 系统主题自动切换，且顶栏提供「跟随系统 / 浅色 / 深色」三态手动切换并持久化偏好）：
  - **浅色主题**：浅中性灰画布 `#F5F6F8`、纯白卡片 `#FFFFFF`、1px 发丝边框 `#E5E7EB`、主文字 `#111827`、次文字 `#6B7280`。
  - **深色主题（同样克制、绝不霓虹）**：苹果原生深炭灰画布 `#141619`、卡片表面 `#1C1F24`、1px 发丝边框 `#2B3038`、主文字 `#F3F4F6`、次文字 `#9CA3AF`。
  - 主强调色沿用方案 D 的苹果系统蓝（浅 `#2F6FED` / 深 `#5B8FF9`）；三家源头采用低饱和高辨识配色：
    - **Claude Code**：暖陶土橙（浅 `#D97742` / 深 `#E58D5C`）
    - **Codex**：苹果系统蓝（浅 `#2F6FED` / 深 `#5B8FF9`）
    - **Antigravity**：青碧绿（浅 `#2F9E7E` / 深 `#46B896`）
  - 所有数值统一等宽数字（`tabular-nums`），对齐便于扫读。
- **Moments**：
  1. 顶部一眼看清的三联核心数字（总 Token 含细分、折算等价账单 USD、缓存命中率）；
  2. 交互式堆叠柱状趋势图（悬停任意一天/小时即刻显示三家明细与折算金额）。
- **Signature**：右上角极简「增量同步状态」提示（如 `已同步 · 14ms` + 刷新按钮 + 右键/次级「全量重扫」），安静表达“无后台常驻但随开即新”的核心气质。

### 主界面布局（单窗口 880 × 620 默认，支持最小 720 × 520 响应式缩放）
1. **极简顶栏**：
   - 左：时间范围分段控件（`今日` / `本周` / `本月` / `全部`）
   - 中/偏右：源头快速筛选胶囊（`全部` / `Claude` / `Codex` / `Antigravity`）
   - 右：主题切换按钮（循环或分段切换 `跟随系统 / 浅色 / 深色`）+ 同步状态字样 + 刷新图标按钮 + 次级触发「强制全量重扫」
2. **核心汇总卡（全宽 3 列指标）**：
   - **总 Token**：大字号聚合值（如 `48.2M`），下方一行拆解 `输入` / `输出` / `缓存读` / `缓存写`
   - **等价 API 账单**：大字号美元估算值（如 `$64.80`），附温和注释“按官方单价估算”
   - **缓存命中率**：百分比（`Cache Read / (Input + Cache Read + Cache Write)`）+ 估算节省金额
3. **消耗趋势图（全宽白卡）**：
   - `今日` 切按小时（0–23 时），`本周` 按 7 天，`本月` 按 30 天，`全部` 按周/月聚合；
   - 三家源头堆叠柱状图（使用 MyGo `ui/chart` + `ui.Painter` 绘制），Hover 显示浮动明细卡。
4. **底部双列明细（50% / 50%）**：
   - **左卡：按工具与模型拆解**：展示各源头及其下的具体模型行（模型名、Token 总量、占比细条、等价账单）。
   - **右卡：按项目 / 仓库排行**：按 Token 降序排列本地仓库（如 `plate`、`Suzuri`、`SinPersonalSpace`、`KuonShin`），一眼揪出最烧 Token 的项目。

---

## 3. 数据源精确映射（已基于本机真实日志核实）

| 源头 | 扫描路径 | 核心字段映射 | 去重与防坑策略 |
| --- | --- | --- | --- |
| **Claude Code** | `~/.claude/projects/*/*.jsonl` | `message.usage`: `input_tokens`, `output_tokens`, `cache_creation_input_tokens`, `cache_read_input_tokens`; `message.model`; `timestamp`; `cwd` | 事件键 `claude:<session_id>:<message.id>`（无 `message.id` 用 `uuid`）；流式多行同 `message.id` 通过 `UPSERT` 保留最终完整用量，绝不重复叠加。 |
| **Codex** | `~/.codex/sessions/**/*.jsonl` 与 `~/.codex/archived_sessions/**/*.jsonl` | `session_meta`: `id`, `cwd`; `turn_context`: `model`; `event_msg(token_count)`: `info.total_token_usage` / `info.last_token_usage`（含 `cached_input_tokens`, `cache_write_input_tokens`, `reasoning_output_tokens`） | 记录每个文件上一个 `total_token_usage` 快照，按正向增量差值记账，屏蔽重复 `token_count` 广播；事件键 `codex:<session_id>:<ts_ms>:<total_tokens>`，`sessions/` 归档到 `archived_sessions/` 时 `UPSERT` 自动防重。 |
| **Antigravity** | 主：`~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`<br>辅：`conversation_summaries.db`（只读查工作区）；补充探测 `conversations/*.db` 与 `~/.gemini/antigravity/conversations/*.db` | `type == "PLANNER_RESPONSE"`: `created_at`, `model`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `step_index` | 事件键 `antigravity:<conv_id>:<step_index>`；只读打开 `conversation_summaries.db` 映射 `workspace_uris` → 项目名；一期优先覆盖 `transcript.jsonl`，并实现 `.db` 补解以防漏掉老会话/IDE 会话。 |

### 项目归属归并规则（我的默认判断）
- 从 `cwd` / `workspace_uris` 解析到目录路径后，若该路径属于 Git worktree（如 `~/orca/workspaces/<repo>/<branch>`），按 `.git` 指向或路径规约归并回主项目名（如 `Suzuri`），避免同一项目拆成十几个分支名；非项目目录归为 `其他 / 个人空间`。

---

## 4. 增量缓存防漏架构

缓存文件位于 `~/Library/Caches/com.sin6626.koku/koku.sqlite`（使用纯 Go SQLite 驱动 `modernc.org/sqlite`，保持 `CGO_ENABLED=0`）。

### 表结构
1. `meta(key TEXT PRIMARY KEY, value TEXT)`：存 `schema_version`、`last_scan_ms`、`last_full_scan_at`。解析器升级导致 `schema_version` 递增时，启动自动清库全量重建。
2. `file_state(path TEXT PRIMARY KEY, provider TEXT, inode INTEGER, size INTEGER, mtime_ns INTEGER, parsed_offset INTEGER, state_json TEXT, last_seen_scan_id INTEGER)`：
   - `state_json` 持久化断点续读上下文（如 Codex 当前 `session_id` / `cwd` / `model` / 上一次 `total_token_usage` 快照）。
3. `usage_events(event_key TEXT PRIMARY KEY, provider TEXT, session_id TEXT, project_name TEXT, model TEXT, ts_unix INTEGER, day_local TEXT, hour_local INTEGER, input_tokens INTEGER, output_tokens INTEGER, cache_read_tokens INTEGER, cache_write_tokens INTEGER, reasoning_tokens INTEGER, cost_usd REAL, source_path TEXT)`：
   - 建索引 `(day_local, provider)`、`(ts_unix)`、`(project_name)`。

### 扫描判定状态机
1. **秒开渲染**：App 启动后立即查 SQLite 渲染缓存数据（< 15ms）。
2. **后台并发增量扫描**（goroutine 扫描三家目录，汇总后一次性事务写入并触发 UI 重绘）：
   - `inode == old.inode && size == old.parsed_offset && mtime_ns == old.mtime_ns` → **跳过**。
   - `inode == old.inode && size > old.parsed_offset` → **`seek(parsed_offset)` 增量读取**；若末尾遇到不完整行（正在写入中尚未换行），停止推进 `parsed_offset` 到最后一个完整 `\n`，下次自动补读。
   - `inode != old.inode || size < old.parsed_offset` → 文件被重写/截断，删除该 `source_path` 关联事件并从字节 0 重扫。
   - 扫描结束后，仅清理已不存在路径的 `file_state` 记录（不盲删已归档迁移到新路径的 `usage_events`）。
3. **双保险兜底**：点击「强制全量重扫」时清空 `file_state` 与 `usage_events` 在事务内完整重建。

---

## 5. 官方单价折算表（估算口径）

- 内置 `internal/pricing` 静态单价表（USD / 1M tokens，区分 `input` / `output` / `cache_read` / `cache_write`），按模型名前缀匹配（覆盖 Claude Opus / Sonnet / Haiku、OpenAI GPT / o 系列、Gemini Pro / Flash 等）。
- 对于最新/内测模型标识（如 `claude-opus-5-5`、`gpt-6.2-astra`、`gemini-4-neon-high`），映射至同系列旗舰公开单价，并在 UI 标明「参考估算」。
- 支持可选用户覆盖文件 `~/.config/koku/pricing.json`，免改代码随时更新单价。

---

## 6. 技术栈与实施路线

- **语言与框架**：Go 1.27+（`CGO_ENABLED=0`）+ **MyGo (`github.com/egoist/mygo`)** 原生 GPU UI（macOS Metal 渲染）+ `modernc.org/sqlite`。
- **代码分层**：
  - `cmd/koku`：应用生命周期与零后台退出配置
  - `internal/model`：统一领域模型与聚合查询结果
  - `internal/pricing`：单价表与折算逻辑
  - `internal/parser/{claude,codex,antigravity}`：三家纯函数解析器 + 详尽单测
  - `internal/store`：SQLite 增量缓存引擎与并发扫描器
  - `internal/ui`：MyGo 原生浅色组件、趋势图与交互状态

### 分阶段实施计划（审批通过后启动）
1. **Phase 0（环境与框架探路）**：安装 Go 1.27+，跑通最小 MyGo 原生窗口、Metal 渲染、`ui/chart` 绘制及 `.app` 打包（嵌入方案 D `.icns`）。
2. **Phase 1（数据与增量缓存引擎）**：落地三家解析器 + SQLite 增量缓存 + 单元测试，并用本机真实日志做全量 vs 增量一致性校验（确保 0 差异、0 漏账）。
3. **Phase 2（苹果原生浅色 UI 与交互）**：按已确认视觉原型用 MyGo `package ui` 完整实现主界面、时间/源头切换、悬停明细、强制全量重扫与空态。
4. **Phase 3（打包与内存验收）**：打磨细节、构建 `Koku.app`，实测冷启动耗时、内存占用与关窗 0 残留退出。

---

## 7. 我已做的默认决策清单（供审阅确认）

以下细节我已先按最合理的默认值定好，如有异议直接改：
1. **等价账单货币**：默认美元 `USD`（和各家官方定价一致，免汇率漂移）。
2. **缓存命中率纳入核心指标**：放在汇总条第三列，顺手直观看到缓存省了多少钱。
3. **Git worktree 归并**：像 `orca/workspaces/Suzuri/xxx` 自动归并到主仓库名 `Suzuri`，避免项目榜碎成一堆分支名。
4. **关闭主窗口即彻底退出**：macOS 上点左上角红叉直接 `Quit`，不留 Dock 驻留进程，严守零后台红线。
