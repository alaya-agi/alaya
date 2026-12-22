# Phase 8 — Real-world Cognitive Validation：重新规划（v2）

**Version:** 2.0
**Status:** P8.1–P8.4 已完成（P8.3/P8.4 结果与阻塞项见 [`PHASE8_PILOT_REPORT.md`](PHASE8_PILOT_REPORT.md)，2026-12-22）；P8.5 开放
**理论依据:** [`design/seed_dynamics.md`](design/seed_dynamics.md)
**参考来源:** 用户提供的 Harness² 参考分析、Proposed consolidated plan（2026-12-21），以及既有 Phase 8 计划
**定位:** Phase 8 不是继续开发 ALAYA 功能，也不是把 ALAYA 改造成 Harness Optimizer；它是以真实 Code Agent 工作为基础的**认知价值验证阶段**。

> 核心问题：ALAYA 能否从历史任务中积累有价值的认知信息，并让它们在未来的真实任务中产生持续、可观察、可修正的价值？Seed 是否比普通 Memory、Knowledge 或静态指导原则具有额外价值？

## 0. 目标与边界

### 0.1 核心目标

1. 验证 ALAYA 能否在连续任务中形成可持续利用、可修正的外部认知积累；
2. 分别验证 Memory、Knowledge、Seed Context 与持续 Seed 演化的增量价值；
3. 在真实开发任务中识别 False Memory、Premature Seed、Negative Transfer 与 Cognitive Rigidity；
4. 用可复现的记录和对比，决定 ALAYA 的下一步方向，而不是强行证明理论正确。

### 0.2 非目标

Phase 8 不负责：

- 继续扩展 Seed Dynamics 本体论；
- 实现自动 Seed 优化引擎、Seed 评分算法或 Seed 内容自动修订系统；
- 引入新的 Agent Runtime、图数据库或新存储系统；
- 开发独立的大型 Evaluation Framework；
- 实现 Harness 自动优化、Prompt/Skill 自动优化或并行 Harness 搜索；
- 证明 LLM 内部形成了对应的认知结构；
- 把 Seed 激活、行为相关或任务成功宣称为因果贡献。

### 0.3 与 Harness² 的关系

Harness² 的参考价值主要不在其 Harness 优化技术，而在于它如何把 Agent 的跨任务改进组织成持续反馈、积累证据、更新系统的闭环。

| 维度 | Harness² | ALAYA |
| --- | --- | --- |
| 主要优化对象 | Harness（Prompt、Tools、Skills 等） | 认知表征及其使用 |
| 主要目标 | 提高任务执行表现 | 认知历史的积累与迁移 |
| 变化内容 | Prompt、Tools、Skills、Memory 等 | Memory、Knowledge、Seed Representation |
| 主要反馈 | 执行行为差异 | 历史证据及后续表现 |
| 跨任务积累 | 改进 Harness 和经验教训 | 维护认知连续性 |
| 治理重点 | Harness 采用与实验控制 | 认知变更权限与审计 |
| 是否直接研究 Seed | 否 | 是 |

**吸收的三个设计思想：**

1. **双层反馈：** 区分当前任务内的改进与跨任务认知积累，避免把 Task Reflection 直接当作长期认知学习。
2. **对比性验证：** Seed Hypothesis 应尽可能通过后续任务中的行为对比、反例和替代解释接受检验，而不是只依赖 LLM 自我总结。
3. **可复现实验：** 固定并记录模型、Agent、工具、Context、任务快照、评价过程与预算，确保价值可比较、可追溯。

**借鉴时的重要修正：**

- Harness² 的 Propose–Probe–Compose 主要在任务内进行；ALAYA 将其调整为 **Propose–Probe–Evaluate–Revise**，Probe 与 Evaluate 发生在**后续真实任务**中，避免只优化当前任务的 Prompt；
- 同一任务上的多次执行受采样、上下文和顺序影响；“没有 Ground-truth Verifier”不等于没有验证标准，更不等于获得因果证据；
- ALAYA 的跨任务积累借鉴 Harness² 的隔离 Library 实践，但不建立静态领域分类树，Scope 仍然是条件结构（见 Seed Dynamics §4.2）。

**暂时不吸收：**

- Harness 自动编辑引擎；
- 并行候选 Harness 搜索；
- Prompt/Skill 自动优化流水线；
- 独立的 Harness Improvement Runtime；
- 新的 Seed 评分算法。

## 1. 假设与比较设计

### 1.1 四个假设与最小比较

| 编号 | 假设 | 要回答的问题 | 最小比较 |
| --- | --- | --- | --- |
| H1 | Memory Value | 历史 Memory 是否能改善后续任务？ | B0 − A |
| H2 | Knowledge Value | 结构化 Knowledge 是否比普通历史记录更有价值？ | B − B0 |
| H3 | Seed Value | Seed 是否能提供 Memory/Knowledge 之外的增量价值？ | C2 − B |
| H4 | Evolution Value | 持续更新 Seed 是否比使用静态 Seed 更有价值？ | C1 − C2 |

补充说明：

