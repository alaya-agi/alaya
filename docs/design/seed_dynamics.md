# ALAYA Seed Dynamics

**Version:** 1.0（理论冻结版）
**Status:** 理论冻结（2026-12-21）；进入 Phase 8 真实使用验证
**Scope:** Phase 1（Seed Formation）→ A1–A3（形成机制与边界）→ B1–B4.4（强度、范围、交互、时间）→ C1（本体归属）→ Consolidation（统一收敛）→ 评审收敛与 Phase 8 验证接口
**Companion:** [`../PHASE8_VALIDATION_PLAN.md`](../PHASE8_VALIDATION_PLAN.md) — Phase 8 的完整执行协议、指标口径与 P8.1–P8.5 步骤

> 本文档是 Seed Dynamics 的单一规范文本。它整合了全部阶段的研究结论、统一收敛以及后续评审补充的边界条件；早期阶段文档中的措辞若与本文档冲突，以本文档的最终定义与边界为准。阶段来源索引见 Appendix B。

## 0. 文档说明

### 0.1 三个层次必须分开

如果以下三个层次混在一起，理论就会变成无法验证的概念体系，或者反过来被当前数据库 Schema 限制：

1. **Ontology（本体论）：** 我们认为认知系统中可能存在什么；
2. **Epistemology（认识论）：** ALAYA 能够从外部观察和推断什么；
3. **Engineering & Governance（工程与治理）：** ALAYA 实际应该维护、执行和约束什么。

Seed Dynamics 的目标不是建立一套关于智能本质的完整哲学体系，而是解释 ALAYA 如何认识、维护和利用 Agent 的历史认知倾向。

### 0.2 术语约定

| 术语 | 含义 |
| --- | --- |
| **Seed** | 本体论对象：Agent System 所具有的、具有历史连续性的条件性认知倾向 |
| **Seed Representation** | ALAYA 存储和维护的可修订表征，即数据库中的“Seed 记录” |
| **Seed Hypothesis** | 表征所表达的假设：倾向 + 条件结构 + 预期影响 + 证据 + 反例 + 替代解释 |
| **Disposition** | 潜在倾向本身，不是可直接读取的字段，也不是一条行为记录 |
| **Agent System** | 模型 + Runtime/Harness + 配置 + 历史连续性构成的认知行动系统 |
| **Projection / Activation** | ALAYA 判断某个 Seed Representation 与当前任务条件相关，并将其纳入上下文 |
| **Manifestation** | 在 Agent 与环境的交互中观察到的表现 |

早期文档（A3、B2）曾把 “Seed” 同时用于指代本体倾向和外部表征。C1 与 Consolidation 已将它们拆分为 **Seed** 与 **Seed Representation**；本文档统一采用这一区分。CLI 与数据库中的 `seed` 一词按工程惯例指 Seed Representation。

### 0.3 与 ALAYA 当前实现的关系

- 本文档是概念基础，不要求新增数据库实体、状态机或自动推断机制。
- 当前实现（Phase 1–7 与治理模型修订 D29）只实现了其中一部分能力；与理论要求的对应关系见 §8.7。
- Phase 8 检验的是这些概念假设在真实任务中的价值，而不是理论自身的完备性。

## 1. 核心定义与结论

### 1.1 最终定义

**Seed（Ontological Definition）**

> A Seed is a historically continuous, condition-dependent cognitive disposition of an Agent System, whose manifestations and functional influences emerge through the interaction between the Agent System and its environment.

中文：

> Seed 是 Agent System 所具有的一种具有历史连续性的条件性认知倾向，其表现与功能影响通过 Agent System 和环境之间的交互而产生。

**Seed Representation（Epistemic / Engineering Definition）**

> A Seed Representation is an externally maintained, revisable representation of a hypothesized cognitive disposition, grounded in historical experience and used to support the Agent System's future cognition and behavior.

中文：

> Seed Representation 是一种由外部系统持续维护、可以修订的认知倾向表征；它具有历史经验依据，并用于支持 Agent System 未来的认知与行为。

定义包含五个必要成分：

| 成分 | 含义 |
| --- | --- |
| Historically grounded | 有历史形成依据，不是任意编写的原则 |
| Cognitive disposition | 是倾向，不是单次行为、静态知识或固定规则 |
| Condition-dependent | 表现依赖条件，不是无条件行为属性 |
| Agent System | 具有历史连续性的认知行动系统，而不是孤立的模型实例 |
| Relational manifestation | 通过与环境的交互表现并产生功能影响 |

其中最重要的是 **Disposition**：Seed 不是 Agent 必须执行的指令，而是关于 Agent 在特定条件下可能如何认知和行动的历史性假设。这使它与 Prompt、Skill、Policy 有了根本区别。

### 1.2 收敛结论总览

| 主题 | 结论 |
| --- | --- |
| Seed Ontology | 历史形成的条件性认知倾向 |
| Seed Identity | 由历史连续性、功能连续性与条件结构共同解释 |
| Seed Formation | 多种历史机制参与，不存在通用形成阈值 |
| Seed Persistence | 持续性不要求属性不变 |
| Seed Transformation | 允许精细化、适应、重组、分化和替代 |
| Seed Interaction | 多个倾向可能相互影响，但共现不等于交互，交互不等于因果 |
| Temporal Dynamics | 认知演化具有路径依赖，不同过程发生在不同时间尺度 |
| Agent Relation | Seed 承载于具有历史连续性的 Agent System |
| Environment | 影响倾向表现，但不自动决定倾向身份 |
| Seed Representation | ALAYA 对 Seed 的外部、可修正表征 |
| Epistemology | 认识、激活、表现、影响和因果贡献必须区分 |
| Governance | 自主演化、策略治理、人类控制边界 |

最小理论集合压缩为 15 条核心原则，见 Appendix A。其他细分概念是解释工具，不需要继续升级为独立公理。

## 2. 概念边界

### 2.1 不再增加核心认知对象

ALAYA 只需要明确以下对象及其边界：

| 对象 | 核心含义 | 与 Seed 的关系 |
| --- | --- | --- |
| Event | 发生过的事件 | 原始事实记录 |
| Experience | 对事件及其结果的经验性组织 | Seed 的历史依据 |
| Memory | 为后续任务保留的信息 | 可包含 Seed 的历史证据 |
| Knowledge | 对事实、关系或规律的认识 | 可以支持或反驳 Seed |
| Pattern | 对多条经验关系的结构性解释 | 是 Seed Hypothesis 的可能前身，但不等同于 Seed |
| Seed | 被假设具有历史连续性的条件性认知倾向 | 本体论对象 |
| Skill | 可执行的能力或操作方法 | 可能表现 Seed，但不是 Seed |
| Policy | 约束行为的规范与权限 | 可以约束 Seed 的应用 |

过程与状态对象：

