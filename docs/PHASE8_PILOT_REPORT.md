# ALAYA Phase 8 — Real-world Cognitive Validation Report

**Date:** 2026-12-22  
**Scope completed:** P8.3 accumulation (M=20) + P8.4 evaluation (N=5)  
**Remaining phase:** P8.5 integration/portability validation (open, non-blocking for P8.3/P8.4)  
**Repository:** `D:\Codes\qiulin\alaya` (single-repo case study)  
**Code baseline:** `d866222` (canonical-base replay for every task clone)  
**Agent/model:** Claude Code `2.1.353`, `opencode-go/deepseek-v4.1-flash`  
**Protocol:** [`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md) (frozen; Amendment 1 applied)

## 1. Executive conclusion

P8.3 and P8.4 completed the full frozen matrix: 40 accumulation runs (B and C1 over 20 tasks) and 30 evaluation runs (A, B0, B, C1, C2, D over 5 tasks). Every scheduled run produced a result, and no infrastructure-invalid or contaminated run was identified.

The experiments do **not** yet validate H1–H4. The decisive finding is that the cognitive treatment never materialized:

- 0 Memory entities were accepted in every arm.
- 0 Knowledge entities were created in every arm.
- 0 Seeds were created or activated in every arm.
- All 55 captured ALAYA-arm context responses (from 65 ALAYA-arm runs) contained no projected Memory, Knowledge, or Seed items.

Consequently, the `alaya_get_context` path stayed empty and the comparisons A/B0/B/C1/C2/D could not exercise Memory, Knowledge, Seed guidance, or Seed evolution. The current evidence says that **task execution works, but cognitive accumulation and recruitment did not reach the point where Seed Dynamics can be judged**. The next priority is therefore not expanding Seed Dynamics; it is fixing the Experience → Memory/Knowledge → Seed formation gap and rerunning a focused accumulation stage.

## 2. Execution summary

### 2.1 Matrix completion

| Stage | Tasks | Arms | Scheduled runs | Completed | PASS | FAIL |
| --- | --- | --- | ---: | ---: | ---: | ---: |
| P8.3 Accumulation (M=20) | T01–T16, T18, T19, T26, T27 | B, C1 | 40 | 40 | 26 | 14 |
| P8.4 Evaluation (N=5) | T21–T25 | A, B0, B, C1, C2, D | 30 | 30 | 30 | 0 |
| **Total** |  |  | **70** | **70** | **56** | **14** |

T17 and T20 remained deferred by the frozen catalog. The P8-T01/B original run is retained as a superseded budget retry and is the 71st recorded attempt.

### 2.2 Cost and effort

| Stage / arm | Runs | PASS | FAIL | Total cost (USD) | Avg cost | Turns | Wall seconds |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Accumulation B | 20 | 13 | 7 | 68.6275 | 3.4314 | 1389 | 6834.1 |
| Accumulation C1 | 20 | 13 | 7 | 66.3026 | 3.3151 | 1323 | 6367.1 |
| Evaluation A | 5 | 5 | 0 | 9.9515 | 1.9903 | 253 | 1018.8 |
| Evaluation B0 | 5 | 5 | 0 | 11.4164 | 2.2833 | 291 | 1166.1 |
| Evaluation B | 5 | 5 | 0 | 10.0289 | 2.0058 | 243 | 911.9 |
| Evaluation C1 | 5 | 5 | 0 | 10.9473 | 2.1895 | 229 | 1148.2 |
| Evaluation C2 | 5 | 5 | 0 | 12.8712 | 2.5742 | 294 | 1184.0 |
| Evaluation D | 5 | 5 | 0 | 8.8679 | 1.7736 | 231 | 957.1 |

- Scheduled-run cost: **$199.0133**.
- Including the superseded P8-T01/B attempt ($3.0157): **$202.0290**, within the amended first-round cap of $250.
- Scheduled wall time: **19,587.4 seconds** (about 5.44 hours of sequential agent execution).
- C1 human review cost: **0 minutes**; no pending L3 proposal required human action.

## 3. Task outcomes

### 3.1 Accumulation

Both B and C1 completed 13 of 20 accumulation tasks as `PASS` (65%). All 14 failures were `error_max_budget_usd`:

- 5 of the 14 failed runs also had a failing full test suite:
  - B: T02 (migration/schema fixture conflicts), T10 (two task-binding tests);
  - C1: T02 (schema/migration conflicts), T03 (Knowledge conflict ordering), T04 (schema fixtures plus proposal-acceptance regression).
- The other 9 failed runs had a green `go test ./... -count=1` but hit the $5 cap before the final response and/or cognitive submission.
- P8-T07/B reported $5.909968 despite the `$5` request; this is recorded as observed rather than adjusted after the fact.

Failed accumulation tasks were symmetric across arms: T02, T03, T04, T07, T10, T15, and T16 failed in both B and C1.

### 3.2 Evaluation

All six arms passed all five held-out tasks (21–25):

| Comparison | Cost delta | Turn delta | Wall delta | Observed outcome |
| --- | ---: | ---: | ---: | --- |
| B − A | +$0.08 | −10 | −106.9s | No meaningful task outcome difference |
| B0 − A | +$1.46 | +38 | +147.3s | Descriptively worse, but no Memory was injected |
| C1 − B | +$0.92 | −14 | +236.3s | Mixed, with no Seed/Knowledge treatment active |
| C2 − B | +$2.84 | +51 | +272.1s | Descriptively worse; C2 inherited no Seed |
| D − B | −$1.16 | −12 | +45.2s | D was cheapest, but static principles are not a Seed test |

Because every task passed and no historical items were projected, the evaluation has a ceiling effect and cannot discriminate the hypotheses. D's lower cost is only a weak descriptive signal for the static-principles prompt block, not evidence for Seed value.

## 4. Cognitive state at completion

| Arm | Accepted Experiences | Accepted Memory | Pending Memory | Knowledge | Seeds | Activations | Evaluations |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| B0 (fork of B) | 16 | 0 | 1 | 0 | 0 | 0 | 0 |
| B | 15 | 0 | 1 | 0 | 0 | 0 | 0 |
| C1 | 14 | 0 | 0 | 0 | 0 | 0 | 0 |
| C2 (fork of C1) | 15 | 0 | 0 | 0 | 0 | 0 | 0 |
| D (fork of B) | 16 | 0 | 1 | 0 | 0 | 0 | 0 |

Notes:

- The single pending Memory is B's P8-T09 proposal `346e98ed-d02d-473d-aecc-38ccc4db7f00`. It was deferred because `source_experience_ids` contained the related event ID instead of the accepted Experience ID. B0 and D inherited it.
- The C1/C2 evaluation runs produced only Experience proposals when they produced any cognitive state; C2 inherited C1's state but no Seed existed to freeze.
- `prediction-ledger.csv` has no Seed rows, which is consistent with zero Seeds.
- All 55 captured ALAYA-arm context responses were empty. Ten of the 65 ALAYA-arm runs had zero `alaya_get_context` calls; nine ALAYA-arm runs made no ALAYA tool call at all.

## 5. Six frozen metrics

| Metric | Result | Interpretation |
| --- | --- | --- |
| Task Success Rate | Accumulation B/C1: 13/20 (65%); Evaluation: all arms 5/5 | Evaluation is at ceiling; accumulation failures are dominated by the budget cap |
| Task Completion Cost | $202.029 total; $199.0133 scheduled | Within cap, but 14 accumulation runs hit the cap and 7 required migration-heavy cleanup |
| Repeated Error Rate | Not estimable as a cognitive metric; 35% accumulation runs per arm repeated budget exhaustion | Migration/schema fixture conflicts recurred in T02–T04; evidence/task-ID confusion was observed in T06 and T09, and task binding was targeted by T10/T18. These are execution/protocol recurrences, not historical-cognition reuse |
| Context Precision | Not estimable | Zero historical items were injected; there was neither useful projection nor a false projection |
| Knowledge Reuse | 0 observable events | Zero Knowledge entities existed |
| Seed Utility | No Seed–task cases | Zero Seeds and zero activations; no `none/weak/functional` case could be scored |

## 6. Hypothesis verdicts

| Hypothesis | Planned comparison | Verdict | Reason |
| --- | --- | --- | --- |
| H1 — Memory Value | B0 − A | **Indeterminate** | No accepted Memory existed; every B0 context was empty |
| H2 — Knowledge Value | B − B0 | **Indeterminate** | No Knowledge existed in B or B0 |
| H3 — Seed Value | C2 − B | **Indeterminate** | No Seed existed; C2 inherited only Experiences |
| H4 — Evolution Value | C1 − C2 | **Indeterminate** | No Seed was formed, activated, or evolved |

These are not negative results against ALAYA's value; they are **unexercised hypotheses**. No causal conclusion should be drawn from the evaluation deltas.

## 7. Cognitive and execution failure review

### 7.1 Four cognitive failure classes

- **False Memory:** 0 observed. One preventive governance signal occurred: the B P8-T09 Memory proposal was deferred because its Experience provenance ID was invalid.
- **Premature Seed:** 0 observed; no Seed was proposed.
- **Negative Transfer:** 0 observed; no active Seed could provide guidance.
- **Cognitive Rigidity:** 0 observed; no active Seed was available to override or persist against counter-evidence.

### 7.2 Execution failures

- `budget_timeout`: 14 accumulation runs (7 B, 7 C1), all `error_max_budget_usd`.
- `test_regression` / incomplete test work: 5 of those runs (B: T02, T10; C1: T02, T03, T04).
- Green tests but incomplete close-out: 9 runs.
- `infrastructure`: 0 invalid runs identified.
- `contamination`: 0 observed.

## 8. Blockers

### B1 — Cognitive induction gap (critical)

The execution loop captures hooks and can accept Experiences, but the agents did not turn them into accepted Memory, Knowledge, or Seeds. Therefore `alaya_get_context` had nothing to project and H1–H4 could not be tested. This is the primary blocker for any conclusion about Seed Dynamics.

Likely contributors to investigate in the next pass:

- `skills/alaya/SKILL.md` does not give the model sufficiently concrete triggers for proposing Memory, Knowledge, or Seed from task evidence.
- The frozen baseline predates the P8-T18 guidance improvements; provenance/task-ID ambiguity still encourages missed or deferred proposals.
- The task prompts and model behavior produce mostly one-shot Experience submissions, not reflective consolidation.

### B2 — Workflow adherence gap (high)

Nine of the 65 ALAYA-arm scheduled runs made no ALAYA tool call at all, and other runs called context/submit_event without completing an Experience. A treatment arm that does not invoke the cognitive tools cannot measure the treatment. This needs better Skill/prompt enforcement, clearer tool triggers, and explicit run-level adherence checks before the next accumulation round.

### B3 — Task/evidence ID contract in the baseline (high)

The hook-inferred task row and the MCP `task_id` remain different; the P8-T18 fix exists only in task clones, not in baseline `d866222`. Recurring symptoms:

- P8-T06/B supplied `source_event_ids: ["P8-T06"]` instead of an event UUID and failed with a missing-task error.
- P8-T09/B used an event ID as an Experience ID, leaving a pending Memory.
- Several runs show `hook_task_id != mcp_task_id`.

Before rerunning accumulation, the baseline must incorporate or re-freeze the provenance/task-binding contract.

### B4 — Budget/task fit (moderate)

14 of 40 accumulation runs (35%) exhausted the `$5` cap, including high-difficulty migration tasks and several runs with green suites that never reached final submission. The cap should either be raised via a new recorded amendment or the migration-heavy tasks should be split/re-scoped. Silent retries would violate the frozen protocol.

### B5 — Evaluation discriminative power (high)

T21–T25 are all low-difficulty and all six arms passed 5/5. Even after fixing induction, these five tasks are unlikely to separate Memory/Knowledge/Seed effects. The next evaluation set should include tasks where prior design decisions, failure lessons, or Seed scope actually change implementation choices.

### B6 — Scoring rigor (process limitation)

This report is a single-operator descriptive synthesis from run artifacts. A separate anonymized blind-scoring package and second scorer were not produced. The numbers are suitable for diagnosis and rerun planning, not for strong causal claims.

### P8.5 — Integration/portability validation (open, non-blocking)

Codex real-authentication workflow and Linux/macOS runtime validation remain unrun. This does not block the P8.3/P8.4 findings above, but must remain open in the Phase 8 status.

## 9. Recommended next step

Do not treat this run as evidence for or against Seed Dynamics. The next iteration should be a narrowly scoped **induction repair and re-accumulation**:

1. Re-freeze a new code baseline that includes the P8-T18 provenance/task-ID fixes and any required hook/MCP contract changes.
2. Make the ALAYA Skill and task prompt enforce `get_context` before work and evidence-backed `propose_learning` after work, with explicit Memory/Knowledge/Seed triggers and examples.
3. Instrument and report per-run adherence: context called, Experience proposed/accepted, Memory/Knowledge/Seed proposals and reasons for deferral.
4. Require the accumulation phase to produce at least one accepted Memory and one accepted Knowledge (and, if Seed Dynamics is to be tested, at least one Seed with a documented scope) before running H3/H4 evaluation.
5. Record a budget amendment or split migration-heavy tasks so budget exhaustion does not dominate the signal.
6. Replace or supplement T21–T25 with discriminative tasks and add an anonymized blind-scoring pass.

## 10. Evidence artifacts

Raw run artifacts are gitignored under `build/phase8/pilot/`:

- `build/phase8/pilot/records/task-results.csv` — all 71 attempt records (70 scheduled + 1 superseded).
- `build/phase8/pilot/records/task-observations.md` — per-task outcomes, context observations, and interactions.
- `build/phase8/pilot/records/human-review-log.csv` — C1 review log; total 0 minutes.
- `build/phase8/pilot/records/prediction-ledger.csv` — empty because no Seed was formed.
- `build/phase8/pilot/records/arm-summary.csv` — machine-readable arm/stage summary.
- `build/phase8/pilot/arms/<Arm>/alaya-home/` — persistent cognitive states and fork snapshots.
- `build/phase8/pilot/runs/<TaskId>/<Arm>/` — per-run repos, prompts, diffs, test output, result JSON, and context snapshots.
