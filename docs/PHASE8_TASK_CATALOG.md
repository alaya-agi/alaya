# Phase 8 — Task Catalog（Frozen）

**Status:** FROZEN（2026-12-21）
**Baseline:** code baseline commit `d866222`（P8.2 operational validation 发现 MCP proposal/entity ID 断链后修正并重新冻结；P8.2 后续文档提交不改变 Go 代码）
**Source:** 原 20 个候选任务草案全部保留（其中 T17/T20 暂缓，见 §4）+ 7 个补充任务（原草案已由本文件取代）
**Tasks:** 25 个 active 任务 = 20 个 accumulation + 5 个 evaluation；另有 2 个 deferred 候选

## 1. 已冻结的实验决策

| 项目 | 决定 |
| --- | --- |
| 任务来源 | 采用草案候选任务；补充 T21–T27 以满足 20 accumulation + 5 evaluation |
| 模型 | `opencode-go/deepseek-v4.1-flash`（Claude Code 2.1.353 实测可用；会出现 `unrecognized_model` 提示但调用成功） |
| Seed/Knowledge 隔离 | 采用**配置 + 工具权限限制**，不新增显式代码开关（T17 因此暂缓） |
| 基准快照 | **canonical-base replay**：所有实验臂从 `d866222` 的独立 clone 启动每个任务；ALAYA 状态跨任务延续，代码不继承上一任务输出 |
| 任务切分 | 任务 1–20 为 accumulation；任务 21–25 为 evaluation |
| 任务依赖 | 所有 active 任务均从相同 base 独立运行，不设置跨任务代码依赖 |
| 任务顺序 | 按本文件列出的顺序运行；任务可因环境失效在运行前标记 invalid，但不得在看到结果后替换 |

## 2. Active Tasks — Accumulation（20）

所有任务的 `base_commit` 均为 `d866222`；验收均要求相关测试通过且不破坏现有行为。

| ID | 类型 | 领域 | 任务要求 | 验收要点 | 难度 |
| --- | --- | --- | --- | --- | --- |
| P8-T01 | Implementation | Memory / CLI | 增加 Memory 生命周期命令（如 `memory archive` / `memory supersede`），复用既有状态转换与审计 | 合法/非法转换、审计/transition、检索过滤、CLI 测试 | 中 |
| P8-T02 | Implementation | Knowledge / CLI | 增加 Knowledge 生命周期命令（deprecate / retire 等），遵守治理与人类边界 | 转换校验、审计、默认检索行为、CLI 测试 | 中 |
| P8-T03 | Architecture | Knowledge | 为 Knowledge 引入 conflict / stale 表达与处理规则（不破坏现有状态机） | domain、迁移、检索、测试、设计说明 | 高 |
| P8-T04 | Architecture | Memory | Memory 内容级去重/合并策略与 CLI | 规范化、合并/保留 provenance、冲突处理、测试 | 高 |
| P8-T05 | Implementation | Proposal / CLI | 增加 CLI 创建 proposal（至少覆盖 Experience；可扩展到 Memory/Knowledge/Seed/Evaluation） | 严格 payload、隐私检查、治理级别、来源校验、CLI 测试 | 中 |
| P8-T06 | Implementation | Proposal / CLI | 增加 `proposal inspect <id>` 或等价详情输出（payload、决策、transition、audit） | JSON/文本输出、缺失 ID、历史完整 | 低 |
| P8-T07 | Implementation | MCP / Reliability | 为 proposal-creating MCP 工具增加幂等键（`alaya_submit_experience` / `alaya_propose_learning`） | 重试去重、并发、索引/审计、MCP 测试 | 中 |
| P8-T08 | Implementation | Event / CLI | 增加 CLI 事件提交命令（stdin 或 JSON payload），复用 ingestion 服务 | 校验、幂等、隐私/redaction、CLI 测试 | 中 |
| P8-T09 | Implementation | MCP / Context | `alaya_get_context` 支持 per-section limits（memory / knowledge / seed 分开），保持向后兼容 | schema、默认值、上限、MCP/CLI 测试 | 中 |
| P8-T10 | Debugging | Hooks / Task | 建立 hook 推断 task 与 manifest/MCP `task_id` 的明确关联（或元数据映射），并覆盖测试 | hook 输入/适配器、任务关联、端到端测试 | 中 |
| P8-T11 | Implementation | Backup | 备份保留/轮转策略（数量/时间/空间），不破坏现有 restore 语义 | 配置校验、清理边界、失败保护、测试 | 中 |
| P8-T12 | Implementation | Backup | no-replace restore 在无 hard-link 文件系统上的可移植回退或明确诊断 | 失败语义、原子性、跨平台测试/说明 | 中 |
| P8-T13 | Implementation | CLI / Ops | 扩展 `alaya doctor`：检查备份目录、hard-link 支持、schema/checksum 等运行就绪项 | 检查项、退出码、测试、文档 | 中 |
| P8-T14 | Implementation | Context | 在 Context projection/uncertainties 中暴露更多被省略/截断条目的信息（ID、类型、原因），而非仅计数 | 输出结构、预算边界、向后兼容、测试 | 中 |
| P8-T15 | Implementation | Capture | 为 `capture.retention_days` 清理行为增加审计/可观察性（清理数量、时间、失败） | 清理事务、审计记录、测试 | 中 |
| P8-T16 | Architecture | Evaluation | 为 Evaluation 增加后继/替代记录（append-only successor），保持不可变历史 | 迁移、状态、引用、查询、测试 | 高 |
| P8-T18 | Refactoring | MCP / Skill | 统一 MCP 工具描述、错误信息与 Skill 文档中关于 `evidence_refs`/事件 ID 的指引 | 文档一致性、错误信息可操作、相关测试 | 低 |
| P8-T19 | Implementation | CLI / Ops | 为 `alaya status` / `alaya doctor` 增加结构化 JSON 输出 | JSON schema、稳定字段、测试、文档 | 低 |
| P8-T26 | Implementation | Backup | 增加只读备份校验命令（如 `backup verify <file>`），复用现有 read-only 检查 | 合法/损坏/不存在文件、退出码、测试 | 低 |
| P8-T27 | Refactoring | Backup / CLI | 为 `backup create` / `backup restore` 增加结构化 `--json` 输出 | JSON 字段、兼容文本输出、测试 | 低 |