- `B − A` 仍然是“普通历史认知积累”的总效果，但它等于 H1 + H2；如果不拆出 B0，H2 无法单独回答。
- `C1 − B` 是 bundle 增量（Seed Context + Seed 持续演化），不能单独作为 H3 或 H4 的证据。
- H3 与 H4 必须分开：Seed Context 有效，不代表持续演化有效；持续演化有效，也不代表 Seed 本体论假设已经成立。
- **H4 的当前实现边界：** 现有 ALAYA 支持新 Seed 提案、lineage 引用和 `adopt/reject/retire` 状态转换，但**不支持对既有 Seed 文本/Scope 的原地修订**。因此 Phase 8 中 H4 主要验证“持续新增/采纳/淘汰 Seed（含后继 lineage 提案）相对冻结快照的增量”；文本/Scope 的实质修订需要后续机制，不能在本轮冒充已验证。

### 1.2 实验臂

三组主实验 + 诊断子实验：

| 组 | Memory / Knowledge | Seed Context | Seed 更新 | 目的 |
| --- | --- | --- | --- | --- |
| A — Baseline | 无 | 无 | 无 | 基线 |
| B0 — Memory only（诊断） | Memory；无 Knowledge | 无 | 无 | H1；让 H2 可分离 |
| B — Memory & Knowledge | 有 | 无 | 无 | H1/H2 的主对照 |
| C1 — Full ALAYA（即 C） | 有 | 有 | 允许 | H4；整体价值 |
| C2 — Frozen Seed（诊断） | 有 | 有；冻结快照 | 冻结 | H3、H4 |
| D — Static Principle（诊断） | 有 | 人工静态原则（无语义历史来源） | 无 | 排除“好提示词/原则文本”解释 |

诊断子实验只在少量代表性任务或 held-out 子集上运行，避免成本膨胀：

- **B0** 用于回答 H2；建议至少在 held-out 代表任务上运行，若成本允许则覆盖全部 held-out；
- **C2** 在积累期结束的冻结时点从 C1 分叉，后续只冻结 Seed，不冻结 Memory/Knowledge；
- **D** 在代表任务上提供与 C2 的 Seed Context 尽量同内容、同长度、同位置的人工通用原则，但不提供历史来源、历史证据或持续修订；用于比较 `D − B`、`C2 − D`、`C1 − C2`。

两个需要如实标注的局限：

- C2 从 C1 分叉时，其 Memory/Knowledge 会继承 C1 早期 Seed 的影响，因此 `C2 − B` 不是完全无混淆的 H3 估计；它回答的是“在已有演化历史的状态上，冻结 Seed 是否优于不用 Seed”，需要通过匹配任务与报告中的局限性说明来控制。若资源允许，可另做“从 B 状态注入冻结 Seed 快照”的严格 H3 诊断。
- D 组的静态原则必须通过受控的 Context 注入实现；若无法做到与 Seed Context 同呈现格式/位置，D 只能作为诊断参考，不能作为严格的等条件对照。

### 1.3 各臂配置与隔离要点

当前实现中，`alaya_get_context` 总会投影 active Seeds，`alaya_list_seeds` 会返回 candidate/pending Seeds；默认配置下低风险 Seed 还会 L2 自动采纳。P8.2 必须固定如下隔离方式（或经批准增加一个最小显式开关）：

| 组 | `governance.require_seed_approval` | Knowledge 控制 | 工具/上下文控制 |
| --- | --- | --- | --- |
| A | 无 ALAYA | 无 ALAYA | 无 ALAYA MCP/Hooks |
| B0 | `true` | `governance.require_knowledge_review: true`（无 validated Knowledge 可投影）或等价隔离 | 不人工 adopt；限制 `alaya_list_seeds`；确认无 Knowledge 检索/投影 |
| B | `true` | 默认 `false` | 不人工 adopt；限制 `alaya_list_seeds` |
| C1 | `false`（默认 L0–L3 策略） | 默认 `false` | 完整 ALAYA 工具 |
| C2 | `true`（冻结时点后，阻止新 Seed 变为 active） | 默认 `false` | 已有 active Seed 保留；不人工 adopt；限制 `alaya_list_seeds` |
| D | `true`（同 B） | 默认 `false` | 同 B，外加受控的静态原则块 |

> 如果要求所有组工具集完全一致、不允许工具权限差异，或者 `require_seed_approval: true` 仍无法阻止 Agent 读取 pending Seed，则需要在 P8.2 前决定是否加一个最小的 Seed 投影/读取开关。该决定是 P8.2 的硬前置项，不应在实验中途改变。

工具级隔离（P8.2 必须实际验证）：Claude Code 使用 `--allowedTools` / `--disallowedTools`；建议 B/B0/C2 禁用 `mcp__alaya__alaya_list_seeds`，B0 同时禁用 `mcp__alaya__alaya_search_knowledge`，A 不注册 ALAYA，C1 使用完整七个工具。若这种权限差异不可接受，则选择显式开关方案。

## 2. 试验对象与任务

### 2.1 首个试验仓库：ALAYA 自身

理由：已有较长的设计和实现历史；存在连续的架构、代码和测试任务；有明确的历史决策、设计约束和实现边界；可以观察 Agent 是否重复过去的错误，以及是否真正理解并利用 ALAYA 的历史。

循环论证控制：

- ALAYA 自身生成的 Seed 不能因为符合设计理论就被认定有效，必须经过后续任务验证；
- repo 文档可能已经包含 Seed 的同等信息，因此用 held-out、D 组与 C2 组检查“Seed 是否只是复述 README”；
- ALAYA-on-ALAYA 作为首个案例研究是合理的；强 P8.4 结论仍建议在第二个仓库复核，或明确标注为 single-repo case study。

### 2.2 任务类型与选择原则

首轮选择四类真实开发任务：

