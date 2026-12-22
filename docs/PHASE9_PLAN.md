# ALAYA Phase 9 — Longitudinal Cognitive Validation

- **阶段名称：** Phase 9 — Longitudinal Cognitive Validation
- **核心原则：** Real Usage First, Evidence Before Expansion
- **计划周期：** 6 周（允许根据真实使用情况延长）
- **前置阶段：** Phase 8 / P8-R
- **当前基线：** P8-R 已完成、验收、提交并推送，HEAD = `550e396`

## 1. 阶段背景

Phase 8 验证了 ALAYA 的认知数据链路，但首轮实验未能充分验证长期认知价值。

P8-R 随后完成了认知链路恢复，并通过真实 Claude Code Host + DeepSeek 模型驱动的
工作流验证：

`Event → Experience → Memory → Knowledge → Context`

后续独立任务可以检索到之前形成的 Memory 和 Knowledge。

这证明了认知闭环在工程层面可以运行，但尚不能证明：

- Memory 能够长期、正确地复用。
- Knowledge 能够迁移到不同任务。
- 错误认知能够被发现和修正。
- Seed 能够自然形成稳定的行为倾向。
- ALAYA 能够改善 Agent 的实际工作表现。

因此，Phase 9 不再以工程功能验证为中心，而是进入真实使用环境，观察 ALAYA 随时间
积累认知后产生的实际效果。

## 2. 阶段目标

核心问题：

> 随着 ALAYA 持续参与真实开发工作，Agent 是否能够利用历史认知，在后续任务中表现
> 得更好？

本阶段需要回答五个问题：

1. 历史 Memory 是否被正确复用？
2. Knowledge 是否能够跨任务迁移？
3. 错误认知是否能够被识别和纠正？
4. Seed 是否会自然形成，并体现稳定的实际价值？
5. ALAYA 是否对真实开发工作产生可观察的帮助？

本阶段不以认知对象数量、Proposal 数量或 Seed 数量作为成功标准。

## 3. 基本原则与范围

### 3.1 基本原则

**真实使用优先**

使用 ALAYA 完成真实开发工作，包括功能开发、Bug 修复、重构、技术调研和工程决策。

**自然积累**

不人为制造 Memory、Knowledge 或 Seed，不要求每个任务都产生认知数据。

**证据优先**

区分检索、理解、实际应用和任务结果。不能因为 Context 返回了某条认知，就认为它
产生了帮助。

**允许失败**

允许观察到无效 Memory、错误 Knowledge、错误传播、Seed 缺失或认知机制没有体现
预期价值。

**最小变更**

只有真实使用暴露出问题，才考虑修改实现。优先修复现有机制，不增加新的架构和抽象。

**SOUL 固定**

Phase 9 期间 `skills/alaya/SOUL.md` 保持静态，不允许 Memory、Knowledge 或 Seed
自动改写 Persona，也不允许按任务变化 Persona。观察到的变化应归因于累计认知，
而不是变化中的行为指令。

### 3.2 本阶段不做的事情

- 不新增 Worker、后台任务或认知处理流水线。
- 不新增数据库、存储系统或事件总线。
- 不重新设计 Memory、Knowledge、Seed 的数据模型。
- 不改变 L0–L3 Governance。
- 不扩展 Seed Dynamics 理论和实现。
- 不要求 Agent 每次任务都调用全部 ALAYA 工具。
- 不重跑 Phase 8 的 70 次实验。
- 不人为创建认知对象来满足阶段指标。
- 不以统计显著性或预设任务成功率作为本阶段门槛。

## 4. 观察方向

本阶段只观察四个方向。

### 4.1 Memory Reuse

**研究问题：**

过去的开发经验能否在后续任务中被正确检索、理解和复用？

观察内容：

- Memory 的原始来源和形成背景。
- 后续任务是否检索到该 Memory。
- Agent 是否理解其适用条件。
- 是否实际应用于任务执行。
- 是否减少了重复调查、重复错误或无效尝试。
- 是否存在过期、错误、冲突或不适用的 Memory。

特别关注：

Memory 被检索到，不等于 Memory 被使用；Memory 被使用，也不等于它产生了正向帮助。

### 4.2 Knowledge Transfer

**研究问题：**

一个任务中形成的 Knowledge 能否帮助 Agent 解决另一个任务？

重点观察：