| 对象 | 含义 |
| --- | --- |
| Context | 当前表现所处的情境与条件 |
| Activation / Projection | ALAYA 判断相关并纳入上下文；是系统动作，不是倾向本身的状态切换 |
| Manifestation | 倾向在交互中表现出来的现象 |
| Evaluation | 对表现及其结果的观察、比较与解释 |

认识路径：

```text
Experience → Pattern → Seed Hypothesis → Validation → Operational Representation
```

这不是必须逐级通过的固定状态机：一个 Pattern 可能没有对应 Seed；一个已经存在的倾向也可能尚未被 ALAYA 识别；反例可以使已有假设重新开放。

### 2.2 Seed 不是什么

- **不是经验的压缩或摘要。** 经验摘要回答“过去发生了什么”；Seed 假设回答“历史经验形成了什么能在相关条件下影响未来认知与行为的倾向”。
- **不是 Memory、Knowledge 或 Skill。** 例如：Memory 是“上次修改 API 前检查调用方避免了问题”；Knowledge 是“修改公共 API 要考虑调用方兼容性”；Skill 是“如何扫描调用方”；Seed 假设是“面对跨模块变更时倾向于优先识别依赖关系和边界约束”。
- **不是 Policy。** Policy 约束可以做什么；Seed 描述可能如何认知和行动。
- **不是模型参数。** ALAYA 不训练模型，也不修改权重；它不声称 Seed 已被写入基础模型内部。
- **不是固定工作流或 Prompt。** 固定流程可能产生稳定行为，但缺乏历史形成依据与条件性倾向身份。
- **不是 Pattern 的升级状态。** Pattern 是对经验关系的解释；Seed 还要求被假设具有历史形成过程和潜在功能影响。

## 3. 形成：从经验到 Seed 假设

### 3.1 经验连续性（A1）

经验连续性不是记录数量的累积，而是历史经验之间持续存在的关系。至少有四种连续性：

| 类型 | 含义 | 证据地位 |
| --- | --- | --- |
| Temporal Continuity | 时间上的先后与相续 | 最弱，只说明顺序 |
| Contextual Continuity | 共享情境、任务或环境条件 | 关联线索 |
| Structural Continuity | 不同经验之间存在结构对应 | 较接近形成依据 |
| Functional / Causal Continuity | 先前经验改变了后续认知或行为的功能关系 | 最强，但仍需验证 |

关键原则：

- **连续性不等于相似性。** 语义相似只是线索；结构对应和功能影响更接近 Seed Formation 的依据。
- **连续性不等于因果性。** 历史关联可以支持假说，不能代替因果验证。
- **经验关系是网络，不是单链。** 但当前不需要复杂图数据库；保留来源与关系证据即可。
- **连续性是可修订的。** 新经验可以重新解释旧经验，改变原有模式的范围和意义。
- **要问“谁的经验在连续”。** 连续性的承载者是具有历史连续性的 Agent System，而不是数据库行或单次会话。

### 3.2 模式涌现（A2）

认知模式不是聚类结果，而是一种解释结构。一个候选模式至少应具有三个特征：

| 特征 | 要求 |
| --- | --- |
| Explanatory Coherence | 能解释多条经验之间的共同关系，也能解释为什么某些经验不符合 |
| Predictive Reach | 能对尚未观察的情境提出可检验预测 |
| Counterfactual Sensitivity | 能回答“如果该模式不成立/条件改变，结果会怎样” |

避免 LLM 过度归纳的四种检查：

1. **主动寻找反例**，而不是只收集支持案例；
2. **生成竞争性解释**，允许多个假设同时存在；
3. **识别抽象层级错误**：过度具体（依赖语言/工具）与过度抽象（不可证伪）都不可取；
4. **保留不确定性**：允许“没有发现稳定模式”；零个新 Seed 是有效结果。

反例不只是负面证据：它通常用于细化条件结构，使假设从“总是”收缩为“在某某条件下”。多个模式之间允许竞争与共存；LLM 负责提出解释、寻找反例和修订假设，Runtime 负责来源完整性、权限、审计和合法状态变更。

验证 Pattern Emergence 时，应观察模式是否解释多个独立任务、是否被反例修正、是否产生可检验预测、是否在新任务中得到支持，而不是统计 Seed 数量。

### 3.3 形成边界（A3）

Pattern 与 Seed 的本质区别：

- Pattern 是对经验关系的解释；
- Seed 假设还要求存在一个具有历史形成过程和潜在功能影响的倾向。

必须区分：

| 区分 | 含义 |
| --- | --- |
| Existence vs Availability | 倾向可能存在但当前不可用；可用性依赖条件与能力 |
| Formation vs Recognition | 倾向的实际形成可能早于 ALAYA 对它的识别 |
| Recognition vs Validation | 识别是认识事件；验证是证据状态变化 |
| Behavior vs Attribution | 观察到行为变化，不代表能将其归因于历史经验 |

单次 Experience 不能自动证明 Seed 已形成，但可以触发高价值假设。因此允许双路径：

1. **Cumulative Formation：** 多个 Experience 逐渐显示共同认知结构 → 结构抽象 → Seed Hypothesis；
2. **High-impact Formation Hypothesis：** 一次具有显著信息量的 Experience 暴露可能持续影响后续认知的变化 → 变化假设 → Seed Hypothesis。

两条路径共享后续验证：持续性、情境依赖、行为迁移与反例。

行为变化的可能来源必须区分：

| 来源 | 是否能直接称为 Seed |
| --- | --- |
| Model Prior（基础模型先验） | 不能 |
| Instruction Conditioning（Prompt/指令/Skill） | 不能直接称为经验形成的 Seed |
| Contextual Priming（当前上下文临时影响） | 不能直接称为持续倾向 |
| Memory Retrieval（历史经验被重新注入） | 不能直接证明 Seed 形成 |
| Experience-driven Adaptation（历史经验产生的持续功能性变化） | 符合 Seed 假设的目标机制 |
| Interaction-induced Adaptation（工具/环境/会话内反馈导致的变化） | 不能全部归功于 ALAYA |

ALAYA 的定位不是“训练模型”，而是维护一种外部化表征，使系统级的历史经验能够影响后续认知：

| 形态 | 含义 | ALAYA 当前能力 |
| --- | --- | --- |
| Intrinsic Seed | 模型或 Agent 内部状态发生持续改变 | 无法直接观察或修改 |
| Externalized Seed | 外部维护的、可调用的认知倾向表征 | 当前目标形态 |
| System-level Seed | Agent + ALAYA + Context + 工具 + 反馈共同形成的持续学习循环 | 最可能实现的系统级目标 |

### 3.4 渐进形成机制（B4.2）

必须区分三个过程：

1. **Experience Accumulation：** 经验、反馈与记录的积累；
2. **Dispositional Formation：** 潜在倾向的形成与条件结构变化；
3. **Seed Recognition：** ALAYA 识别并表达出 Seed Hypothesis。

历史经验至少通过五种机制参与倾向形成：

