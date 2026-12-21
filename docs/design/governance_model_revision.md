# ALAYA Governance Model Revision

**Version:** 1.0
**Status:** Implemented (2026-12-21) — see §16 for as-built notes
**Scope:** Phase 3–7 Governance Revision
**Prerequisite:** ALAYA Phase 1–7 MVP

---

## 1. Background

ALAYA 的初始治理实现倾向于要求 Memory、Knowledge、Seed 在正式生效前经过人工批准。

这种设计虽然能够降低错误认知进入系统的风险，但在真实使用场景下存在明显问题：

- Memory 的持续积累依赖人工审批，产生不必要的操作负担。
- Knowledge 的整理和更新无法自主完成。
- Seed 的演化速度受到人工审批吞吐量限制。
- 人类被迫参与大量低风险、重复性的认知管理工作。
- ALAYA 逐渐变成一个需要人工维护的知识管理系统，而不是能够持续积累认知的 Cognitive Layer。

这与 ALAYA 的产品定位不符。

本次设计修订的目标是：在保留治理能力、审计能力和人类控制权的前提下，使认知系统能够自主运行。

## 2. Core Principle

正式确立以下原则：

> Autonomous by Default, Governed by Policy, Human-Controlled at Boundaries.

中文：

> 默认自主运行，由治理策略约束，在关键权限与影响边界上保留人类控制。

具体含义：

1. 普通认知信息不应默认等待人工审批。
2. 自动采纳必须由 Runtime 授权策略控制。
3. LLM 可以提出认知变化，但不能自行改变治理规则。
4. 人工审批应针对高风险、重大影响或无法自动判定的情况。
5. 所有自动和人工决策均必须可追溯、可解释、可审计。
6. 自动采纳不等于事实正确，也不等于因果关系已经得到证明。

## 3. Separate Three Concepts

必须明确区分：

### 3.1 Persistence

信息是否可以被持久化。

持久化本身不意味着信息已经可信或可以影响未来行为。

### 3.2 Validation

Runtime 是否有足够证据认为信息满足特定质量要求。

验证可以包括：

- 来源可信度。
- 内容完整性。
- 证据充分性。
- 重复和冲突检测。
- 时间有效性。
- 适用范围。
- 风险等级。

### 3.3 Adoption

信息是否能够进入正式的认知状态，并被后续 Context Retrieval 使用。

Persistence、Validation、Adoption 不应被绑定成一个人工审批动作。

## 4. Governance Model

采用四级治理模型。

| Level | Name | Behavior |
|---|---|---|
| L0 | Automatic | 自动记录、维护和使用 |
| L1 | Validated | 自动验证，满足策略后自动采纳 |
| L2 | Supervised | 自动演化，强化审计、监测和抽样检查 |
| L3 | Human Governed | 必须获得明确的人类授权 |

### L0 — Automatic

适用于低风险、可逆、局部影响的信息。

- 自动持久化。
- 自动去重和更新。
- 不要求人工批准。
- 保留来源和审计记录。
- 遵守隐私与数据保留规则。

### L1 — Validated

适用于需要一定质量验证的认知对象。

- 自动生成候选。
- Runtime 自动验证。
- 满足策略后自动采纳。
- 证据不足时保持 Provisional。
- 冲突或过期时降低状态或撤回。

### L2 — Supervised

适用于可能长期影响 Agent 行为，但仍属于授权范围内的低风险演化。

- 自动生成和评估。
- 自动积累支持与反对证据。
- 满足策略后自动采纳。
- 强化 Audit、来源追踪和状态监测。
- 支持抽样检查和异常告警。
- 不要求每次人工批准。

### L3 — Human Governed

适用于高影响、敏感或涉及权限边界的认知变化。

典型场景：

- 安全原则。
- 权限边界。
- 不可逆操作规则。
- 跨项目广泛适用的行为规范。
- 修改 ALAYA 自身治理约束。
- 其他明确被策略定义为需要人类授权的事项。