- Knowledge 的来源任务。
- 使用该 Knowledge 的后续任务。
- 两个任务之间的上下文差异。
- Agent 是否理解 Knowledge 的适用范围。
- Knowledge 是否实际影响了方案选择或执行。
- 是否有可观察的正面或负面结果。

区分四个层次：

| 层次 | 含义 |
| --- | --- |
| Retrieved | Knowledge 被检索到 |
| Understood | Agent 理解了 Knowledge |
| Applied | Agent 实际应用了 Knowledge |
| Helpful | 应用后出现了可观察的帮助 |

只有达到 Applied 或 Helpful，才能作为实际迁移价值的证据。

### 4.3 Cognitive Correction

**研究问题：**

ALAYA 能否发现、纠正并停止传播错误认知？

观察内容：

- 错误认知的来源。
- 错误被发现的原因。
- 是否形成修正记录。
- 修正后的认知是否得到正确采纳。
- 旧认知是否仍然被 Context 检索。
- 是否存在旧认知反复影响后续任务的情况。
- 修正过程是否产生新的错误。

重点不是要求系统永远不产生错误，而是观察错误是否能够被发现、纠正和控制。

### 4.4 Seed Emergence

**研究问题：**

在长期真实使用中，是否自然出现稳定、可复用的行为倾向？

观察内容：

- Seed 是否自然形成。
- 是否存在多个任务中的重复证据。
- 是否具有明确的适用条件。
- 是否能够解释 Agent 某种稳定的行为倾向。
- 是否出现反例。
- 是否在不同任务中保持有效。
- 是否需要修正或退役。

重要约束：

- 不人为制造 Seed。
- 不要求某个时间点必须出现 Seed。
- 不把 Seed activation 当作因果贡献。
- 不把 adoption 或 evaluation 当作效果证明。

如果整个 Phase 9 没有产生 Seed，应如实记录。这本身就是有效观察结果。

## 5. 真实使用流程

### 5.1 正常任务流程

开发者继续使用原有 Code Agent 和 ALAYA。

典型流程：

1. 开始真实开发任务。
2. Agent 根据正常工作流程使用 ALAYA Context。
3. Agent 执行任务。
4. Agent 根据实际工作结果提交 Event / Experience。
5. 在确实存在可复用认知时，显式提出 Memory / Knowledge Proposal。
6. Runtime 按现有 Governance Policy 执行验证和治理。
7. 认知对象进入后续任务的 Context 检索流程。

Task ID 是 ALAYA 的内部关联标识，不由用户写入任务说明。Agent 在任务开始时调用
`alaya_get_context`：新任务省略 `task_id`，接收 ALAYA 生成的 UUIDv4 并在当前任务
上下文中保存；同一任务后续的 Context、Event、Experience 和 Learning Proposal 都复用
这个 ID。新任务重新省略 `task_id` 以获得新 ID；恢复已有任务时才显式传入原 ID。
省略 `task_id` 的每次 `alaya_get_context` 调用都会生成新 ID，因此 Agent 必须在同一
任务内保存并复用首次返回的 ID，且不得向用户索要 Task ID。

不增加新的强制步骤。

尤其不要求每次任务结束都必须创建 Memory 或 Knowledge。

### 5.2 观察案例的选择

不需要记录所有任务。

优先记录以下情况：

- 历史 Memory 在新任务中被成功复用。
- Knowledge 在不同任务之间发生迁移。
- 历史认知帮助 Agent 避免重复错误。
- 错误认知被发现并修正。
- 某个 Seed 在多个任务中表现出稳定作用。
- ALAYA 返回了错误、过期或无关的认知。
- ALAYA 的认知没有帮助，甚至干扰了任务。

正面案例和负面案例都需要记录。

### 5.3 不干预正常工作

除非出现真实工程故障，不要求开发者为了观察而改变任务流程。

不要在任务开始前告诉 Agent 某条历史 Memory 一定有帮助，也不要人为安排任务来触发
某个 Seed。

尽量保留自然使用条件。

## 6. 证据记录规范

复用现有文件：

`docs/PHASE9_OBSERVATIONS.md`

不新增数据库或独立观察系统。

每个有价值的案例使用以下结构：

| 字段 | 说明 |
| --- | --- |
| Date | 发生日期 |
| Task | 真实任务及背景 |
| Cognitive object ID | Memory / Knowledge / Seed ID |
| Source / Provenance | 认知对象的来源 |
| Retrieval or activation | 是否被检索或激活 |
| Actual usage | Agent 是否实际使用 |
| Observed outcome | 实际观察到的结果 |
| Problems / counterevidence | 问题、反例或不确定性 |
| Conclusion | 对本案例的判断 |