| 机制 | 说明 |
| --- | --- |
| Reinforcement | 在特定条件下反复产生有效结果，使后续更易表现；但重复成功不等于倾向增强 |
| Error-driven Revision | 错误和反例改变倾向的内容或条件结构，而不只是削弱 |
| Contextual Differentiation | 一个笼统倾向分化为多个条件化表现 |
| Relational Reorganization | 多个倾向之间的关系发生重组，可能形成稳定功能组织 |
| Inhibitory Learning | 学会在某些条件下不采用原倾向；抑制不等于原倾向消失 |

形成可以是渐进的，也可以是快速的；不存在统一的经验数量、稳定性或可观察性门槛。临界现象可能存在，但不是所有形成过程都有临界点。尚未稳定的倾向也可以作为早期假设存在，但必须允许撤回。Higher-order Seed 的形成机制与普通 Seed 不同，不能由普通 Seed 的规则自动推导。

### 3.5 可检验的 Seed Hypothesis

Seed Hypothesis 应具备可检验的表达结构（这是表达契约，不是要求所有字段由固定规则计算）：

| 维度 | 需要回答的问题 |
| --- | --- |
| Proposed disposition | 假设存在什么潜在倾向？ |
| Origin experiences | 它来自哪些 Experience？ |
| Context | 什么情境下可能出现？ |
| Cognitive pathway | 可能影响注意、问题表征还是策略？ |
| Expected influence | 预期会改变什么行为？ |
| Scope | 适用于什么任务与条件？ |
| Exceptions | 什么情况下可能不适用？ |
| Supporting evidence | 有哪些支持证据？ |
| Contradicting evidence | 有哪些反对证据？ |
| Alternative explanations | 是否存在其他解释？ |
| Validation status | 当前验证到什么程度？ |

工程约束：

- 不把 Seed Creation 设计成“Experience Count ≥ N”的规则触发器；
- 不要求庞大 Pattern Mining / Causal Inference Pipeline；
- LLM 可以提出零个、一个或多个假设；Runtime 检查来源、权限、证据引用与治理约束；
- 认知内容的判断保持开放，认知状态的治理必须受约束。

## 4. 单个 Seed 的动态属性

### 4.1 Seed Strength（B1）

“强度”一词容易混淆六种不同问题：

| 维度 | 真正要回答的问题 |
| --- | --- |
| Dispositional Strength | 这种倾向本身有多稳定、多明显？ |
| Evidential Support | 有多少证据支持它确实存在？ |
| Activation Propensity | 在相关情境中它有多容易被激活？ |
| Functional Influence | 激活后它对认知和行为产生多大影响？ |
| Persistence | 它能否跨时间、任务和环境保持？ |
| Epistemic Confidence | ALAYA 对上述判断有多大把握？（这是认识状态，不是 Seed 属性） |

Seed 的动态属性分为三个层次：

| 层次 | 内容 |
| --- | --- |
| A. Dispositional Properties | 条件性倾向、功能影响能力、持续性、Scope |
| B. Observational Properties | 激活观察、行为表现、情境变化、结果关联 |
| C. Epistemic Properties | 支持/反对证据、替代解释、验证局限 |

A 是被认识的对象，B 是观察到的现象，C 是对现象的解释和判断；B 的变化不能自动改写 A。

Strength、Stability、Plasticity 必须分开：

- **Strength：** 当前条件下功能影响的强弱；
- **Stability：** 在时间、任务和环境变化中保持的程度；
- **Plasticity：** 因新经验而调整的能力。

Seed 越强不一定越好；高稳定性和高可塑性也不一定都是优点。目标是适应情境的认知倾向，而不是最大化强度或激活频率。没有可靠测量依据时，不设置统一数字评分；LLM 负责解释变化，Runtime 记录可审计的观察与变更。

### 4.2 Seed Scope（B2）

适用范围必须区分三个问题：

| 类型 | 含义 |
| --- | --- |
| Observed Scope | ALAYA 到目前为止在哪些情境中观察到过这种倾向？ |
| Hypothesized Scope | ALAYA 认为它可能在哪些情境中成立？ |
| Functional Scope | 它实际上在哪些情境下能够产生预期功能影响？ |

Scope 不是领域标签或关键词，而是条件结构。它是多层次的条件结构，但不能简单采用层级继承：`domain → task → context` 的继承会掩盖条件组合与反例。

Scope Hypothesis 建议表达：

| 要素 | 含义 |
| --- | --- |
| Applicability Claim | 在什么条件下可能发挥功能？ |
| Structural Conditions | 使倾向具有意义的关系结构是什么？ |
| Supporting Cases | 哪些 Experience 支持该范围？ |
| Boundary & Counterexamples | 哪些案例限制或挑战该范围？ |
| Transfer Hypotheses | 哪些尚未验证的领域或情境可能适用？ |
| Alternative Explanations | 是否存在其他解释？ |

Scope 可以发生四类变化：Expansion（扩大）、Contraction（缩小）、Differentiation（分化）、Reorganization（重新组织）。同一个 Seed 可以存在多个竞争性 Scope Hypothesis，不应过早选出一个“唯一正确”的范围。

关键原则：

- 迁移失败也是 Scope 的证据；结构相似只能提出迁移假设，不能证明跨域迁移成立；
- Scope 必须包含不适用条件与反例，而不只是适用条件；
- Scope 不是 Activation：适用性判断、实际激活和功能效果评价必须分开；
- 未激活不等于不存在；不适用不等于倾向衰减。

> Seed Dynamics 不是让 Seed 不断增强的过程，而是逐渐理解其功能能力、适用条件和变化边界的过程。

### 4.3 Conditional Disposition（B2 深入）

三种倾向本体论立场：

| 立场 | 主张 |
| --- | --- |
| Intrinsic Disposition | 倾向是对象内在属性 |
| Conditioned Disposition | 倾向由条件组合定义 |
| Relational Disposition | 倾向通过 Agent 与环境的交互表现 |

ALAYA 采用综合立场：**Historically Grounded Relational Disposition**——有历史来源的条件性功能倾向，在 Agent 与环境的交互关系中表现出来。

条件分为四类，而不是全部塞进 `scope`：

| 条件 | 含义 | 示例 |
| --- | --- | --- |
| Constitutive Conditions | 参与定义 Seed 是什么 | 依赖不明确、局部行动可能产生非局部影响 |
| Enabling Conditions | 使倾向有机会表现 | 能访问代码、足够上下文窗口、工具权限 |
| Triggering Conditions | 使倾向在当前情境中进入认知过程 | 发现跨模块修改、出现未知依赖 |
| Masking / Interference Conditions | 阻止、削弱或改变表现 | 强制指令、冲突目标、错误上下文、竞争倾向 |

结构关系：

```text
Seed Identity（Constitutive Conditions）
        ↓
Manifestation Context（Enabling + Triggering Conditions）
        ↓
Interaction（Masking / Interference Conditions）
        ↓
Manifestation（可观察的认知/行为效果）
```

工程语义：

