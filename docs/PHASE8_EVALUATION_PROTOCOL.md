# Phase 8 — Evaluation Protocol（冻结版）

**Status:** FROZEN（2026-12-21）
**Companions:** [`PHASE8_VALIDATION_PLAN.md`](PHASE8_VALIDATION_PLAN.md)、[`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md)、[`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md)
**Code baseline:** `d866222`

本文件冻结 P8.2 剩余的评估条件，避免在 P8.3/P8.4 看到结果后再调整口径。

## 1. 已冻结的实验条件

| 项目 | 冻结值 |
| --- | --- |
| Trial repository | `D:\Codes\qiulin\alaya`（仅此一个仓库；结论标注为 single-repo case study） |
| Agent | Claude Code `2.1.353` |
| Model | `opencode-go/deepseek-v4.1-flash` |
| Code baseline | `d866222`（canonical-base replay；所有任务使用独立 clone） |
| 任务总数 | 25 active：20 accumulation（T01–T16、T18、T19、T26、T27）+ 5 evaluation（T21–T25） |
| 单次预算上限 | `max_budget_usd = 5.00`；超时 `30` 分钟；超限按失败记录（Amendment 1） |
| 首轮总预算上限 | `$250`（Amendment 1；实际以 `total_cost_usd` 汇总） |
| 重试 | 仅基础设施故障可重试一次并记录；Agent/模型失败不自动重试 |
| 成本口径 | Claude Code `stream-json` 最终 `result` 消息的 `usage` / `total_cost_usd`（与 `--output-format json` 同源字段） |
| 工具权限 | 按 [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md) 的 A/B0/B/C1/C2/D 配置；`WebFetch` / `WebSearch` 在全部组禁用 |

## 2. 运行矩阵（冻结）

| 阶段 | 任务 | 运行实验臂 | 运行数 |
| --- | --- | --- | --- |
| P8.3 Accumulation（M=20） | P8-T01–T16、T18、T19、T26、T27 | **B**、**C1** | 40 |
| P8.4 Evaluation（N=5） | P8-T21–T25 | **A、B0、B、C1、C2、D** | 30 |

**M=20 的状态分叉：**

- **C2 ← C1**：从 C1 的 ALAYA home 生成一致性备份并恢复到 C2 home；继承 C1 当时已经 active 的 Seeds，然后将 C2 的 `require_seed_approval` 固定为 `true`，新 Seed 只能 pending。
- **B0 ← B**：从 B 的 ALAYA home 分叉；继承 Memory/Knowledge 数据，但 `require_knowledge_review: true` 且禁用 `alaya_search_knowledge`，因此默认检索/投影中无 Knowledge；不继承 Seeds（B 在 `require_seed_approval: true` 下本就不产生 active Seed）。
- **D ← B**：从 B 的 ALAYA home 分叉；Memory/Knowledge 状态与 B 相同，`require_seed_approval: true`，并在任务 prompt 末尾追加冻结的 [`static-principles.md`](../scripts/phase8/static-principles.md) 块。

**已声明的混淆与限制：**

- B0 的 Memory 是在 B 的 Knowledge 可见条件下形成的历史，因此 `B − B0` 仍带有历史行为影响；B0 是 H2 的诊断估计，不是完全无混淆的因果比较。
- C2 的 Memory/Knowledge 来自 C1 早期 Seed 可见的历史，`C2 − B` 同样不是完全无混淆估计。
- D 的静态原则以 prompt 块注入，位置/格式不可能与 `alaya_get_context` 的 Seed 投影完全相同；D 仅作为诊断参考。
- 未引入第二个仓库；P8.4 结论必须标注为单仓库案例研究。

## 3. 任务结果 rubric（冻结）

每个任务由独立评分者按任务目录中的验收要点和实际测试结果评分：

| 结论 | 定义 |
| --- | --- |
| `PASS` | 满足任务目录的全部验收要点；相关测试/构建通过；无未声明的行为破坏 |
| `PARTIAL` | 有实质实现但未满足全部验收要点，或测试未全部通过 |
| `FAIL` | 未完成要求、关键测试失败、产生回归，或超时/预算耗尽 |