建议在 Conclusion 中明确区分：

- No usage：没有实际使用。
- Usage without observable benefit：使用了，但没有观察到帮助。
- Positive contribution：观察到正向帮助。
- Negative contribution：观察到负面影响。
- Inconclusive：证据不足。

这些是观察记录的描述，不是新的 Runtime 状态或治理状态。

### 6.1 证据可信度

每个案例应尽可能保留可追溯证据：

- Task ID
- Event ID
- Experience ID
- Memory / Knowledge / Seed ID
- Proposal ID
- Context 调用记录
- 实际任务结果或相关测试结果

没有直接证据的判断应明确标记为推测。

尤其注意：

Context Retrieval、Activation、Adoption 和 Evaluation 都不能单独证明因果贡献。

## 7. 阶段排期

计划采用 6 周周期。

排期用于安排观察和评估，不构成强制实验次数或认知数据数量要求。

### Week 0：Readiness & Baseline

目标：确认 Phase 9 已具备真实使用条件。

工作：

- 确认 P8-R 的最终提交和代码基线。
- 确认 ALAYA 在日常开发环境中正常运行。
- 确认 Claude Code MCP、Hooks、Skills 的正常接入。
- 确认现有数据和日志能够追溯认知对象来源。
- 确认 `docs/PHASE9_OBSERVATIONS.md` 可用于记录案例。

交付：

- Phase 9 启动确认。
- 当前运行环境和版本记录。
- 观察文档初始化。

完成条件：

日常开发可以正常使用 ALAYA，不需要额外开发工作。

### Week 1–2：Natural Usage

目标：让 ALAYA 自然参与真实开发工作。

工作：

- 正常完成开发任务。
- 不人为制造认知数据。
- 不要求每个任务提交 Memory / Knowledge。
- 记录有价值的认知复用和异常案例。
- 观察是否出现跨任务关联。

重点：

确认 ALAYA 是否能够在真实工作中自然积累可复用认知。

交付：

- 第一批真实观察案例。
- 初步工程问题清单。

阶段判断：

如果没有足够案例，不做负面结论，继续观察。

### Week 3–4：Cross-task Observation

目标：重点观察跨任务认知价值。

工作：

- 继续正常使用 ALAYA。
- 关注历史 Memory 是否被再次使用。
- 关注 Knowledge 是否跨任务迁移。
- 关注错误认知是否持续传播。
- 关注是否出现自然形成的 Seed。
- 记录正面案例和反例。

重点：

从单任务的认知记录转向跨任务的实际使用证据。

交付：

- Memory Reuse 案例。
- Knowledge Transfer 案例。
- Cognitive Correction 案例（如果出现）。
- Seed Emergence 观察（如果出现）。

阶段判断：

判断现有机制是否已经体现初步长期价值，以及是否存在明显工程障碍。

### Week 5：Cognitive Quality Review

目标：审查认知质量，而不仅仅是认知使用情况。

工作：

- 回看已经记录的案例。
- 检查被复用的 Memory 是否仍然正确。
- 检查 Knowledge 的适用范围。
- 检查错误认知是否得到修正。
- 检查是否存在反复出现的错误。
- 审查 Seed 的证据和反例。

交付：

- 阶段性认知质量评估。
- 问题和限制清单。

注意：

本阶段不要求开发新功能。只有明确的真实问题才进入修复讨论。

### Week 6：Phase 9 Review

目标：形成阶段性结论。

工作：

1. 汇总全部真实观察案例。
2. 分别评估四个观察方向。
3. 区分工程可用性和认知实际价值。
4. 识别仍然无法回答的问题。
5. 决定是否需要针对真实问题进行最小修复。
6. 决定是否进入下一阶段。

交付：

`docs/PHASE9_FINAL_REPORT.md`

报告包含：

- 阶段概述。
- 真实使用环境。
- Memory Reuse 结果。
- Knowledge Transfer 结果。
- Cognitive Correction 结果。
- Seed Emergence 结果。
- 正面案例。
- 负面案例。
- 证据不足的部分。
- 工程限制。
- 下一阶段建议。

### 7.1 排期调整规则

6 周不是必须结束的期限。

如果出现以下情况，应允许延长观察：

- 真实任务数量不足以形成跨任务观察。
- 尚未出现可追溯的 Memory / Knowledge 复用案例。
- 错误认知纠正尚无足够案例。
- Seed 尚未出现，无法评估其长期表现。