- Activation 不是“Seed 从非活动状态切换到活动状态”，而是“ALAYA 判断相关并将其纳入当前认知过程”；
- Manifestation 不等于 Task Success；
- Non-manifestation 不等于 Non-existence；
- Manifestation 不等于 Causal Contribution；
- Seed 不能退化为开发者预编码的 If-Then 规则。

## 5. 多 Seed 与认知组织

### 5.1 Seed Interaction 本体论（B3.1）

关系有三种意义：Ontological Relation（认知系统中真实存在的关系）、Functional Relation（交互中观察到的功能关系）、Epistemic Relation（ALAYA 对关系的判断）。它们不能互相替代。

证据层次：

| 层次 | 含义 |
| --- | --- |
| Co-occurrence | 相关表现同时出现（最低关系主张） |
| Functional Interaction | 共同参与与特定功能变化有关 |
| Causal Interaction | 有干预证据支持因果作用 |
| Ontological Relation | 假设认知系统中存在相应的真实倾向关系 |

五种可能的功能交互：

- Reinforcement（相互增强）
- Complementarity（相互补充）
- Competition（相互竞争）
- Inhibition（相互抑制）
- Modulation（条件调节）

原则：不能因共现预设关系；共现不等于交互；功能关系不等于因果关系；关系依赖情境且可能非加性；关系假设可修订；共享表现不等于直接交互；外部维护的关系图不等于 Agent 内部认知结构的完整映射。

### 5.2 涌现性交互（B3.2）

| 概念 | 含义 |
| --- | --- |
| Aggregation | 能力的简单叠加 |
| Synergy | 整体效果更好，但仍可由组成部分解释 |
| Emergence | 出现具有相对稳定、可解释、可预测整体功能结构的组织 |

涌现需要反事实检验：整体效果更好不足以证明新的功能组织。Emergent Function 可以有自己的 Scope，不能直接继承组成 Seed 的 Scope；整体功能也可能反过来改变我们对组成 Seed 的理解。

只有当整体具有独立功能身份、组织连续性、条件身份、反事实可区分性和历史依据时，才值得提出 Higher-order Seed Hypothesis。高阶 Pattern 或功能组织不能自动升级为新的 Seed；固定工作流、Prompt 和 Skill 也不能自动被认定为历史形成的认知倾向。

### 5.3 Seed Competition（B3.3）

四类冲突必须区分：

| 冲突类型 | 含义 |
| --- | --- |
| Goal Conflict | 指向不同目标 |
| Strategy Conflict | 目标相同但方法不同 |
| Resource Competition | 资源有限导致的竞争 |
| Conditional Conflict | 不同条件下分别合理，但当前同时满足适用条件 |

竞争不等于消灭。可能的解决方式：

1. **Selection：** 当前条件下某一倾向获得表现机会；
2. **Integration：** 多个倾向共同参与，形成同时满足多个方向的新方案；
3. **Sequencing：** 不同阶段依次发挥作用。

竞争可以通过 **Context Transformation** 解决：一个倾向的表现改变后续情境，从而改变其他倾向的适用条件。协调者不一定是新的 Meta-Seed；更合理的解释是 Agent 的一般认知能力与交互过程共同形成协调，避免无限递归。ALAYA 可以提供认知结构，但不应替 Agent 预先决定所有冲突结果。

### 5.4 认知组织稳定化（B3.4）

三个不同对象：

| 对象 | 含义 |
| --- | --- |
| Behavioral Regularity | 相似行为反复出现；可能来自 Prompt、工作流、模型先验或工具约束 |
| Functional Organization | 多个倾向形成相对稳定的功能分工与关系 |
| Dispositional Stabilization | 形成具有自身历史、条件结构和功能倾向的整体组织 |

提出 Higher-order Seed Hypothesis 的五个理论条件：

1. **Independent Functional Identity：** 整体有可独立描述的功能身份，不只是组成清单；
2. **Organizational Continuity：** 功能关系与核心组织原则在不同任务中保持；
3. **Conditional Identity：** 整体有自己的条件结构，不简单继承组成 Seed 的 Scope；
4. **Counterfactual Distinguishability：** 能提出关于组成缺失、关系改变、环境变化的反事实问题；
5. **Historical Grounding：** 有可追溯的历史依据，而不是预设工作流或固定 Prompt。

Higher-order 只描述形成关系和组织层次，不意味着更强、更稳定、更普遍或更重要。递归必须受控：不强制层级，不把高阶组织自动晋升为 Seed，保持形成历史可追溯。

### 5.5 认知组织解体与重组（B3.5）

解体可能有五类原因：Component Loss、Relational Breakdown、Functional Degradation、Scope Obsolescence、Organizational Replacement。

组织身份依赖：Component Continuity、Relational Continuity、Functional Continuity。组织变化必须区分：Adaptation（适应）、Reconfiguration（重组）、Differentiation（分化）、Dissolution（解体）；以及 Re-emergence（重新出现）与 Reformation（重新形成）的区别。

本体论变化、功能变化、认识变化与治理变化必须分开：

| 变化类型 | 含义 |
| --- | --- |
| Ontological Change | 假设中的潜在倾向是否变化 |
| Functional Change | 观察到的功能关系是否变化 |
| Epistemic Change | ALAYA 对其判断是否变化 |
| Governance Change | Runtime 是否改变其检索或治理资格 |

`Retired` 等状态只表达治理决定，不证明本体论消亡；认知组织的解体也不要求组成 Seed 同等衰减。

### 5.6 认知系统整体演化（B3.6）

演化不等于增长，至少包括四种变化：

| 变化 | 含义 |
| --- | --- |
| Accumulation | 获得新的 Experience、Memory、Knowledge、Seed |
| Differentiation | 原有结构区分出更精细的条件与功能 |
| Reorganization | Seed 之间的关系与功能组织发生变化 |
| Pruning | 停止依赖不再适用、缺乏支持或产生负迁移的结构 |

三个层次：Dispositional Evolution（单个 Seed）、Organizational Evolution（多个 Seed 与功能组织）、Systemic Evolution（整个认知系统）。三个层次相互影响，但不能简单向上推导。

四种演化困境：

| 困境 | 风险 |
| --- | --- |
| Accumulation Trap | Context 拥挤、冲突增多、无关历史干扰 |
| Rigidity Trap | 历史上有效的倾向在环境变化后仍然主导 |
| Fragmentation Trap | Scope 过细、Seed 缺乏组织、无法跨任务迁移 |
| Complexity Trap | 高阶组织过多，协调成本超过收益 |

稳定性与可塑性之间没有固定最优比例；认知演化不假设普遍方向。可以用 **Adaptive Viability** 描述系统在环境、任务和自身结构变化中持续维持有效功能、识别失效边界并进行调整的能力，它包含 Functional Adequacy、Contextual Sensitivity、Structural Revisability、Historical Continuity 四个方面。Adaptive Viability 不等于每个任务都成功。