## 3. Active Tasks — Evaluation（5）

| ID | 类型 | 领域 | 任务要求 | 验收要点 | 难度 |
| --- | --- | --- | --- | --- | --- |
| P8-T21 | Implementation | Task / CLI | 增加 `task inspect <id>`，展示任务、会话/事件关联和已关联的 Experience/Proposal 摘要 | 缺失 ID、JSON/文本、关联完整性、测试 | 低 |
| P8-T22 | Implementation | Session / CLI | 增加 `session inspect <id>`，展示会话元数据、任务与事件时间线 | 缺失 ID、JSON/文本、排序、测试 | 低 |
| P8-T23 | Implementation | Agent / CLI | 增加 `agent inspect <id>`，展示 Agent 信息、会话/任务统计与最近活动 | 缺失 ID、JSON/文本、统计正确性、测试 | 低 |
| P8-T24 | Implementation | Event / CLI | 增加 `event inspect <id>`，展示事件 payload/metadata 与 correlation（遵守 redaction） | 脱敏/redaction、缺失 ID、JSON/文本、测试 | 低 |
| P8-T25 | Implementation | Backup / CLI | 增加 `backup list [--json]`，列出本地备份的时间、大小、schema 与只读校验信息 | 空目录、多文件、损坏文件、排序、测试 | 低 |

## 4. Deferred（不进入本轮 25 个 active 任务）

| ID | 原草案任务 | 暂缓原因 | 后续条件 |
| --- | --- | --- | --- |
| P8-T17 | Seed 投影/工具开关 | 已决定采用配置 + 工具权限隔离，不新增代码开关 | 若工具权限方案在 P8.2 验证不成立，再启用 |
| P8-T20 | Seed 后继修订（内容/Scope/lineage） | 会改变当前“无原地 Seed 修订”的实验边界 | 建议 P8.4 之后单独评审与实现 |

## 5. 冻结规则

- 任务目录冻结后不再增删；运行前失效的任务标记 invalid 并在报告中说明；
- 每个任务的 `base_commit` 固定为 `d866222`；若 P8.2 期间出现代码变更，必须先更新 baseline 并在 P8.3 前重新冻结；
- 任务失败/超时按统一规则记录，不以人工修改代码“救回”任务；
- 所有任务均需记录实际 Context、模型/CLI 版本、成本、测试结果与认知变更（见 Phase 8 Plan Appendix B）。