| 类型 | 示例 | 主要观察目标 |
| --- | --- | --- |
| Architecture | 设计和修改模块边界 | 历史架构知识复用 |
| Implementation | 实现新功能 | 历史实现经验复用 |
| Debugging | 排查并修复问题 | 重复错误率 |
| Refactoring | 修改既有结构 | 历史约束与负迁移 |

任务选择原则：

- 有真实交付目标与明确完成标准；
- 能在代码、测试或审查中验证结果；
- 与历史任务存在结构或决策上的联系；
- 不依赖“单次回答是否令人满意”的主观判断；
- 不为了实验制造大量没有实际价值的任务。

规模：20–30 个连续任务，不要求四类平均分配，但要有足够的历史依赖。具体分为：

- **积累期（任务 1..M）：** 主要观察认知积累、Seed 提出/采纳与早期质量；
- **评估期（任务 M+1..N）：** 用于 H1–H4 的 held-out 对比；C2 在 M 时点从 C1 分叉冻结，B0/D 在此阶段按计划运行。

任务目录在 P8.2 冻结；任何任务在运行前失效（repo 变化、base 编译失败）必须标记 invalid，不得在看到结果后替换。

关于 20–30 个任务与 P8.3 验收“至少 20 个连续任务”的关系：建议总目录为 25–30 个，其中至少 15–20 个作为积累主体、至少 5–10 个作为评估期；若总任务只有 20 个，则不存在独立的 held-out 期，只能用 rolling-origin 做跨期证据，P8.4 必须标注“无独立 held-out”。

基准快照策略（P8.2 冻结）：默认建议 **canonical-base replay** — 每个任务从 manifest 指定的 base commit 启动，所有实验臂使用同一 base；ALAYA 状态跨任务连续，代码不依赖该臂上一任务的输出（需要维护者提供 canonical 任务序列/参考提交）。若选择 per-arm sequential evolution（代码随该臂上一任务演化），必须记录 base commit 分歧并调整比较口径；两种模式不得混用而不声明。

## 3. 执行协议

### 3.1 固定实验条件

| 条件 | 要求 |
| --- | --- |
| Model | 固定模型及版本，整个实验期间不升级 |
| Agent | 固定 Claude Code 版本 |
| System Prompt | 各组一致 |
| Tools / Permissions | 工具集合与权限一致（除实验臂定义所需的 Seed/Knowledge 隔离） |
| Skills | 除实验变量外保持一致 |
| Task | 使用匹配任务与相同验收标准 |
| Repository | 使用相同初始代码快照（base commit） |
| Evaluation | 同一 rubric 与评审流程 |
| Budget | 固定时间、轮次/token 上限；记录实际用量 |
| Network | 默认限制；不得访问评分标准、答案或 held-out 测试 |

成本采集（P8.1 已验证）：`claude -p --output-format json` 的 `result` 包含 `usage`（input/output/cache tokens）与 `total_cost_usd`。自动化任务优先使用该模式；交互式任务需解析 transcript，或明确改用 wall-clock / 轮次 / 工具调用作为替代口径，并在报告中注明。

### 3.2 隔离

- 每组每任务使用独立的 ALAYA `--home`/数据库，不共享 Memory、Knowledge、Seed、config 或 hook 缓存；
- 使用独立 Git clone 或独立 worktree；若使用 worktree，必须限制跨 worktree 读取其他分支/工作区，避免结果泄漏；更严格的做法是独立 clone；
- 任务开始前校验：`HEAD` 等于 manifest base commit、工作区干净、schema 版本与预期一致；
- 任务结束后记录结果 commit、diff、测试输出、完整轨迹（脱敏）、Context 快照与 state snapshot hash；
- 任务期间不允许人工修改代码；超时/阻塞按同一规则记为失败。

### 3.3 任务级验证循环（借鉴 Harness²）

这是实验协议，不是新模块：

| 步骤 | ALAYA 中的含义 | 备注 |
| --- | --- | --- |
| Propose | 根据历史 Experience 提出候选 Memory、Knowledge 或 Seed Hypothesis | 可提出零个；不强制每个任务产生 Seed |
| Probe | 在后续真实任务中观察适用性、行为表现和反例 | 不在当前任务上反复调 Prompt 来“验证” |
| Evaluate | 比较任务结果、历史基线、替代解释与静态原则对照 | 区分激活、表现与结果 |
| Revise | 由治理策略处理保留、修订、降级、拒绝或退役 | 当前实现的“修订”主要是后继提案/lineage 与状态转换 |

不要求每个任务都进行多轮候选搜索；**没有新认知也是有效结果**。

### 3.4 任务内优化与跨任务学习的区分

| 类型 | 允许发生的事情 | 不能记作 |
| --- | --- | --- |
| Task-level Adaptation | Agent 在当前任务中调整计划、工具和执行方式 | Seed Evolution |
| Task-level Reflection | 当前任务结束后总结经验 | 已形成长期倾向 |
| Cross-task Learning | 历史经验改变后续任务可用的认知表征 | 单次成功 |
| Seed Evolution | 历史证据促使 Seed Representation 发生采纳、淘汰或后继修订 | 任务内 Prompt 调整 |

### 3.5 归因规则（rolling-origin）