时间尺度必须区分：Immediate Dynamics（任务内）、Task-level Adaptation（任务后调整）、Longitudinal Evolution（跨任务/项目/运行环境）。不要把短期行为变化直接当作长期结构变化。

## 6. 时间、持续与身份

### 6.1 时间连续性（B4.1）

Seed 更接近 **Process-oriented Disposition**，而不是静态实体。时间连续性由四方面构成：Historical Continuity、Functional Continuity、Relational Continuity、Dispositional Continuity。

关键结论：

- 身份不需要一个不变内核；
- Persistence 不等于 Identity Continuity；
- 重复表现不能证明同一身份；
- Formation Time、Recognition Time、Validation Time 必须区分；不应为了工程方便把 Formation Time 写成 Creation Time；
- Record Identity（数据库记录身份）不等于 Dispositional Identity（倾向身份）；
- 身份不确定性必须能够被表达。

### 6.2 持续与转化（B4.3）

Persistence 不等于不变；它可能依赖历史持续性、功能持续性、倾向持续性和关系持续性。

五种转化形式：

| 形式 | 含义 |
| --- | --- |
| Refinement | 基本功能身份连续，条件结构与表现更精确；但不一定变得更好 |
| Adaptation | 功能身份连续，为适应新环境改变表现方式 |
| Reconfiguration | 内部功能组织发生变化，但整体功能身份可能仍连续 |
| Differentiation | 一个相对统一的倾向分化出多个具有独立功能身份的分支 |
| Replacement | 新倾向替代旧倾向；旧倾向的历史影响不一定被抹去 |

身份判断的四项解释性证据（不是自动判定算法）：

| 检验 | 问题 |
| --- | --- |
| Historical Identity Test | 新表现是否仍能追溯到原有形成过程？ |
| Functional Identity Test | 新旧倾向是否具有可区分且连续的功能身份？ |
| Conditional Identity Test | 原有条件结构是否仍能解释新的表现？ |
| Counterfactual Distinguishability Test | 把新旧倾向视为独立倾向，是否产生有意义的差异预测？ |

分化不一定是“变得更复杂”，也可能是原有功能统一性正在消失。替代不意味着旧 Seed 的历史影响消失。治理上的 Retirement 不等于本体论解体。

### 6.3 时间交互（B4.4）

五种时间交互：

| 类型 | 含义 |
| --- | --- |
| Sequential Influence | 一个 Seed 的形成或表现为另一个 Seed 创造条件；先后不等于因果 |
| Reciprocal Influence | 两个 Seed 在长期交互中相互改变；影响可能不对称 |
| Enabling / Inhibiting Influence | 一个 Seed 改变另一个 Seed 的表现机会，而不必改变后者本身 |
| Historical Reinterpretation | 后来形成的 Seed 改变 ALAYA 对早期 Experience 和旧 Seed 的理解 |
| Organizational Co-evolution | 多个 Seed 共同改变彼此的功能关系，形成组织层面的演化 |

认知历史具有路径依赖；不同 Seed 不会以相同速度演化。时间相关不等于因果，观察到的影响可能来自共同条件，因果方向可能无法从现有数据识别。必须区分历史重新解释、倾向本身变化与 ALAYA 的认识修订：“历史可以被重新解释，但不能被重新创造。”

工程启示：不只保存当前状态；不把关系永久化；不把历史影响等同于当前激活；不自动把共同演化解释为因果；不把认知演化等同于对象数量增加；保留历史解释的可修正性。

### 6.4 身份的操作规范（评审收敛补充）

以下规范用于未来扩展与实验记录，当前实现尚无 Seed 内容更新或 lineage：

1. **记录身份与倾向身份分离。** 一条记录的身份由 ID、来源、历史和变更记录表达；倾向身份是对历史连续性、功能连续性、条件结构与反事实差异的综合假设。
2. **实质性变更使用后继记录与 lineage。** 改变 disposition、scope、expected_effect 等实质内容时，保留原记录并创建后继记录，通过 lineage 表达派生、分化或替代关系；不静默覆盖历史。
3. **身份连续性即“继承预测义务”。** 后继记录若声称延续原 Seed 的身份，必须继续解释原 Seed 已有的预测、反例与失败案例，并至少提出一条新的可证伪预测；否则应视为新 Seed 或分化分支。
4. **分叉、合并与共享不自动构成身份继承。** 多个 Agent 共享同一条 Seed Representation，只能表述为 “Shared Representation, Related Dispositions, Identity Not Established”。
5. **不确定性必须可表达。** 身份连续、分化、替代或无法确定，都是合法判断；不要用状态字段强行给出唯一答案。

## 7. 本体归属与 Agent Identity

### 7.1 三个位置

| 位置 | 问题 |
| --- | --- |
| Dispositional Bearer（倾向承载者） | 倾向由什么具有历史连续性的认知系统承载？ |
| Manifestation Locus（表现位置） | 倾向通过什么交互过程表现出来？ |
| Representation Locus（表征位置） | ALAYA 在哪里维护对倾向的描述和认识？ |

三种立场：Agent-centric、Environment-centric、Relational。最终立场是 **Historically Grounded Relational Disposition**：

> Seed 是 Agent System 所具有的历史连续、条件性认知倾向，其表现与功能影响通过 Agent System 与环境的交互产生。

使用 Agent System 而不是 Model，因为 LLM Agent 的行为不只由模型决定；保留 Disposition，因为 Seed 不是单次行为或瞬时关系；强调 Relational Manifestation，因为表现依赖任务、工具、指令、Context 与其他倾向；不把 ALAYA 写入定义，因为倾向可以在没有被 ALAYA 记录时存在，而 ALAYA 也可能记录错误假设。

### 7.2 Agent System 的身份连续性

Agent System 至少涉及四个方面：Model、Runtime、Configuration、Historical Continuity。不能用“模型相同、Runtime 相同、配置相同或数据库相同”来简单判定同一个 Agent。

身份连续性的三个主要依据：

| 维度 | 判断问题 |
| --- | --- |
| Historical Continuity | 是否延续了原 Agent 的任务与认知历史？ |
| Functional Continuity | 是否仍承担连续的认知与行动功能？ |
| Organizational Continuity | 核心运行组织是否仍可解释为原系统的延续？ |

它们不是评分指标，也没有固定权重。Agent Forking 迁移的是历史表征与证据，不保证多个分支中的倾向身份同时延续；Agent Merge 是历史整合，不是自动的身份合并。模型升级、迁移运行环境、跨 Agent 共享 Representation，都需要重新验证功能连续性。

### 7.3 环境依赖

环境不是 Seed 的组成部分，但影响其表现。四类环境条件（Constitutive、Enabling、Triggering、Masking/Interference）见 §4.3；同一个环境因素在不同情况下可能承担不同角色。

必须区分：Environment Change、Manifestation Change、Scope Change、Dispositional Change、Identity Change。环境变化本身不意味着 Seed 身份变化。

### 7.4 ALAYA 的位置