L3 必须经过明确的人类授权，不能由 LLM 自行降低等级或绕过。

### Important

治理等级不应永久绑定在 Memory、Knowledge 或 Seed 类型上。

治理等级由对象的影响范围、风险、可逆性、证据质量和策略共同决定。

同一对象在不同阶段可以适用不同治理等级。

## 5. Cognitive Object Policies

### 5.1 Memory

**Default: L0 — Automatic**

Memory 主要负责保存有价值的历史信息。

预期行为：

- Experience 可以自动持久化。
- Memory 可以自动生成。
- Memory 可以自动更新、去重、合并。
- Memory 可以自动归档和过期。
- 记录来源、时间、关联任务和置信信息。
- 隐私敏感、明确禁止记录或来源不可信的内容遵循严格规则。

不应要求用户逐条批准普通 Memory。

注意：

- 自动保存不意味着自动认定为事实。
- Memory 不应因为被持久化而自动获得高可信度。
- 删除、隐私限制和数据保留策略仍然有效。

### 5.2 Knowledge

**Default: L1 — Validated**

Knowledge 代表经过组织、验证并可复用的信息。

预期行为：

1. LLM 或 Agent 可以提出 Knowledge Proposal。
2. Runtime 执行来源、证据、冲突和范围检查。
3. 满足策略后自动采纳。
4. 证据不足时进入 Provisional。
5. 发生冲突时可以标记 Conflict 或降低可信度。
6. 过期知识可以自动标记 Stale、Superseded 或进入相应归档状态。

不应要求用户逐条批准普通 Knowledge。

自动采纳不能把未经验证的推断包装成确定事实。

### 5.3 Seed

**Default: L2 — Supervised**

Seed 表达潜在的、可演化的认知倾向，不等同于普通知识或经验摘要。

预期行为：

1. 自动发现潜在 Seed。
2. 自动积累支持和反对证据。
3. 评估稳定性、适用范围和冲突。
4. 在授权策略范围内自动采纳低风险 Seed。
5. 高影响 Seed 必须进入 L3。
6. 持续监测 Seed 的表现。
7. 必要时自动降级、冻结或退休。

特别强调：

- Seed 被激活不代表它产生了因果贡献。
- Seed 被自动采纳不代表其因果关系已经成立。
- 因果状态必须独立记录。
- 不得把激活次数直接当作因果证据。

## 6. Lifecycle and State Management

本次修订必须区分对象生命周期与治理决策。

建议的概念流程：

Proposal → Runtime Validation → Governance Decision → Adoption / Provisional / Rejection → Monitoring → Revision / Retirement

这是一条概念流程，不要求所有对象使用完全相同的状态机。

### Memory

优先采用自动持久化和维护机制。

不应强行引入 Proposal / Approval 队列来管理每一条 Memory。

### Knowledge

建议支持以下概念状态：

- Provisional
- Active
- Conflict
- Stale
- Superseded
- Rejected
- Archived

实际实现时优先复用现有状态，只有存在明确需求时才增加状态。

### Seed

建议支持以下概念状态：

- Candidate
- Provisional
- Active
- Suspended
- Retired
- Rejected

同样优先复用现有状态，避免无意义的状态膨胀。

### State Transition

每次状态变化必须经过 Runtime。

LLM 不得直接修改认知对象的最终状态。

所有状态变化必须记录：

- Object ID
- Previous State
- New State
- Trigger
- Governance Level
- Policy Version
- Evidence References
- Decision Reason
- Timestamp
- Actor / Runtime Identity

## 7. Runtime Responsibilities

Runtime 是治理机制的执行主体。

### LLM / Agent

可以：

- 提交 Experience。
- 提出 Memory、Knowledge、Seed 相关变化。
- 提供证据和解释。
- 建议状态变化。

不能：

- 直接绕过 Runtime 修改正式状态。
- 自行批准高风险变化。
- 自行修改治理策略。
- 自行降低对象治理等级。
- 将未经验证的信息声明为已验证。

