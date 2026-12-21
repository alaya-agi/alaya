# Phase 8 — Task Catalog（Draft）

**Status:** DRAFT — 未冻结，不可直接用于 P8.3/P8.4
**Date:** 2026-12-21
**Baseline for candidate selection:** current `main`（`a88f1f9`）；每个任务的最终 `base_commit` 需按 P8.2 的基准快照策略单独确定
**Sources:** `README.md` / `TECHNICAL_DECISIONS.md` 的已知限制、CLI 现状核查、P8.1 探针发现

本文件是 P8.2-03“建立首批真实任务目录”的候选池，而不是已确认的任务清单。任务需由维护者确认、替换或补充，并在 P8.2 冻结以下字段：`base_commit`、依赖、验收标准、accumulation/evaluation 归属，以及 canonical-base replay 还是 per-arm sequential evolution。

## 1. 使用约束

- 优先选择真实交付任务，不人为制造无价值任务；
- 每个任务必须有客观验收（测试、CLI 行为、迁移或审查），且能在单个任务会话内完成；
- 避免在 P8.3/P8.4 中途修改实验臂所依赖的认知核心行为；若必须修改，所有臂必须使用相同 base commit 并记录对 treatment 的影响；
- `P8-T17`（Seed/Knowledge 工具开关）若被选中，应作为 P8.2 的环境前置任务，而不是 P8.3 的积累任务；
- `P8-T20`（Seed 后继修订）会改变当前“无原地修订”的实验边界，建议排在 P8.4 之后或单独评审。

## 2. 候选任务

| ID | 类型 | 领域 | 任务（draft requirement） | 验收要点（draft） | 备注 |
| --- | --- | --- | --- | --- | --- |
| P8-T01 | Implementation | Memory / CLI | 增加 Memory 生命周期命令（如 `memory archive` / `memory supersede`），复用既有状态转换与审计 | CLI 测试覆盖合法/非法转换、审计/transition 记录、检索过滤 | 当前 `alaya memory` 只有 `search` |
| P8-T02 | Implementation | Knowledge / CLI | 增加 Knowledge 生命周期命令（deprecate / retire 等），遵守治理与人类边界 | 转换校验、审计记录、默认检索行为、CLI 测试 | 当前 `alaya knowledge` 只有 `search` |
| P8-T03 | Architecture | Knowledge | 为 Knowledge 引入 conflict / stale 表达与处理规则（不破坏现有状态机） | domain/迁移/检索/测试；设计说明 | README 已知限制：无独立 conflict/stale 状态 |
| P8-T04 | Architecture | Memory | Memory 内容级去重/合并策略与 CLI | 规范化、合并/保留 provenance、冲突处理、迁移/测试 | README 已知限制：无内容级 dedup/merge |
| P8-T05 | Implementation | Proposal / CLI | 增加 CLI 创建 proposal（至少覆盖 Experience；可扩展到 Memory/Knowledge/Seed/Evaluation） | 严格 payload、隐私检查、治理级别、来源校验、CLI 测试 | README 已知限制：无 CLI create command |
| P8-T06 | Implementation | Proposal / CLI | 增加 `proposal inspect <id>` 或等价详情输出（含 payload、决策、transition、audit） | JSON/文本输出、缺失 ID、历史完整 | 当前只有 `proposal list/approve/reject` |
| P8-T07 | Implementation | MCP / Reliability | 为 proposal-creating MCP 工具增加幂等键支持（`alaya_submit_experience` / `alaya_propose_learning`） | 重试去重、并发、审计/索引、MCP 测试 | README 已知限制：无 idempotency key |
| P8-T08 | Implementation | Event / CLI | 增加 CLI 事件提交命令（stdin 或 JSON payload），复用 ingestion 服务 | 校验、幂等、隐私/redaction、CLI 测试 | README 已知限制：无 CLI ingestion |
| P8-T09 | Implementation | MCP / Context | `alaya_get_context` 支持 per-section limits（memory / knowledge / seed 分开）并保持向后兼容 | schema、默认值、上限、MCP/CLI 测试 | 当前 MCP 只有一个 `limit` |
| P8-T10 | Debugging | Hooks / Task | 建立 hook 推断 task 与 manifest/MCP `task_id` 的明确关联（或元数据映射），并覆盖测试 | hook 输入/适配器/任务关联/端到端测试 | P8.1 探针发现两个 task row 不一致 |
| P8-T11 | Implementation | Backup | 备份保留/轮转策略（数量/时间/空间），不破坏现有 restore 语义 | 配置校验、清理边界、失败保护、测试 | README 已知限制：无 rotation/retention |
| P8-T12 | Implementation | Backup | no-replace restore 在无 hard-link 文件系统上的可移植回退或明确诊断 | 失败语义、原子性、跨平台测试/说明 | README 已知限制 |
| P8-T13 | Implementation | CLI / Ops | 扩展 `alaya doctor`：检查备份目录、hard-link 支持、schema/checksum 等运行就绪项 | 检查项、退出码、测试、文档 | 当前 doctor 检查 config/data/DB/pragmas/integrity/migrations |
| P8-T14 | Implementation | Context | 在 Context projection/uncertainties 中暴露被省略/截断条目的更多信息（ID、类型、原因），而非仅计数 | 输出结构、预算边界、向后兼容、测试 | 当前 `omitted` 只有计数 + 一条 uncertainty |
| P8-T15 | Implementation | Capture | 为 `capture.retention_days` 清理行为增加审计/可观察性（清理数量、时间、失败） | 清理事务、审计记录、测试 | 当前仅描述清理行为 |
| P8-T16 | Architecture | Evaluation | 为 Evaluation 增加后继/替代记录（append-only successor），保持不可变历史 | 迁移/状态/引用/查询/测试 | README 已知限制：append-only 无 update/supersede |
| P8-T17 | Implementation | Runtime / Governance | 增加显式的 Seed 投影/工具开关或等价隔离配置，供实验臂使用 | 配置校验、默认行为不变、上下文/MCP 测试 | P8.2 前置；若采用工具权限方案则可不做 |
| P8-T18 | Refactoring | MCP / Skill | 统一 MCP 工具描述、错误信息与 Skill 文档中关于 `evidence_refs`/事件 ID 的指引 | 文档一致性、错误信息可操作、相关测试更新 | P8.1 探针发现并已在 Skill 修复；可补 tool 描述/错误提示 |
| P8-T19 | Implementation | CLI / Ops | 为 `alaya status` / `alaya doctor` 增加结构化 JSON 输出 | JSON schema、稳定字段、测试、文档 | 便于实验记录与自动化核验 |
| P8-T20 | Architecture | Seed | Seed 后继记录/lineage 修订机制（内容、Scope、预期影响的实质修订） | 设计说明、lineage 校验、身份/预测义务、迁移/测试 | 较大；改变当前“无原地修订”边界，建议 P8.4 后评审 |

## 3. 待维护者确认

1. 从候选池选择/替换出首批 20–30 个真实任务；
2. 确定每个任务的 `base_commit`、依赖和验收标准；
3. 确定 accumulation / evaluation 切分与 canonical-base replay 模式；
4. 确认 `P8-T17` 是否作为 P8.2 前置实现，以及是否排除 `P8-T20` 到 P8.4 之后；
5. 将确认后的目录冻结为正式 Task Catalog（替代本 draft）。