- ALAYA 不拥有 Seed，也不是 Seed 的生成者或本体承载者；
- ALAYA 记录 Experience、识别可能的倾向、维护 Seed Representation、提供相关 Context、观察后续表现、根据新证据修订认识，并对表征变更进行治理；
- Context Injection 不等于 Disposition Transfer；需要区分：

```text
Retrieval ≠ Exposure ≠ Adoption ≠ Manifestation ≠ Causal Contribution
```

- Seed Representation 可以跨 Agent 共享，但功能效力需要分别观察；
- 不需要新增 Internal Seed、External Seed、Relational Seed 等生命周期标签；只需区分 Seed 与 Seed Representation，并在认识论层面表达承载者与条件。

## 8. 认识论、证据与治理

### 8.1 观察阶梯

Seed 的存在、调用、表现与因果贡献不能混在一起：

| 层级 | 问题 | Runtime 能否直接记录 | 所需证据 |
| --- | --- | --- | --- |
| Applicability | 当前情境是否落在条件结构内 | 否（词面匹配不足以证明语义适用） | 评审判断 |
| Projection / Activation | 是否被检索并放入上下文 | 是（`seed_activations`） | Runtime 记录 |
| Recruitment | Agent 是否在推理或行动中采纳该指导 | 否 | 轨迹评审 |
| Manifestation | 是否出现可观察的行为签名 | 否 | 轨迹、diff、评审 |
| Effect | 与对照相比结果是否改善 | 否（需要对照） | 组间比较 |
| Causal Contribution | 改善是否能归因于该 Seed | 否（需要干预/消融） | 匹配实验 |

历史来源（Historical Grounding）是前置条件，而不是同一层级的观察结果。**Projection 是 Runtime 唯一能直接确认的一层**。

### 8.2 三种容易混淆的成功

ALAYA 在 Task A 中识别出 Seed，在 Task B 中注入 Context，随后任务成功。这最多证明：

1. Seed Representation 被成功检索；
2. Context 被成功提供；
3. Agent 在该次任务中取得了某种结果。

它不能自动证明 Agent 采用了 Seed、Seed 改变了推理、Seed 导致了任务成功，或认知系统形成了稳定新倾向。因此继续保留 `causal_status: not_established`，直到有更强的干预证据。

### 8.3 可证伪性与证据类型

Seed Hypothesis 不能只收集支持证据，至少要考虑 Supporting Evidence、Contradicting Evidence、Alternative Explanations、Scope Boundaries、Missing Evidence。

四类证据：

| 证据 | 能说明什么 | 不能说明什么 |
| --- | --- | --- |
| Recurrence | 某种模式反复出现 | 不能证明因果 |
| Contextual Consistency | 模式与特定情境稳定关联 | 不能证明它影响行为 |
| Behavioral Transfer | 模式在新任务中出现 | 不能排除模型先验 |
| Intervention / Ablation | 移除或引入 Seed Context 后行为变化 | 仍需排除其他干扰 |

### 8.4 预测账本（Prediction Ledger）

Seed Dynamics 的一个关键操作化工具是预注册预测，而不是事后叙事：

- **事前：** 在任务开始前记录被投影 Seed 的预期适用性、预期行为签名、预测方向与强度、反事实基线；
- **事后：** 由不同上下文（而非生成该 Seed 的会话）逐条检查 `confirmed / refuted / not_observed / contaminated`，附轨迹、diff、测试与评审证据；
- **分开两类价值：** Q1 回溯发现价值（历史中能否发现好假设）与 Q2/Q3 前瞻干预价值（Seed 是否改变未来行为、修订是否改善表现）不能混为一谈；
- **激活次数不是效用：** 记录投影是必要的，但 Seed Utility 必须由预测、行为签名与对照证据支撑。

### 8.5 三个主体的职责

| 主体 | 主要职责 |
| --- | --- |
| LLM / Agent | 发现模式、解释经验、提出假设、寻找反例、提出修订 |
| ALAYA Runtime | 来源验证、隐私检查、权限判断、治理决策、持久化、审计 |
| Human | 控制高影响边界、治理策略和重大认知规范 |

LLM 可以提出新 Seed Hypothesis、旧 Seed 修订、分化、替代或高阶组织假设，但不能单方面决定这些假设已经成为事实。

### 8.6 治理状态与本体状态分离

治理模型修订（D29）确立了 L0–L3：

- **L0：** 自动应用（Experience / Evaluation / 普通 Memory 等）；
- **L1：** 由 Runtime 验证后应用（普通 Knowledge；自动状态上限为 `supported`，`validated` 需要显式人工批准）；
- **L2：** 受监督的自动演化（低风险、来源可验证的局部 Seed 可自动 `candidate → validated → active`）；
- **L3：** 高影响、安全敏感、来源不足或显式 gated 的变更需要人工批准与 adopt。

治理等级决定的是“系统允许什么操作”，不决定“Seed 是否真实存在”。必须区分：

- `Adopted` 不等于 Seed 已形成；
- `Active` 不等于 Seed 此刻真实参与了认知；
- `Retired` 不等于倾向已经消亡；
- `Rejected` 不等于对应倾向绝对不存在。

### 8.7 当前实现边界

当前实现细节见 [`GOVERNANCE_REVISION_REPORT.md`](../GOVERNANCE_REVISION_REPORT.md)、[`PHASE7_DESIGN.md`](../PHASE7_DESIGN.md) 与 [`TECHNICAL_DECISIONS.md`](../TECHNICAL_DECISIONS.md) D29。

已经具备的基础：

| 领域 | 当前能力 |
| --- | --- |
| Experience | 保留历史来源和原始经验记录 |
| Seed Representation | 有来源、状态、强度/置信/成熟度字段与治理转换；创建时始终是 candidate |
| Context | 检索、上下文投影与独立的激活记录 |
| Governance | L0–L3 策略、审计、人工边界、`seed adopt/reject/retire` |
| Evaluation | 不可变评估记录，保持 `causal_status: not_established` |
| Audit | 认知变更的历史依据与转换记录 |

理论上重要、当前不需要实现：

- 完整 Seed Formation 模型或自动形成算法；
- Seed 本体身份判定算法；
- 统一 Strength 计算公式；
- 自动化 Seed Differentiation / Higher-order Seed Discovery；
- 动态因果网络或自动因果推断；
- Agent Identity 自动推断、跨 Agent Seed 继承；
- 认知组织自动优化引擎或自动消亡判定。

当前需要特别避免的误区：

1. 不要让预编码阈值决定 Seed 是否形成；
2. 不要让 LLM 单方面决定 Seed 的真实存在；
3. 不要把所有 Memory 自动抽象为 Seed；
4. 不要因为 Experience 相似就自动合并 Seed；
5. 不要把 Seed 激活次数当作 Strength；
6. 不要因为长期未激活就自动 Retire；
7. 不要把 Seed Representation 的复制视为 Seed 继承；
8. 不要把 Context Injection 成功视为认知学习成功；
9. 不要为了表示所有理论关系而引入复杂图数据库；
10. 不要将因果学习宣称为当前已具备的能力。