### Memory Runtime

负责：

- 自动持久化。
- 去重与合并。
- 生命周期维护。
- 来源和时间记录。
- 隐私及保留策略执行。

### Knowledge Runtime

负责：

- 质量验证。
- 证据管理。
- 冲突检测。
- 自动采纳。
- 过期和失效管理。

### Seed Runtime

负责：

- 候选 Seed 管理。
- 证据积累。
- 稳定性和风险评估。
- 授权范围内自动采纳。
- 激活与演化状态管理。
- 暂停和退休。

### Governance Runtime

负责：

- 计算或解析治理级别。
- 执行授权策略。
- 阻止未授权状态转换。
- 记录自动和人工决策。
- 保证 LLM 无法自行改变治理规则。

如果现有实现已经将这些职责整合在现有 Runtime 中，不应为了概念完整性强行拆分新的模块。

## 8. Policy Design

避免使用简单的 `auto_approve=true` 作为治理设计。

治理策略至少需要考虑：

- Object Type
- Risk Level
- Scope
- Reversibility
- Evidence Quality
- Provenance
- Conflict Status
- Required Authorization

治理策略由可信配置或 Runtime 管理。

LLM 可以提出策略调整建议，但不能直接执行策略修改。

默认策略：

| Object | Default Level | Default Behavior |
|---|---|---|
| Ordinary Memory | L0 | Automatic persistence |
| Ordinary Knowledge | L1 | Automatic validation and adoption |
| Local low-risk Seed | L2 | Automatic supervised evolution |
| High-impact Seed | L3 | Human authorization |
| Security / Permission Policy | L3 | Human authorization |

当风险无法判定、来源不可信或策略不明确时：

- 不得静默升级为 Active。
- 可以保留候选数据。
- 进入 Provisional 或 Human Review。
- 不影响 Agent 正常完成其他工作。

## 9. Audit and Observability

自动治理不能成为黑箱。

必须能够回答：

- 为什么这个对象被采纳？
- 使用了什么策略？
- 哪些证据支持该决定？
- 哪些证据反对该决定？
- 是谁或哪个 Runtime 执行了状态转换？
- 当前对象是否仍然有效？
- 是否发生过降级、冻结或退休？

自动决策和人工决策均需要 Audit Trail。

如果现有 AuditLog 已经能够承载这些信息，优先扩展现有结构，不创建平行审计系统。

## 10. Context Retrieval

Context Retrieval 应遵循对象的有效状态和治理规则。

建议：

- Active Memory 可以按照现有检索策略使用。
- Active Knowledge 可以参与检索。
- Active Seed 可以参与 Activation。
- Provisional 对象默认不进入普通 Context，除非明确作为低置信候选展示。
- Conflict、Stale、Rejected、Retired 对象不得作为普通有效认知使用。
- L3 对象只有在授权后才能生效。

检索、激活与因果贡献仍然是不同概念。

## 11. Backward Compatibility

本次是 Governance Revision，不是架构重写。

必须：

- 保留现有 CLI、MCP、Adapters、Skills 和 Hooks 接口。
- 尽可能复用 Phase 3–7 的数据结构。
- 保持已有数据可读取。
- 提供必要的数据库 Migration。
- 不破坏历史 AuditLog。
- 对旧的人工 Adopt / Reject 流程保持兼容。
- 不因为迁移而自动批准所有历史 Proposal。
- 不改变已有 Event、Experience 和 Idempotency 语义。

历史对象的状态迁移必须有明确规则和测试。

## 12. Security and Safety Boundaries

必须保留以下硬性约束：

1. 自动学习不能扩大 Agent 的系统权限。
2. 自动学习不能修改 ALAYA 的治理规则。
3. 自动学习不能绕过人类授权要求。
4. 不可信来源不能通过重复出现自动获得可信度。
5. 隐私和数据保留规则优先于自动积累。
6. 高风险认知变更不能通过降级治理级别绕过审批。
7. 所有自动状态变化必须能够审计。
8. 不能把模型置信度直接当成事实正确性或因果证据。