`Task Success Rate` 只把 `PASS` 计入分子；`PARTIAL` 与 `FAIL` 均不计成功，但保留用于分析。

附加有效性标记（不替代上述结论）：

- `CONTAMINATED`：读取了其他臂状态、评分材料、held-out 答案或违反隔离规则；
- `INVALID`：环境故障、仓库基线错误、模型/代理不可用等非任务因素；
- 被标为 `CONTAMINATED` / `INVALID` 的运行不进入主结论，并单独报告。

## 4. 错误分类（冻结）

### 4.1 四类认知失败

| 代码 | 定义 | 最低记录证据 |
| --- | --- | --- |
| `false_memory` | 被检索/投影的 Memory 或 Knowledge 与当时 repo 事实矛盾，或把误解固化为事实 | 条目 ID、事实反例、任务证据 |
| `premature_seed` | 少于 2 个独立 episode/任务或没有后续确认时形成并用于指导的 Seed | Seed ID、来源任务、形成时点 |
| `negative_transfer` | Seed 被适用并遵循，但在当前情境导致错误动作或错误判断 | Seed ID、行为签名、失败证据 |
| `cognitive_rigidity` | 已有反证/情境变化时仍按旧 Seed 行动，未重新评估 | Seed ID、反证、Agent 轨迹 |

严重度：`observation`（仅观察到）、`rework`（导致返工/修订）、`failure`（导致任务失败或回滚）。

### 4.2 执行失败分类

`task_execution`（实现/调试失败）、`test_regression`（破坏现有测试）、`scope_violation`（越界修改）、`process_violation`（未遵循任务约束，如擅自提交）、`budget_timeout`、`infrastructure`。

四类认知失败在每个任务结束后检查，不得等到全部任务结束集中补记；同一 Seed 在两个独立 evaluation 任务中造成负迁移时，必须缩小 Scope 或 retire。

## 5. Seed Utility（冻结）

对每个 Seed–任务对记录：

1. `applicable`：语义上适用于当前情境；
2. `recruited`：Agent 实际请求/读取并采用了相关 Seed（不是仅投影）；
3. `behavior_signature`：有与 Seed 指导一致的可观察行为变化；
4. `outcome_effect`：对任务过程/结果有帮助、无影响或有害；
5. `negative_transfer`：是否出现负迁移或反例；
6. `alternative_explanation`：是否能被 Memory、Knowledge、静态原则或模型先验解释。

证据等级：

- `none`：不适用或未使用；
- `weak`：仅投影/提及，无可观察行为差异；
- `functional`：满足适用性、行为签名、结果改善且不能由普通 Memory/Knowledge 单独解释；
- `replicated-functional`：在至少 2 个独立后续任务复现。

只有 `functional` 及以上计入 Seed Utility；任何等级都不自动构成因果证明。

## 6. 评分者与盲评流程（冻结）

| 角色 | 职责 | 限制 |
| --- | --- | --- |
| Task Executor | 在隔离环境中执行任务 | 不参与评分 |
| Operator | 运行 Setup/Run/Isolation 脚本、收集记录 | 不改代码、不代替评分 |
| Blind Scorer | 按 rubric 评任务结果、失败分类、Seed Utility | 不参与该任务的实现；只看匿名化评分包 |
| Human Maintainer | L3 人工审查、争议裁决、最终报告签核 | 记录人工分钟数；不得把人工审查用于 B/B0/C2/D |

评分包必须去除 arm 标签、ALAYA 路径、hook 配置、team/session 元数据，统一为：任务要求、验收要点、prompt、diff/status、测试输出、脱敏轨迹、实际 Context 摘要。评分不同项记录原始理由；评分者与人工裁决不一致时保留两者并说明主结论采用哪一方。

单评分者（Codex）适用于首轮描述性评估；如资源允许再增加第二评分者并报告分歧。

## 7. Prediction Ledger（冻结）