## 9. 与唯识、现代认知科学的关系

唯识思想提供历史相续、条件依赖和相互熏习的哲学启发；现代认知科学提供倾向、学习、适应、交互与因果检验的理论工具；ALAYA 工程提供经验记录、认知表征、Context 介入、治理和实际验证机制。三者互相启发，但不能互相替代。

| 唯识思想 | 对 Seed Dynamics 的启发 |
| --- | --- |
| 刹那灭、恒随转 | 相续不等于静止不变 |
| 待众缘 | 倾向表现依赖条件 |
| 种子生现行 | 潜在倾向可能影响实际表现 |
| 现行熏种子 | 当前活动可能参与后续倾向形成 |
| 种子六义 | 种子不能被理解为任意静态存储记录 |

必须明确：唯识种子属于唯识自身的心识本体论；ALAYA 的 Seed 是关于 Agent System 历史性认知倾向的工程理论表征。二者不具有直接的本体等价关系。现代认知科学同样不能直接证明 LLM 内部存在与 ALAYA Seed 一一对应的结构，或证明某个行为改善就是 Seed 的因果贡献。

## 10. 未决问题与理论冻结

以下问题属于后续研究与真实实验，不需要通过增加概念来假装解决：

- LLM Agent 是否真的具有可独立识别的内部 Disposition？
- Seed 是否对应模型内部稳定的认知结构？
- 外部 Seed Context 能否形成长期稳定的系统级倾向？
- 不同模型之间是否可能共享某种功能性 Seed？
- Seed 的真实形成时间是否能够可靠估计？
- 多个 Seed 的交互是否具有可识别的因果结构？
- 负迁移出现后，Scope 缩小的效果是否优于直接 Retire？

**冻结声明：** Seed Dynamics 的核心定义与概念边界已经足够成熟，可以作为 ALAYA 的概念基础；不再继续扩展本体论。下一阶段由真实任务历史检验：ALAYA 能否从真实历史中发现比普通 Memory 更有价值的长期认知倾向，这些 Representation 能否在后续任务中产生可观察、可重复的功能价值，以及持续修订是否比静态 Seed 带来额外收益。

## 11. 从理论到验证：Phase 8

### 11.1 四个假设

| 假设 | 问题 | 最小比较 |
| --- | --- | --- |
| H1 Memory Value | 历史 Memory 是否能改善后续任务？ | B0 − A |
| H2 Knowledge Value | 结构化 Knowledge 是否比普通历史记录更有价值？ | B − B0 |
| H3 Seed Value | Seed 是否能提供 Memory/Knowledge 之外的增量价值？ | C2 − B |
| H4 Evolution Value | 持续更新 Seed 是否比使用静态 Seed 更有价值？ | C1 − C2 |

`B − A` 是普通历史认知积累的总效果（H1 + H2）；`C1 − B` 是 Seed Context 与持续更新的 bundle 增量，不能单独作为 H3 或 H4 的证据。

当前实现支持新 Seed 提案、lineage 引用和 `adopt/reject/retire` 状态转换，但不支持对既有 Seed 文本/Scope 的原地修订；因此 Phase 8 中 H4 主要验证“持续新增/采纳/淘汰 Seed（含后继 lineage 提案）相对冻结快照的增量”，文本/Scope 的实质修订须明确标记为未验证。

### 11.2 实验分组

| 组 | Memory / Knowledge | Seed Context | Seed 更新 | 目的 |
| --- | --- | --- | --- | --- |
| A — Baseline | 无 | 无 | 无 | 基线 |
| B0 — Memory only（诊断） | Memory；无 Knowledge | 无 | 无 | H1；让 H2 可分离 |
| B — Memory & Knowledge | 有 | 无 | 无 | H1/H2 主对照 |
| C1 — Full ALAYA（即 C） | 有 | 有 | 允许 | H4、整体价值 |
| C2 — Frozen Seed（诊断） | 有 | 有；冻结快照 | 冻结 | H3、H4 |
| D — Static Principle（诊断） | 有 | 人工静态原则（无历史来源） | 无 | 排除“好提示词/原则文本”解释 |

成本受限时，A/B/C 覆盖全部任务，B0/C2/D 只在 held-out 代表任务或子集上运行。C2 在积累期结束时从 C1 分叉，之后只冻结 Seed，不冻结 Memory/Knowledge。D 提供与 C2 的 Seed Context 尽量同内容、同长度、同位置的人工原则，但不提供历史来源与持续修订。

### 11.3 六项指标

| 指标 | 观察内容 |
| --- | --- |
| Task Success Rate | 任务是否按验收标准完成 |
| Task Completion Cost | wall-clock、token（含注入上下文）、轮次、工具调用、重试 |
| Repeated Error Rate | 同一错误类是否在后续任务再次出现 |
| Context Precision | 注入项中真正相关、真正被使用的比例 |
| Knowledge Reuse | 历史 Knowledge 被实质性复用的条目数 |
| Seed Utility | Seed 是否带来普通 Memory 无法解释的增量价值（按五个判据与证据等级判定） |

H1/H2 以 `Repeated Error Rate` 为主（辅以成功与成本）；H3/H4 以 `Seed Utility` 与 `Repeated Error Rate` 为主。其余为辅助。20–30 个连续任务只能支撑描述性比较与案例证据，不做统计显著性声明。

### 11.4 四类重点失败

| 失败 | 操作定义 |
| --- | --- |
| False Memory | 被检索的 Memory/Knowledge 与当时 repo 事实矛盾，或把误解固化为事实 |
| Premature Seed | 在少于 2 个独立 episode/任务或尚无后续确认时，被采纳并用于指导 |
| Negative Transfer | Seed 适用且被遵循，但动作在当前情境错误（测试失败、违背约束、需回滚） |
| Cognitive Rigidity | 上下文已有反证或信号变化，Agent 仍按旧 Seed 行动且不重新评估 |

四类失败在每轮任务后检查，而不是等到 30 个任务结束才检查。Negative Transfer 是重点：发现并缩小一个 Seed 的适用边界，与发现一个新 Seed 同等重要。

### 11.5 执行保障