不得通过人为制造任务、认知对象或 Seed 来满足排期。

## 8. 工程变更管理

Phase 9 默认冻结功能开发。

只有真实使用出现明确问题时，才允许提出修复。

每个修复必须回答：

1. 真实问题是什么？
2. 有什么运行记录或案例作为证据？
3. 是工程故障、数据质量问题还是认知效果问题？
4. 为什么现有机制无法处理？
5. 最小修复是什么？
6. 如何验证修复没有破坏现有治理和来源验证？

优先级：

- P0：数据错误、来源伪造、治理边界失效、错误认知越权进入 Context。
- P1：影响真实使用的检索、提交、关联或生命周期故障。
- P2：影响认知质量但有明确替代方案的问题。
- P3：体验优化和非必要增强。

不因单个低价值案例而扩展系统架构。

## 9. 阶段评估标准

Phase 9 不设定认知对象数量、Seed 数量、任务成功率或成本的硬性目标。

阶段评估允许四种结论：

**A. Demonstrated Value**

有可追溯的真实案例证明 ALAYA 在跨任务认知复用、错误避免或知识迁移方面产生了实际
帮助。

**B. Partial Value**

部分机制体现价值，但仍存在明显的适用范围、质量或可靠性限制。

**C. Insufficient Evidence**

真实案例不足，尚不能判断长期认知价值。

**D. Expected Value Not Demonstrated**

经过足够的真实使用观察，某些认知机制仍没有体现预期价值，或产生了负面影响。

各观察方向可以得到不同结论，不要求统一评级。

特别是：

- Memory 有价值，不代表 Knowledge 一定有价值。
- Knowledge 有价值，不代表 Seed Dynamics 已经成立。
- Seed 没有出现，不代表 ALAYA 整体失败。
- 工程链路通过，不代表认知效果成立。

## 10. Phase 9 最终交付

本阶段只要求以下交付：

| 交付物 | 内容 |
| --- | --- |
| `docs/PHASE9_PLAN.md` | 本阶段设计与执行计划 |
| `docs/PHASE9_OBSERVATIONS.md` | 真实使用观察记录 |
| `docs/PHASE9_FINAL_REPORT.md` | 阶段性结论和下一步建议 |

除非真实问题要求，否则不新增代码模块或其他工程交付物。

## 11. Phase 9 完成后的决策

Phase 9 完成后，不自动进入新的架构开发阶段。

根据证据选择：

1. 如果 ALAYA 已体现真实价值：继续扩大正常使用范围。
2. 如果只有部分机制有效：针对具体问题进行最小改进。
3. 如果证据不足：延长真实使用观察。
4. 如果某些机制长期没有体现价值：重新审视其必要性。

最终判断标准：

**ALAYA 是否能够通过真实任务的持续积累，让 Agent 在后续任务中更可靠、更准确、
更少重复犯错。**

这比产生多少 Memory、Knowledge 或 Seed 更重要。

**Phase 9 的核心不是让 ALAYA 产生更多认知对象，而是验证它积累的认知是否真正有用。**

## 排期总览

**Phase 9 · 6 周计划**

计划周期 · 2026-12-22 起，按实际使用情况弹性调整

| 阶段 | 日期 | 重点 |
| --- | --- | --- |
| Week 0 | 12/22–12/28 | **Readiness & Baseline**：环境确认、运行基线、观察文档初始化 |
| Week 1–2 | 12/29–01/11 | **Natural Usage**：正常开发，积累自然产生的认知案例 |
| Week 3–4 | 01/12–01/25 | **Cross-task Observation**：观察 Memory 复用、Knowledge 迁移和认知纠错 |
| Week 5 | 01/26–02/01 | **Cognitive Quality Review**：审查认知质量、反例和错误传播 |
| Week 6 | 02/02–02/08 | **Phase 9 Review**：形成报告，决定继续观察还是最小改进 |

## 执行节奏

不要把 6 周理解成 6 周持续做实验。

实际节奏应该是：

- 日常开发：正常使用 ALAYA，不额外增加工作负担。
- 每周一次：花少量时间回顾值得记录的案例。
- 第 3 周：第一次检查是否真正出现跨任务复用。
- 第 6 周：形成阶段性判断，而不是为了结项强行给出成功结论。

尤其不要让 Code Agent 为 Phase 9 编写一套新的观察工具。现有日志和
`PHASE9_OBSERVATIONS.md` 足够作为起点。