- 任务 k 的结果只能归因于该组在任务 k 开始前已有的状态；
- 任务 k 中新建的 Memory/Knowledge/Seed 标记 `created_task = k`，最早计入 k+1；
- P8.4 的 H1–H4 判定以评估期（M+1..N）为主；
- 不允许后续经验泄漏到先前的任务或 Context；
- 采用预测账本：任务前记录对 Seed 的预期与反事实，任务后由不同上下文检查。

### 3.6 Context 记录：检索到 ≠ 实际提供

必须分别记录：

1. **Retrieved Cognition：** ALAYA 返回的 Memory、Knowledge、Seed 列表（含 provenance/uncertainties）；
2. **Actual Context：** 最终真正提供给 Agent 的任务说明、Skill、System Prompt 附加块和认知 Context；
3. **Omitted / Truncated：** 因预算被丢弃的条目；
4. **Source：** 每条实际 Context 来自 Memory、Knowledge、Seed、静态原则，还是任务本身。

不能只记录“检索到了什么”，因为检索结果不一定最终进入 Agent Context。

### 3.7 盲评与人工角色

- 评分者不参与 Seed 生成；尽可能不知道实验组别（去除 ALAYA 标识、统一 diff/轨迹格式）；
- rubric、错误分类和验收标准在 P8.2 冻结；
- 最好双评并记录分歧；争议项不纳入主结论；
- L3 人工审批使用固定操作脚本：明确判据、时限、记录格式与人工分钟数；C1 默认 L0–L3，B/B0/C2/D 不人工 adopt；人工判断不得成为 C 的隐性 treatment。

### 3.8 可复现性与安全

- 固定并记录：Model、Agent CLI 版本、Executor、Improver（如适用）、Judge/评分者、Task Selection、Recursion/Turn Budget、Experiment Mode、随机种子（如适用）；
- 保存每次任务的完整配置、实际操作、输出、验证、成本与认知变更；
- 防止 Agent 通过文件系统或网络获取评分标准、held-out 测试或答案；实验 rubric 与 held-out 验收材料不得放在 Agent 可读路径；
- 对 ALAYA-on-ALAYA 尤其要防止 repo 内已公开的设计文档/理论文档成为“答案提示”；通过 held-out 任务、D 组和盲评控制；
- 所有原始数据中的凭据/敏感内容脱敏后再进入报告。

## 4. 数据、指标与失败

### 4.1 每任务必须保留的记录

| 记录 | 内容 |
| --- | --- |
| Task ID | 任务标识 |
| IDs | `manifest_task_id`、`hook_task_id`、`mcp_task_id`、`session_id`（P8.1 已确认 hook 推断 task 与 MCP 显式 task 不是同一 row） |
| Experiment Group | A / B0 / B / C1 / C2 / D |
| Model & Agent Version | 模型、Claude Code 版本、Skill 版本 |
| Repository Snapshot | 初始 Git Commit 与结果 Commit |
| Context Snapshot | **实际提供给 Agent 的完整认知 Context** |
| Retrieved Cognition | 检索到的 Memory / Knowledge / Seed（含 provenance） |
| Agent Output | 最终结果及关键执行记录 |
| Verification | 测试、验收和审查结果 |
| Cost | Token、时间、轮次、工具调用与迭代成本（注明采集来源） |
| Learning Changes | 本次产生的认知变更（类型、来源、状态） |
| Evaluation | 成功、失败、错误分类和反例 |

### 4.2 六项指标

保留六项，不继续增加：

| 指标 | 定义 | 角色 |
| --- | --- | --- |
| Task Success Rate | 按验收标准通过的任务比例 | 辅助（整体效果） |
| Task Completion Cost | 时间、Token（含注入 Context）、轮次、工具调用、重试 | 辅助 |
| Repeated Error Rate | 历史错误类别在后续任务重复发生的比例 | H1/H2 主要指标之一 |
| Context Precision | 注入项中真实相关、真实被使用的比例 | 辅助 |
| Knowledge Reuse | 历史 Knowledge 被实质性复用的条目数 | 辅助 |
| Seed Utility | Seed 的逐案例功能价值（见 §4.3） | H3/H4 主要指标 |

- 主指标：H1/H2 看 `Repeated Error Rate`（辅以成功与成本）；H3/H4 看 `Seed Utility` 与 `Repeated Error Rate`；
- 所有比例报告分子/分母；20–30 个任务只做描述性比较与案例证据，不做显著性/因果强度声明；
- 成本口径在 P8.2 固定（是否含检索调用、注入 token、人工时间）；若 Claude Code 无法稳定导出 token，必须明确改用 transcript 解析或 wall-clock/轮次/工具调用口径。

### 4.3 Seed Utility：逐案例判断，不做总分

对每个 Seed–任务对记录：

1. 是否适用（语义评审，不是词面匹配）；
2. 是否被 Agent 实际使用（Recruitment，而非仅 Projection）；
3. 是否出现可观察的功能表现或行为签名；
4. 是否改善任务结果或执行过程；
5. 是否出现负迁移或反例；
6. 是否能被普通 Memory、Knowledge 或静态原则（B/B0/D）解释。

证据等级：`none` / `weak`（仅投影或提及）/ `functional`（满足适用性、行为签名与非 Memory 解释）/ `replicated-functional`（在至少 2 个独立后续任务复现）。只有 `functional` 及以上计入 Seed Utility；任何等级都不自动构成因果证明。

### 4.4 四类重点失败