- **隔离：** 每组每任务独立 clone/worktree 与独立 `--home`/数据库；同一 base commit、模型版本、提示词模板、工具权限与预算；
- **Seed/Knowledge 隔离：** 当前 `alaya_get_context` 总会投影 active Seeds，`alaya_list_seeds` 会暴露 candidate/pending；B/B0/C2 需使用 `require_seed_approval: true` 并限制 Seed 读取（或等价开关）；B0 的 Knowledge 隔离方式需在 P8.2 验证；
- **匹配与随机化：** 优先使用匹配任务、独立克隆与轮换执行顺序，不依赖 Runtime 的词面匹配或内生检索结果来构造对照组；
- **Rolling-origin 归因：** 任务 k 只能归因于任务 k 开始前已有的状态；`created_task = k` 的内容最早计入 k+1；
- **盲评：** 评分者不参与 Seed 生成；rubric 事先冻结；争议项不纳入主结论；
- **预测账本：** 事前写预测，事后由不同上下文检查；记录实际提供给 Agent 的 Context，而不只是检索结果；
- **任务内与跨任务区分：** 借鉴 Harness² 的双层反馈，采用 Propose–Probe–Evaluate–Revise；Probe 发生在后续真实任务，不在当前任务上反复调 Prompt；任务内调整不记作 Seed Evolution；
- **Kill criteria：** 同一 Seed 在两个独立 held-out 任务造成负迁移即 retire 或缩小 scope；若 `C1 ≈ C2`，H4 不成立；若 N 个任务后主指标无差异，如实报告 null；
- **反循环论证：** ALAYA-on-ALAYA 仅作为案例研究；强 P8.4 结论需要 held-out 任务或第二个仓库；检查 Seed 是否只是复述 repo 文档。

### 11.6 推进步骤

| 阶段 | 内容 |
| --- | --- |
| P8.1 Operational Readiness | 文档/配置/备份核查；Claude Code MCP、Hooks、Skills 基本工作流验证；Operational Readiness Report；不改代码 |
| P8.2 Pilot Setup & Baseline | 冻结任务目录（20–30）、模型/Agent/工具与预算；建立 A/B/B0/C1/C2/D 隔离环境与记录格式 |
| P8.3 Real-world Cognitive Accumulation | 真实连续任务中的认知积累、Seed 提出/采纳与使用观察；每轮检查四类失败 |
| P8.4 Comparative Cognitive Evaluation | 运行 A/B/C 与 B0/C2/D 子集，逐案例判断 Seed Utility，分别回答 H1–H4 |
| P8.5 Integration & Portability Validation | 可选、后续；真实 Codex 认证、Linux/macOS 运行与跨 Harness 验证；不阻塞 P8.3/P8.4 |

完整的操作协议、P8.1 现状、指标口径、模板与待确认事项见 [`../PHASE8_VALIDATION_PLAN.md`](../PHASE8_VALIDATION_PLAN.md)。

## Appendix A — 15 条核心原则

**A. Ontology**

1. Seed is a Historically Grounded Disposition. — Seed 是有历史依据的倾向，而不是任意编写的内容。
2. Seed is Condition-dependent. — 倾向的表现依赖条件结构。
3. Seed is not its External Representation. — Seed Representation 不是倾向本身。
4. Seed is not Memory, Knowledge, Skill, Policy, or Model Parameter. — 与这些对象有明确边界。

**B. Dynamics**

5. Experience Accumulation is not Dispositional Formation. — 经验积累不等于倾向形成。
6. Persistence Does not Require Invariance. — 持续存在不要求属性不变。
7. Formation and Transformation are Historically Continuous but Non-deterministic. — 形成与转化有历史连续性，但非决定论。
8. Seed Interaction and Organizational Evolution are Context-dependent. — 交互与组织演化依赖情境。

**C. Identity**

9. Record Identity is not Dispositional Identity. — 记录身份不等于倾向身份。
10. Representation Transfer Does not Guarantee Disposition Transfer. — 表征迁移不保证倾向迁移。
11. Similar Manifestation Does not Establish Common Historical Identity. — 相似表现不能建立共同历史身份。

**D. Epistemology**

12. Recognition is not Ontological Formation. — 识别不等于本体形成。
13. Activation is not Functional Influence. — 激活不等于功能影响。
14. Functional Influence is not Causal Contribution. — 功能影响不等于因果贡献。

**E. Governance**

15. Cognitive Hypotheses are Open to Revision; Governance Actions are Runtime-controlled. — 认知假设开放可修订，治理动作由 Runtime 约束。

## Appendix B — 阶段来源索引

| 阶段 | 核心贡献 | 本文档位置 |
| --- | --- | --- |
| Phase 1 — Seed Formation | 形成路径、可检验假设、LLM/Runtime 分工 | §3 |
| A1 — Experience Continuity | 四种连续性、连续性不等于相似性/因果性 | §3.1 |
| A2 — Pattern Emergence | 解释结构、三特征、反过度归纳、竞争性模式 | §3.2 |
| A3 — Seed Formation Boundary | Pattern/Seed 边界、双路径、形成/识别/验证时间、来源区分 | §3.3 |
| B1 — Seed Strength | 六种强度、Profile、强度/稳定性/可塑性、反单调性 | §4.1 |
| B2 — Seed Scope | 三种 Scope、条件结构、范围演化、竞争性 Scope 假设 | §4.2 |
| B2 深入 — Conditional Disposition | 四类条件、关系性倾向、Activation 语义 | §4.3 |
| B3.1 — Interaction Ontology | 关系层次、五种交互、非加性 | §5.1 |
| B3.2 — Emergent Interaction | 聚合/协同/涌现、反事实、涌现 Scope | §5.2 |
| B3.3 — Seed Competition | 四类冲突、三种解决方式、语境转换、协调问题 | §5.3 |
| B3.4 — Organizational Stabilization | 三个稳定化对象、高阶 Seed 五条件 | §5.4 |
| B3.5 — Organizational Dissolution | 解体与重组、组织身份、治理状态≠本体状态 | §5.5 |
| B3.6 — System Evolution | 四种变化、三个层次、四种困境、Adaptive Viability | §5.6 |
| B4.1 — Temporal Continuity | 过程性倾向、四种连续性、身份不确定性 | §6.1 |
| B4.2 — Formation Dynamics | 三个过程、五种机制、无普遍阈值 | §3.4 |
| B4.3 — Persistence and Transformation | 五种转化、四项身份检验 | §6.2 |
| B4.4 — Temporal Interaction | 五种时间交互、路径依赖、因果谨慎 | §6.3 |
| C1 — Ontological Location | 承载者/表现位置/表征位置、Agent System、关系性倾向 | §7 |
| Consolidation | 统一本体与身份框架、认识论、治理、15 条原则 | §1、§7–§8、Appendix A |
| 评审收敛 | 观察阶梯、Prediction Ledger、后继记录与 lineage、继承预测义务 | §6.4、§8.1、§8.4 |
| Phase 8 | 真实使用验证：H1–H4、A/B/C + B0/C2/D、六指标、四类失败 | §11、[`PHASE8_VALIDATION_PLAN.md`](../PHASE8_VALIDATION_PLAN.md) |

## Appendix C — 修订记录

| 版本 | 日期 | 变更 |
| --- | --- | --- |
| 1.0 | 2026-12-21 | 整合 Phase 1、A1–A3、B1–B4.4、C1 与 Consolidation；纳入评审收敛的观察阶梯、Prediction Ledger、记录身份/倾向身份与 lineage 规范；加入 Phase 8 验证接口。理论冻结。 |