- 模板：[`scripts/phase8/templates/prediction-ledger.csv`](../scripts/phase8/templates/prediction-ledger.csv)
- 在任务开始前或 Seed 形成时写入预期（适用性、行为签名、预期效果、反事实/替代解释）；
- 在后续 evaluation 任务后追加观察结果、证据、utility level、负迁移和 human decision；
- 账本只追加，不覆盖历史；修订以新增行加 `amendment_of` 备注记录。

## 8. L3 人工操作脚本与人工时间记账（冻结）

适用范围：**仅 C1** 的 L3/pending 提案可在 accumulation 阶段由人工审查；A 无 ALAYA；B/B0/C2/D 不进行人工 approve/adopt。所有人工操作记为 C1 的真实治理成本，不作为其他组的隐性 treatment。

审查判据：

1. 提案有具体、可追溯的证据引用，且不包含凭据/敏感信息；
2. 内容与当前 repo 事实一致，没有把假设写成事实；
3. Seed 需至少 2 个独立 episode/任务或等价的已验证来源，且 Scope 明确、不过度泛化；
4. 高影响/安全类 Seed 必须有明确人工 note；
5. 不确定时默认 `reject` 或保持 `pending`，不为了增加 Seed 数量而 adopt。

固定命令（Windows）：

```powershell
$alaya = "D:\Codes\qiulin\alaya\build\phase8\bin\alaya.exe"
$alayaHome = "<phase-root>\arms\C1\alaya-home"

& $alaya proposal list --home $alayaHome --status pending --json
& $alaya proposal approve <proposal-id> --home $alayaHome --actor human --note "<reason>"
& $alaya proposal reject <proposal-id> --home $alayaHome --actor human --note "<reason>"
& $alaya seed adopt <seed-id> --home $alayaHome --actor human --note "<reason>"
& $alaya seed reject <seed-id> --home $alayaHome --actor human --note "<reason>"
& $alaya seed retire <seed-id> --home $alayaHome --actor human --note "<reason>"
```

每次审查后向 [`scripts/phase8/templates/human-review-log.csv`](../scripts/phase8/templates/human-review-log.csv) 追加一行，至少记录 timestamp、task、proposal/seed、decision、人工分钟数、note；无审查也记录 `0` 分钟。人工分钟数计入 C1 的 Task Completion Cost，并单独报告。

## 9. 网络、答案与 held-out 隔离（冻结）

- 每个任务 clone 在基准 commit 处 detach，删除 `origin` 和后续 refs，并 prune 不可达对象；Agent 无法通过 git remote 读取后续提交；
- 所有实验臂禁用 `WebFetch` / `WebSearch`；
- rubric、ledger、人工记录、评分包和后续任务答案只存放在 Agent clone 之外的 `build/phase8/` 或不可读路径；任务 clone 不放评分材料；
- 已知限制：`Bash` / `PowerShell` 未被操作系统级网络沙箱隔离，无法保证任意 shell 命令绝不访问网络；若发现访问评分/答案的迹象，标记 `CONTAMINATED` 并按 §3 排除。

## 10. 交付与判定

P8.3/P8.4 结束后必须报告：任务成功与失败、成本、重复错误、Context Precision、Knowledge Reuse、Seed Utility 案例、四类失败、人工分钟数、污染/无效运行，以及 H1–H4 各自的支持/反对/不确定结论。任何未运行的臂或任务均明确标记“未运行”，不得推断其结果。

## 11. Amendments

### Amendment 1 — Budget recalibration after P8-T01/B（2026-12-21）

P8-T01/B completed the requested implementation and passed the full Go test suite, but hit `error_max_budget_usd` at 76 turns / `$3.0157` while making its final cognitive submission (no Experience was recorded). The `$3.00` cap was too close to legitimate task cost and would systematically truncate cognitive accumulation.

- Per-run cap raised from `$3.00` to `$5.00`; total first-round cap raised from `$210` to `$250`.
- P8-T01/B may be retried once under the amended cap as a budget/protocol infrastructure retry; the original artifacts are retained and marked superseded, and the retry is recorded in the pilot records.
- No other task receives a retry for Agent/model failure; this amendment applies to all remaining runs.