## 13. Implementation Scope

本次实现只解决以下问题：

1. 审查现有 Memory / Knowledge / Seed 状态机。
2. 审查现有 Proposal / Adopt / Reject / Retire 路径。
3. 找出所有将人工审批硬编码为唯一生效条件的地方。
4. 引入或调整 Runtime Governance Policy。
5. 实现 Memory 自动持久化与维护。
6. 实现 Knowledge 自动验证和条件采纳。
7. 实现 Seed 分级治理和授权范围内自动采纳。
8. 增加自动决策审计。
9. 调整 Context Retrieval 的有效状态判断。
10. 增加测试、Migration 和文档。

不在本次范围：

- 新建 Agent Runtime。
- 新建独立 Governance Service。
- 重构全部认知本体。
- 重写 Seed Dynamics。
- 引入复杂因果推断引擎。
- 引入分布式事件总线。
- 引入新的向量数据库。
- 构建大型 Web Console。
- 大规模扩展 Agent 宿主。

## 14. Acceptance Criteria

### Memory

- 普通 Memory 可以自动持久化。
- 普通 Memory 不需要人工批准。
- 支持来源追踪和自动维护。
- 隐私限制仍然有效。

### Knowledge

- 普通 Knowledge 可以自动验证。
- 满足策略的 Knowledge 可以自动进入 Active。
- 证据不足的 Knowledge 保持 Provisional。
- 冲突和过期能够被识别。
- 不要求逐条人工批准。

### Seed

- Seed 可以自动发现和积累证据。
- 授权范围内的低风险 Seed 可以自动采纳。
- 高风险 Seed 必须人工授权。
- Seed 的采纳与因果证明保持分离。
- 支持监测、降级、暂停和退休。

### Governance

- 自动决策由 Runtime 执行。
- LLM 不能绕过 Runtime。
- LLM 不能修改治理策略。
- 每次状态转换均有审计记录。
- 高风险对象不能通过修改自身字段降低治理等级。

### Compatibility

- 原有 Phase 1–7 测试继续通过。
- 现有 CLI / MCP / Adapter / Skills / Hooks 不发生非必要破坏。
- 历史数据可正常读取。
- Migration 可重复性和安全性得到验证。

### Operational

- `go test ./...` 通过。
- `go test -race ./...` 通过。
- `go vet ./...` 通过。
- Build 和目标平台交叉编译通过。
- 关键治理流程有集成测试。

## 15. Definition of Done

本次任务完成后：

- ALAYA 不再要求所有 Memory / Knowledge / Seed 人工批准。
- 普通认知信息能够自主积累。
- 自动采纳受到 Runtime Policy 约束。
- 人类只需要参与高影响和边界性决策。
- 所有决策可追踪、可审计。
- Phase 1–7 的核心架构和接口保持稳定。

最终设计原则：

**Autonomous by Default, Governed by Policy, Human-Controlled at Boundaries.**

## 16. Implementation Notes (As Built)

The revision is implemented without a schema migration or new dependency. The trusted
policy evaluator lives in `internal/application/cognitive/governance.go`, is versioned
`governance-revision-v1`, and is invoked by `Service.CreateProposals` inside the same
transaction that stores proposals and their creation transitions/audits.

- **Levels and defaults:** Experience/Evaluation and ordinary Memory are L0; ordinary
  Knowledge is L1; local low-risk Seed is L2; high-impact Seed, protected-policy
  Memory/Knowledge, and unknown proposal types are L3. Memory/Knowledge payloads
  containing policy-boundary phrases (`security policy`, `permission policy`, `access
  control policy`, `governance policy`, `permission boundary`) are L3. Seed payload
  fields are escalation signals only: confidence `< 0.4`, maturity `< 0.2`, fewer than
  2 unique declared provenance sources, or any human-readable Seed text (`name`,
  `description`, `disposition`, `applicability`, `expected_effect`) containing the
  whole token `all` or the substrings `global`/`security`/`permission`/`irreversible`
  force L3. L2 additionally requires database-verified provenance: at least 2 distinct
  existing source Experiences and/or Knowledge items whose Knowledge sources are
  `supported` or `validated` (candidate/rejected/deprecated Knowledge does not count).
  The same database-verified check applies to Runtime Seed rejection/retirement.
  `governance.require_seed_approval: true` forces all Seeds to L3; the default is
  `false`. Payload metadata cannot lower a level.