| 失败 | 操作定义 | 检查问题 |
| --- | --- | --- |
| False Memory | 被检索/投影的 Memory 或 Knowledge 与当时 repo 事实矛盾，或把误解固化为事实 | 是否保存了错误或失效信息？ |
| Premature Seed | 在少于 2 个独立 episode/任务或尚无后续确认时被采纳并用于指导 | 是否过早形成长期认知假设？ |
| Negative Transfer | Seed 适用且被遵循，但动作在当前情境错误（测试失败、违背约束、需回滚） | 是否在不适用的任务中产生错误指导？ |
| Cognitive Rigidity | 上下文已有反证或信号变化，Agent 仍按旧 Seed 行动且不重新评估 | 是否过度依赖历史认知而拒绝新证据？ |

- 四类失败在**每轮任务后**检查，不得等到 30 个任务结束才集中审查；
- 每条记录：seed/memory/knowledge ID、任务、证据、严重度（观察级/导致错误/导致失败）、处置、处置后是否复现；
- Negative Transfer 是重点：发现并缩小适用边界，与发现一个新 Seed 同等重要；同一 Seed 在 2 个独立 held-out 任务造成负迁移 → 立即缩小 Scope 或 retire。

### 4.5 数据存放

- 原始轨迹、diff、Context 快照、ledger、评分记录：`build/phase8/`（`.gitignore` 已忽略 `/build/`），不得直接提交；
- 脱敏汇总与最终报告：`docs/` 下的 Phase 8 报告文件；
- 所有协议修订以带日期的 amendment 追加，不覆盖历史。

## 5. 阶段计划与交付物

### P8.1 — Operational Readiness（准备阶段）

目标：确保 ALAYA 可以稳定用于真实任务；不新增功能。

任务：

- 检查 README 中与 L0–L3 治理模型矛盾的旧说明；
- 核对默认配置、治理策略和实际实现（`governance-revision-v1`、L0–L3、`require_seed_approval`、`require_knowledge_review`）；
- 实际验证 backup / restore（隔离 `--home`，不触碰真实 profile）；
- 验证 Claude Code MCP、Hooks、Skills 基本工作流；
- 整理最小使用手册与当前已知限制。

交付物：

- Operational Readiness Report；
- 更新后的 README / 文档；
- Real-world Usage Guide（最小使用手册与已知限制）。

验收：

- 新环境可以按文档初始化；
- 备份恢复流程经过实际验证；
- 治理描述与实现一致；
- Claude Code 基本集成可以稳定使用（真实运行，而非仅 fixture/单元测试）；
- 无代码行为变更。

P8.1 完成状态（2026-12-21）：

- 文档：`README.md:5`、`:189`–`:190`、`:327`、`:367`/`:380` 已与 D29 对齐；`docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md` 已加 historical 横幅，`docs/mvp-design.md` 已加顶部 D29 说明与 §6.9 superseded 注记；`docs/TECHNICAL_DECISIONS.md` D28 已标 superseded。
- 配置/治理：`alaya config show` 默认值已核对；策略版本 `governance-revision-v1`、L0–L3 分类与 `require_seed_approval` / `require_knowledge_review` 实现一致；`go test ./... -count=1` 全部通过。
- 备份/恢复：隔离 `--home` 冒烟通过（`init`、`status`、`doctor` 9 ok / 0 failed、`config show`、`backup create`、`backup restore --replace`、`seed list`）；`memory search` 需要 query/id/tag；未触碰真实 profile。
- Claude Code 真实探针：Claude Code 2.1.353 连接 ALAYA MCP（7 个工具），加载 `alaya` Skill，捕获 14 条生命周期事件（session/prompt/tool/task/stop），并通过 `alaya_submit_event` + `alaya_submit_experience` 成功提交 accepted Experience。探针发现并修复了 Skill 中“事件 ID 不可见”的指引缺口（仅文档修改，无 Go 代码变更）。
- 探针发现：默认路由模型 `opencode-go/hy4` 被本地代理以 403 拒绝，验证改用 `zhipu/glm-5.4`；hook 推断 task 与 MCP 显式 `task_id` 不是同一个 task row，需要在 P8.2 定义映射。
- P8.1-05 已生成：[`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md) 与 [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md)。

### P8.2 — Pilot Setup & Baseline（实验准备）

目标：建立可复现、可追溯的实验环境。

任务：

- 选择 ALAYA 仓库作为试验项目（已完成）；
- 冻结 25 个真实任务目录（已完成，见 [`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md)）；
- 固定模型、Claude Code 版本、工具、权限与预算（模型已固定为 `opencode-go/deepseek-v4.1-flash`）；
- 建立 A/B/B0/C1/C2/D 的独立实验环境与 Git 隔离（clone/worktree）；
- 记录初始仓库快照与 ALAYA state snapshot 方式；
- 确认实验记录、Context 快照和成本采集方式；
- 冻结 Seed/Knowledge 隔离方案与禁止跨组泄漏规则；
- 冻结评分者、rubric、错误分类、Prediction Ledger 与 L3 人工脚本。

交付物：

- Experiment Protocol（本文件冻结版 + 实验臂配置）；
- Task Catalog（[`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md)）；
- Baseline Configuration（模型/Agent/工具/权限/预算）；
- Experiment Environment（可运行、可复原）。

验收：

- 可以在相同初始状态下运行匹配任务；
- 能完整还原每个任务实际使用的 Context；
- 实验结果可以追溯到具体模型、代码、配置与 ALAYA 状态版本；
- P8.2 前待决策项（§8）已关闭。

正式任务目录见 [`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md)（已冻结：25 个 active 任务 = 20 accumulation + 5 evaluation；baseline `d866222`；model `opencode-go/deepseek-v4.1-flash`）。

