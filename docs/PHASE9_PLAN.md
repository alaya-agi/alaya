# Phase 9 — Longitudinal Cognitive Validation Plan

- **Status:** Ready to start after P8-R freeze
- **Principle:** Real Usage First, Evidence Before Expansion.
- **Scope:** Real development use and lightweight observation only

## 1. 验证目标

Phase 9 不再增加 ALAYA 功能，而是在真实开发工作中观察：

1. Memory 是否被后续任务正确检索并在实际执行中被使用。
2. Knowledge 是否发生跨任务迁移，而不只是“出现在 Context 中”。
3. 错误 Memory / Knowledge 是否会被发现、修正，并停止继续传播。
4. Seed 是否会在足够真实证据下自然出现；没有出现也作为有效结果记录。

Phase 9 的核心问题不是“是否又完成了多少次实验”，而是：

> 在真实开发工作中，ALAYA 积累的认知对象是否产生了可观察、可追溯、可反驳的价值。

## 2. 验证原则

- 使用真实项目、真实开发任务和真实工具调用。
- 不人为制造 Memory、Knowledge 或 Seed。
- 不要求每个任务都产生认知对象；没有值得提取的内容是正常结果。
- 不强制产生 Seed；长期没有 Seed 也必须如实记录。
- 不设计新的大型对照实验矩阵，不固定任务次数或成本预算。
- 不预设 ALAYA 必然改善任务表现。
- 不把 `alaya_get_context` 返回对象等同于 Agent 理解或使用了它。
- 不把 Seed activation、adoption 或 evaluation 当作因果贡献证明。
- 不把 Phase 9 的观察结果反过来用于放宽治理或来源验证。

## 3. 四个观察方向

### 3.1 Memory Reuse

记录过去的开发经验是否在后续任务中被正确检索并实际利用：

- Memory ID 与来源（Experience / Event）。
- 后续任务 ID 和任务描述。
- 检索结果及其相关性。
- Agent 是否在行动、决策或验证中实际使用该 Memory。
- 是否存在过期、错误、过度泛化或无关 Memory。

区分“Context 中出现”“Agent 引用了它”“Agent 据此改变了行为”三种情况。

### 3.2 Knowledge Transfer

观察一个任务形成的 Knowledge 是否帮助另一个任务：

重点分别记录：

- 被检索到：Context 或 search 返回 Knowledge。
- 被理解：Agent 在后续推理中正确复述或关联其适用范围。
- 被实际应用：Agent 在后续任务中采用该结论或据此调整实现。
- 产生可观察帮助：有测试、交付、审查或成本方面的可观察证据，且说明其他可能解释。

不要把前一层级直接当作后一层级已经成立。

### 3.3 Cognitive Correction

观察错误 Memory 或 Knowledge 是否被发现和纠正：

- 错误来源：原 Experience、Proposal、来源引用或抽象范围。
- 错误如何被发现：测试、代码审查、反例或后续失败。
- 是否形成了修正记录、撤回/替换记录或明确反证。
- 旧认知是否继续出现在后续 Context 中。
- 修正是否引入新的错误或范围过宽的结论。

如果现有机制只能新增记录而无法原地修订，必须如实记录这一限制。

### 3.4 Seed Emergence

只观察真实使用中自然出现的稳定、可复用行为倾向：

- 如果出现 Seed：记录来源、证据、适用范围和提案/治理结果。
- 观察其是否在不同任务中持续有效。
- 记录反例、失效情境和 Negative Transfer。
- 不将 activation、adoption 或 evaluation 解释为因果贡献。
- 如果长期没有 Seed，明确记录“未观察到自然形成”，不人为制造。

## 4. 使用方式

- 沿用现有 ALAYA MCP、Hook、CLI、Skill 和已有数据；不新增数据库、服务、
  Worker、调度器或复杂指标系统。
- Hook 与 MCP 共享 Task ID 时继续使用显式 `--task-id` / `ALAYA_TASK_ID` /
  `alaya_task_id`；MCP 服务器与 Hook 使用匹配的 `--provider`。
- 真实任务前按 Skill 调用 `alaya_get_context`；任务中允许 Agent 自行决定是否提交
  Event / Experience / Proposal，不强制每个任务形成认知数据。
- 复用现有 `proposal list`、`memory search`、`knowledge search`、`seed list`、
  `context build` 和既有事件/审计数据作为证据来源。

## 5. 记录方式

只在出现有价值的真实案例时记录，使用 `docs/PHASE9_OBSERVATIONS.md`。

每个案例使用以下结构：

- Date
- Task
- Cognitive object ID
- Source / Provenance
- Retrieval or activation
- Actual usage
- Observed outcome
- Problems / counterevidence
- Conclusion

不要求每个任务填写记录。没有认知对象、没有检索、没有实际使用，都应在相关案例中
如实写明，而不是补写或推断。

## 6. 工程变更规则

Phase 9 期间遵循严格最小变更原则：

- 真实使用出现问题后才考虑修复。
- 优先复用现有能力。
- 不增加没有真实需求支撑的新抽象。
- 不重新设计 Seed Dynamics。
- 不改变 L0–L3 治理模型。
- 不为了指标改变 Agent 工作流程。

任何工程修改都必须先回答：

1. 真实问题是什么？
2. 有什么证据？
3. 为什么现有机制无法处理？
4. 最小修复是什么？
5. 如何验证修复没有破坏既有边界？

同时区分：

- **工程故障：** 工具、存储、集成或契约问题。
- **数据质量问题：** Memory / Knowledge 内容错误、过期或范围不当。
- **认知效果问题：** 是否正确检索、理解、应用并产生实际帮助。

三者不能混为一个结论。

## 7. 阶段性评估

不预设固定运行次数或成本预算。积累足够真实案例后进行一次阶段性评估：

1. Memory 是否有真实复用价值？
2. Knowledge 是否出现跨任务迁移？
3. 错误认知是否能够被发现和修正？
4. Seed 是否自然形成？
5. ALAYA 是否为真实开发工作带来可观察收益？
6. 当前最大的实际限制是什么？

最终结论必须允许以下任意结果：

- 有明确价值。
- 有局部价值，但存在明显限制。
- 当前证据不足。
- 某些认知机制没有体现预期价值。

不得为了证明产品方向正确而解释或美化负面结果。

## 8. 当前解释边界

- P8-R 的真实 E2E 使用 Claude Code 2.1.353 Host 和
  `opencode-go/deepseek-v4.1-flash` 模型；不能表述为 Claude 模型效果验证。
- P8-R 只证明认知对象可形成、治理、持久化和跨任务检索，不证明长期认知质量。
- 当前身份是本地 caller-asserted，没有认证提供方；隐私门禁是启发式检查，不是完整
  PII 扫描。
- macOS/Linux 仍是交叉编译验证，不是运行时验证。
- 这些限制不阻塞 Phase 9 开始，但必须在观察结论中保留。