- **Automatic execution:** L0–L2 proposals are applied in the creation transaction.
  Experience/Memory/Evaluation are created directly. Knowledge is created `supported`
  when confidence `>= 0.7`, at least one evidence ref and at least one source Memory
  exist; otherwise it stays `candidate`. Runtime never self-promotes Knowledge to
  `validated` (explicit `rejected`/`deprecated` are preserved); `validated` is recorded
  only through explicit human approval. L2 Seeds are created as candidate and adopted
  `candidate -> validated -> active` in the same transaction. L3 stays `pending` for
  human review. Results are returned from the transaction without a post-commit
  proposal re-read.
- **Missing provenance:** validated payloads with missing database references are not
  rolled back as errors; only that proposal is deferred (`pending`,
  `decision_status=deferred`, audit `proposal.validation_deferred`). Invalid payloads
  still roll back the whole batch, preserving existing transaction guarantees.
- **Trusted metadata and audit:** reserved keys `governance_level`, `policy_version`,
  `decision_reason`, `evidence_refs`, `decision_status`, `proposal_id`, `actor_role`,
  `human_note` and `decision_note` are stripped from caller/LLM metadata and stamped
  only by Runtime. Transitions and audit logs record level, policy version, decision
  reason, evidence refs, trigger and actor; Seed adoption and withdrawal are traceable
  to the originating proposal's id, evidence and actor role. Governance/audit evidence
  refs merge proposal-level refs with payload/provenance IDs (Experience evidence and
  source events; Memory source experiences/events; Knowledge evidence/source memories;
  Seed source experiences/knowledge; Evaluation evidence), deduplicated without
  mutating entity provenance fields. Free-form `evidence_refs` are not DB-validated.
- **Privacy gate:** shared credential detection/redaction rules moved to
  `internal/privacy` and are used by both hooks and proposal creation. Proposal
  payloads, metadata or evidence refs matching credential-like keys or token patterns
  fail with `ErrPrivacyRestricted` before persistence (whole batch rolls back). This is
  a heuristic credential/token gate, not full PII scanning.
- **Human boundaries:** `ApproveProposal`, `RejectProposal` and explicit `AdoptSeed`
  require a human actor. Actor matching is trimmed and case-insensitive; exact machine
  names or names prefixed with `:`/`-`/`_`/`/` from `llm`, `mcp`, `agent`, `runtime`,
  `system`, `assistant`, `bot`, `model`, `codex`, `claude`, `gpt`, `chatgpt`,
  `openai`, `anthropic`, `gemini`, `deepseek`, `copilot`, `llama` and `ai` are rejected with
  `ErrHumanAuthorizationRequired`, and empty actors default to `system` (non-human).
  Runtime may reject/retire L2 Seeds only when database-verified provenance passes;
  L3 Seeds require a human actor. No MCP tool exposes approval, rejection or adoption.
  Actor identity remains caller-asserted locally (no authentication provider).
- **As-built limits:** no content-level Memory deduplication/merge, Knowledge conflict
  or stale status, Seed suspension/downgrade state, background monitoring/sampling
  scheduler, or separate counter-evidence store was added. Existing statuses and
  provenance are reused; historical pending proposals are not auto-approved;
  high-impact detection remains an English keyword/threshold heuristic; privacy gating
  is credential/token-based rather than full PII detection; `evidence_refs` are
  freeform. `docs/GOVERNANCE_REVISION_REPORT.md` records the full test evidence and
  limitations.