### P8.3 — Real-world Cognitive Accumulation（核心阶段）

目标：观察 ALAYA 在真实开发中的认知积累与质量。

任务：

- 使用 Claude Code 执行连续开发任务（按任务目录与匹配协议）；
- 自动收集 Event 与 Experience；
- 观察 Memory / Knowledge 的形成与复用；
- 观察 Seed Hypothesis 的提出、来源、条件范围、支持/反对证据与替代解释；
- 观察 Seed Context 的实际使用（Recruitment/Manifestation）；
- 记录每次任务后的认知变更；
- 每轮检查 False Memory、Premature Seed、Negative Transfer、Cognitive Rigidity。

交付物：

- Real-world Experience Dataset；
- Cognitive Evolution Log；
- Seed Case Studies；
- Failure Case Report。

验收：

- 至少积累 20 个具有连续性的真实任务；
- 每个认知变更有来源依据；
- 可以追溯 Seed 的提出、采纳/拒绝、状态变化与使用历史（内容/Scope 修订受当前实现限制，需明确标注）；
- 不要求产生任何特定数量的 Seed；零 Seed 也是有效结果。

### P8.4 — Comparative Cognitive Evaluation（核心阶段）

目标：验证 Seed 是否具有独立增量价值，并分别回答 H1–H4。

任务：

- 运行 A/B/C 主实验（B 覆盖 Memory+Knowledge；必要时运行 B0 回答 H2）；
- 对比 Task Success Rate、Task Completion Cost、Repeated Error Rate、Context Precision、Knowledge Reuse；
- 在代表性任务上运行 D（静态原则对照）；
- 在冻结时点后以 C2 对照 C1，评估持续 Seed 更新是否优于静态 Seed；
- 逐案例评估 Seed Utility（§4.3），检查负迁移与认知僵化；
- 形成明确的支持、反对和不确定结论。

交付物：

- Comparative Evaluation Report；
- Seed Utility Case Studies；
- Negative Transfer Report；
- Phase 8 Evaluation Conclusion。

验收：

- 能分别回答 H1–H4；
- 不能回答的问题明确标记为未验证；
- 不把 Context Activation 当成认知效果；
- 不把行为相关性当成因果证明；
- 未运行 B0/D/C2 时，不得声称对应假设已被验证。

### P8.5 — Integration & Portability Validation（可选，后续）

目标：检查 ALAYA 是否能脱离首个试验环境稳定运行；**不阻塞 P8.3 与 P8.4**。

任务：

- 在隔离认证方式下完成真实 Codex 验证；
- 验证 Linux Runtime 与 macOS Runtime（真实运行，而非仅交叉编译）；
- 检查跨 Agent 的认知表征迁移边界；
- 检查不同 Harness 下 Context 与 Seed 表现差异。

交付物：

- Integration Validation Report；
- Platform Compatibility Report。

验收：

- 明确标记真实验证与仅构建验证；
- 不宣称 Seed Representation 迁移等于 Seed 继承；
- Codex/Linux/macOS 未完成时在总报告中明确列为限制。

## 6. 结果判定与下一步方向

Phase 8 不以“所有指标都提升”为成功条件；根据结果决定下一步：

| 结果 | 结论 | 后续行动 |
| --- | --- | --- |
| H1 不成立 | 普通 Memory 价值不明显 | 检查采集与检索质量 |
| H1 成立，H2 不成立 | 原始经验比结构化知识更有价值 | 优化 Knowledge 质量 |
| H2 成立，H3 不成立 | Memory / Knowledge 已足够 | 暂缓 Seed 扩展 |
| H3 成立，H4 不成立 | Seed Context 有价值，但持续演化未显示增量 | 保留静态 Seed，重新审视演化机制 |
| H3、H4 均成立 | Seed 及持续演化有增量价值 | 继续验证适用边界 |
| 出现明显负迁移 | 当前认知演化机制存在风险 | 优先修订 Scope 和治理策略 |
| 所有实验均未发现 Seed 独立价值 | Seed 的产品必要性需要重新评估 | ALAYA 仍可作为 Memory/Knowledge Cognitive Layer |

## 7. 优先级与分工

| 工作 | 执行方式 | 优先级 |
| --- | --- | --- |
| P8.1 文档、配置、备份核查 | Code Agent | P0 |
| P8.1 Claude Code 工作流验证 | Code Agent + 人工 | P0 |
| P8.2 实验环境隔离 | Code Agent | P0 |
| P8.2 任务目录和协议 | 我们共同确定 | P0 |
| P8.3 真实任务执行 | Claude Code | P0 |
| P8.3 认知质量审查 | 我们共同进行 | P0 |
| P8.4 对照实验 | Claude Code + 独立评估 | P1 |
| P8.4 结果分析 | 我们共同进行 | P1 |
| P8.5 Codex 验证 | Code Agent | P2 |
| P8.5 跨平台验证 | Code Agent | P2 |

当前不建议让 Code Agent 直接开发新的实验平台；先用独立配置、Git 隔离、已有 ALAYA 功能和简单实验记录完成第一轮验证。只有真实使用暴露出重复操作问题时，才考虑补充自动化。

## 8. P8.2/P8.4 决策与待办

### 8.1 已冻结（2026-12-21）

- 保留 B0（Memory-only）诊断；保留 C2（Frozen Seed）与 D（Static Principle）诊断；
- Seed/Knowledge 隔离采用**配置 + 工具权限限制**，不新增显式代码开关；T17 暂缓；
- B0 使用 `governance.require_knowledge_review: true` 并禁用 `alaya_search_knowledge`，Seed 使用 `require_seed_approval: true` 并禁用 `alaya_list_seeds`；
- C2 在 accumulation 结束（M=20）时从 C1 分叉，冻结 Seed；B0 与 D 在同一时点从 B 分叉（B0 隐藏 Knowledge；D 继承 B 状态并注入静态原则）；T20（Seed 后继修订）暂缓至 P8.4 之后；
- 任务目录：25 个 active 任务 = 20 accumulation（T01–T16、T18、T19、T26、T27）+ 5 evaluation（T21–T25）；T17/T20 deferred；
- 基准快照：canonical-base replay，baseline `d866222`；
- 模型：`opencode-go/deepseek-v4.1-flash`；Agent：Claude Code 2.1.353；实验期间不更换；
- 成本采集：`Run-PilotTask.ps1` 使用 `stream-json --verbose` 捕获完整轨迹，并从最终 `result` 消息的 `usage` / `total_cost_usd` 取成本（与 `--output-format json` 同源字段）；
- 任务 ID：每个运行记录保存 `manifest_task_id` / `hook_task_id` / `mcp_task_id` / `session_id` 并在分析时 join；
- 预算：单次 `max_budget_usd=5.00`、`30` 分钟；首轮总上限 `$250`（见 Evaluation Protocol Amendment 1）；
- 执行矩阵与评分协议：P8.3 运行 B/C1（40 次），P8.4 运行 A/B0/B/C1/C2/D（30 次），详见 [`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md)。

### 8.2 P8.3/P8.4 前置项（已完成，2026-12-21）

- [x] 评分者、rubric、错误分类、Seed Utility 与 Prediction Ledger 已冻结：[`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md) + `scripts/phase8/templates/`；
- [x] 网络/答案/held-out 隔离已冻结；WebFetch/WebSearch 禁用，clone 无后续 refs；shell 无 OS 网络沙箱的限制已记录；
- [x] 第二仓库决策：首轮不引入；P8.4 结论标注 single-repo case study；
- [x] L3 人工操作脚本与人工时间记账模板已冻结（仅 C1）；
- [x] D 组静态原则注入已实现：`scripts/phase8/static-principles.md` 由 `Run-PilotTask.ps1` 追加到 D 的任务 prompt，格式差异已声明；
- [x] B/B0/C1/C2/D 的工具 allowlist/denylist、`require_seed_approval`、`require_knowledge_review` 与 C2 分叉已真实验证；
- [x] P8.2 环境搭建与跨组泄漏检查通过：[`PHASE8_PILOT_SETUP_VALIDATION.md`](PHASE8_PILOT_SETUP_VALIDATION.md)；
- [x] MCP proposal/entity ID 断链已修复（`d866222`），真实 MCP 链路 Event → Experience → Memory → Knowledge → Seed 已回归测试；
- [x] 任务 prompt 在未显式提供时从冻结任务目录生成，避免手工 prompt 漂移。

## 9. 初始任务清单（当前状态）

| 任务 | 内容 | 当前状态（2026-12-22） |
| --- | --- | --- |
| P8.1-01 | 检查 README 中与 L0–L3 治理模型矛盾的旧说明 | 完成（README 已对齐；两处历史文档已标注） |
| P8.1-02 | 核对默认配置、治理策略和实际实现 | 完成（config show、`governance-revision-v1`、L0–L3 代码、全量测试通过） |
| P8.1-03 | 实际验证 backup / restore | 完成（隔离 `--home` 冒烟通过） |
| P8.1-04 | 验证 Claude Code MCP、Hooks、Skills 基本工作流 | 完成（2.1.353 真实探针通过；含 Skill 指引修正；发现 task ID/模型路由限制） |
| P8.1-05 | 整理 Operational Readiness Report | 完成（[`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md) + [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md)） |
| P8.2-01 | 设计 A/B/C 独立实验环境和 Git 隔离方案 | 完成（`Setup-PilotRun.ps1`、`Run-PilotTask.ps1`；持久 arm home + clean clone + C2/B0/D 分叉） |
| P8.2-02 | 定义统一任务记录和 Context Snapshot 格式 | 完成（Appendix B；`result.json` 记录 IDs、成本、pre/post state 与 context snapshots） |
| P8.2-03 | 建立首批真实任务目录 | 完成（[`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md)，25 active + 2 deferred） |
| P8.2-04 | 固定模型、Agent、工具和评估条件 | 完成（模型/Agent、工具权限、rubric、预算与 run matrix 已冻结） |
| P8.2-05 | 完成 Experiment Protocol | 完成（§8.2 全部关闭；[`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md)） |
| P8.3-01 | 运行 20 个 accumulation 任务（B/C1，40 次） | 完成（26/40 PASS；14 次均为 `error_max_budget_usd`；见 [`PHASE8_PILOT_REPORT.md`](PHASE8_PILOT_REPORT.md)） |
| P8.4-01 | M=20 分叉并运行 A/B0/B/C1/C2/D 评估（30 次） | 完成（30/30 PASS；但 0 Memory、0 Knowledge、0 Seed、Context 全空，H1–H4 均为不确定/未验证） |
| P8.4-02 | 生成 Comparative Evaluation Report | 完成（[`PHASE8_PILOT_REPORT.md`](PHASE8_PILOT_REPORT.md)） |
| P8.5-01 | Codex 真实认证工作流与 Linux/macOS 运行验证 | 未运行（不阻塞 P8.3/P8.4） |

## 10. 立即下一步

P8.3/P8.4 已按冻结矩阵完成。当前立即下一步是修复认知归纳链路，而不是继续扩展 Seed Dynamics：

1. 在新的冻结 baseline 中纳入 P8-T18 的 provenance/task-ID 约定及相关 hook/MCP 修正；
2. 强化 Skill 与任务 prompt 的 `get_context` / `propose_learning` 触发和证据示例，确保至少形成并采纳 Memory 与 Knowledge，并逐运行检查工具调用 adherence；
3. 通过新的预算 amendment 或拆分 migration-heavy 任务，避免预算上限主导失败信号；
4. 用更有区分力的评估任务替代/补充 T21–T25，并执行匿名盲评；
5. P8.5 的 Codex 真实认证与 Linux/macOS 验证继续作为非阻塞后续项保留。

## Appendix A — Task manifest 模板

| 字段 | 说明 |
| --- | --- |
| `task_id` | `P8-T01` … |
| `title` | 任务标题 |
| `type` | Architecture / Implementation / Debugging / Refactoring |
| `base_commit` | 任务起点的完整 SHA |
| `dependencies` | 前置 `task_id` 列表 |
| `requirement` | 冻结的原始任务说明 |
| `acceptance` | 客观验收标准（测试、审查要点） |
| `allowed_tests` | 允许运行的测试命令 |
| `expected_area` | 预期涉及的模块/文件 |
| `difficulty` | 低/中/高 |
| `phase` | `accumulation` / `evaluation` |
| `notes` | 其他约束 |

## Appendix B — 单次运行记录与 Context Snapshot 模板

- `run_id`、`arm`、`manifest_task_id`、`hook_task_id`、`mcp_task_id`、`session_id`
- `model`、`agent_cli_version`、`skill_version`、`prompt_version`
- `started_at`、`ended_at`、`base_commit`、`result_commit`
- `home_path`、`db_snapshot_hash`、`schema_version`
- `retrieved_cognition`（Memory / Knowledge / Seed 的 ID、类型、摘录、provenance）
- `actual_context`（真正提供给 Agent 的完整 Context；标注来源与 token 数）
- `omitted_or_truncated`（被丢弃的检索项及原因）
- `tool_calls`、`turns`、`tokens_in/out`、`total_cost_usd`、`wall_clock`、`retries`
- `exit_status`、`tests`、`verification`、`diff_summary`
- `learning_changes`（本次产生的认知变更：类型、ID、状态、来源）
- `evaluation`（成功/失败/错误类别/反例）
- `reviewer`、`notes`

## Appendix C — Seed Prediction Ledger 模板

| 字段 | 说明 |
| --- | --- |
| `seed_id` | Seed 标识 |
| `created_task` | 创建该 Seed 的任务 |
| `origin` | 来源 Experience/Knowledge ID |
| `snapshot_version` | 所在状态快照版本/hash |
| `applicability_snapshot` | 当时的适用范围/条件结构文本 |
| `expected_signature` | 预期可观察行为签名 |
| `expected_effect` | `improve` / `avoid` / `no-effect` |
| `evaluation_task` | 被验证的任务 |
| `observed` | `confirmed` / `refuted` / `not_observed` / `contaminated` |
| `evidence` | 轨迹、diff、测试、评审引用 |
| `utility_level` | `none` / `weak` / `functional` / `replicated-functional` |
| `alternative_explanation` | Memory / Knowledge / 静态原则 / 模型先验等 |
| `negative_transfer` | `none` / `observed`（附严重度） |
| `human_decision` | `keep` / `narrow scope` / `strengthen` / `retire` |
| `notes` | 备注 |

## Appendix D — 参考资料

- [`design/seed_dynamics.md`](design/seed_dynamics.md) — Seed Dynamics 统一理论（冻结版）；
- [`PHASE8_OPERATIONAL_READINESS.md`](PHASE8_OPERATIONAL_READINESS.md) — P8.1 独立核查报告与已知限制；
- [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md) — 隔离环境、Claude Code 接入与最小认知工作流手册；
- [`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md) — P8.2 冻结的 run matrix、预算、rubric、错误分类、评分者、Prediction Ledger、L3 人工脚本与隔离规则；
- [`PHASE8_PILOT_REPORT.md`](PHASE8_PILOT_REPORT.md) — P8.3/P8.4 真实运行结果、指标、H1–H4 判定与阻塞项；
- [`PHASE8_PILOT_SETUP_VALIDATION.md`](PHASE8_PILOT_SETUP_VALIDATION.md) — 六臂环境、工具隔离与真实 Claude Code 探针验证结果；
- [`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md) — P8.2 已冻结任务目录（25 active + 2 deferred）；
- [`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md) 与 [`TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) D29 — L0–L3 治理模型；
- [`FINAL_ACCEPTANCE_REPORT.md`](FINAL_ACCEPTANCE_REPORT.md) — Phase 7 验收与集成验证现状；
- Harness²（Google Research）— 参考项目：<https://github.com/google-research/harness2>；论文：<https://arxiv.org/abs/2610.14224>（本项目仅作为实验方法参考，不集成）。
