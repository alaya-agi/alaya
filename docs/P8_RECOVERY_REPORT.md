# P8-R — Cognitive Pipeline Recovery Report

**Date:** 2026-12-22  
**Status:** Complete — frozen after verification  
**Scope:** Repair the minimum cognitive accumulation loop exposed by Phase 8 real use  
**Code baseline:** `d6c5e84` (working tree changes described below)  
**Companion evidence:** [`P8_RECOVERY_AUDIT.md`](P8_RECOVERY_AUDIT.md) and [`P8_RECOVERY_E2E_RECORD.md`](P8_RECOVERY_E2E_RECORD.md)

## 1. Conclusion

P8-R closed the minimum verifiable loop using the existing services and governance
policy:

`alaya_get_context` → `alaya_submit_event` → `alaya_submit_experience` →
`alaya_propose_learning` (Memory) → `alaya_propose_learning` (Knowledge) →
Runtime L0/L1 governance → persisted active Memory + supported Knowledge →
`alaya_get_context` in a later task.

The audit established that the creation entry for Memory/Knowledge proposals already
existed and that ALAYA intentionally does **not** auto-convert accepted Experiences
into Memory/Knowledge. An Experience is an evidence source; Memory and Knowledge are
explicitly extracted, proposed and governed cognitive objects. The recovery fixed the
ID contract, task/provider association, and diagnostic visibility instead of adding a
new learning worker, new cognitive status, storage layer, or governance rules.

No Seed was forced or manually manufactured in the recovery run.

### 1.1 Validation boundaries

- **Host versus model:** the real workflow used Claude Code `2.1.353` as the Host and
  `opencode-go/deepseek-v4.1-flash` as the driving model. This validates Claude Code
  Host integration and a DeepSeek-driven real workflow; it does not establish the
  cognitive performance of a Claude model.
- **Loop versus cognitive quality:** P8-R proves that cognitive objects can be created,
  governed, persisted and retrieved across tasks. It does not prove long-term Memory
  reliability, correct Knowledge transfer across varied tasks, effective Seed
  formation, or measurable improvement in Agent task performance. Those remain
  longitudinal validation questions.

## 2. Confirmed root causes and fixes

### 2.1 `alaya_submit_experience` silently converted `evidence_refs` into `source_event_ids`

**Root cause:** `internal/integration/mcp/tools.go` copied free-form `evidence_refs`
into `source_event_ids` when the latter was omitted. That hid the Event-ID requirement
and allowed an arbitrary evidence string to masquerade as an Event ID.

**Fix:**

- Removed the fallback completely.
- Made `source_event_ids` a required MCP input (`internal/integration/mcp/types.go`
  and the generated tool schema).
- `evidence_refs` remains free-form evidence only.
- Empty or whitespace-only source lists return an explicit error that names the
  expected `Event ID` type and explicitly says `evidence_refs` are not converted and
  `Task IDs` are not Event IDs.
- Updated the tool description to state that `alaya_submit_experience` does not accept
  `agent_id`; `agent_id` belongs to `alaya_submit_event`.

### 2.2 ID-type errors were deferred without actionable diagnostics

**Root cause:** `validateReferences` in `internal/application/cognitive/service.go`
reported generic messages such as `references missing experience "<id>"`. Deferred
proposals were returned by MCP with only `status: pending`, hiding the reason from the
Agent.

**Fix:**

- Kept the existing missing-provenance behavior: the proposal stays `pending` and is
  never applied as an entity.
- Added explicit hints to validation errors, for example:
  - `source_event_ids` expects an **Event ID** from `alaya_submit_event`; Task IDs,
    Experience IDs and `evidence_refs` are not Event IDs.
  - `source_experience_ids` expects an **Experience ID** from an accepted
    `alaya_submit_experience`; Event IDs and Task IDs are not Experience IDs.
  - `source_memory_ids` expects a **Memory ID** from an accepted Memory proposal.
- Extended `proposalView` with:
  - `decision_status` (`auto_applied`, `deferred`, `human_approved`, `human_rejected`)
  - `decision_reason`
  - `governance_level` (`L0`–`L3`)

### 2.3 MCP and Hook provider identities conflicted

**Root cause:** hooks registered agents under provider `claude-code` or `codex`, while
the MCP server always emitted source provider `mcp`. Reusing the hook agent ID in
`alaya_submit_event` therefore raised `lifecycle.ErrAgentConflict`.

**Fix:**

- Added `Deps.SourceProvider` to `internal/integration/mcp` (default remains `mcp`).
- Added `alaya serve --provider PROVIDER`.
- With `--provider claude-code` (or `codex`), MCP events carry the matching provider
  while retaining adapter `alaya-mcp`, allowing hooks and MCP to share agent
  `claude-code` / `codex`.
- Updated the tool description and Skill to require matching `agent_id` values.

### 2.4 Hook-inferred tasks and MCP Task IDs were not associated

**Root cause:** hooks inferred a UUID task from lifecycle events, while MCP calls used
a manifest/Agent-supplied `task_id`. The two rows were unrelated, so Experience and
Proposal calls could fail on a missing task even when the Agent supplied the task ID
it intended to use.

**Fix:**

- `alaya hook claude|codex` accepts `--task-id ID`.
- `ALAYA_TASK_ID` is also supported as an invocation-level fallback.
- Hook input may supply the reserved `alaya_task_id` field.
- For hooks whose provider schema does not define its own task ID, generic `task_id`
  is accepted as an explicit ALAYA Task ID.
- Claude's `TaskCreated` / `TaskCompleted` provider `task_id` remains
  `provider_task_id` and is not confused with an ALAYA Task ID.
- Event metadata records `alaya.task.id_source` (`hook_option` or `hook_input`).
- New task rows record `alaya.task.origin` (`explicit`, `correlation` or `inferred`)
  and copy `alaya.task.id_source` when present.
- Documentation now tells hook users to pass the same Task ID as their MCP/Skill
  workflow.

### 2.5 Documentation and Skill ambiguity

Updated:

- `skills/alaya/SKILL.md`
- MCP tool descriptions and input schema descriptions
- `README.md`
- `docs/PHASE5_DESIGN.md`
- `docs/PHASE6_DESIGN.md`
- `docs/PHASE8_USAGE_GUIDE.md`

The Skill now defines the five ID types in one table and gives an explicit sequence:
obtain Event ID → submit Experience with explicit `source_event_ids` → use the accepted
Experience ID in Memory provenance → use accepted Memory IDs in Knowledge provenance.
It also states that a deferred/pending proposal ID is not yet an entity ID.

## 3. What did not change

- No automatic Experience → Memory/Knowledge induction was added.
- No background learning worker, scheduler or new service was added.
- No new Memory/Knowledge/Seed lifecycle status was added.
- No SQLite table, migration or storage abstraction was changed.
- L0–L3 governance, provenance validation, privacy checks, status filters and
  human-review boundaries were not relaxed.
- Phase 8 experiments were not re-run.

## 4. Context retrieval audit (R4)

No retrieval-layer defect was found in the Phase 8 state or current code:

- Context projection searches active Memories and supported/validated Knowledge (or
  validated only when `governance.require_knowledge_review=true`).
- Candidate/unsupported Knowledge, non-active Memories and non-active Seeds remain
  excluded.
- The Phase 8 pilot had no accepted Memory/Knowledge/active Seed, so empty Context was
  correct rather than a filter bug.
- The one Phase 8 Memory proposal was deferred because an Event ID was supplied where
  an Experience ID was required; it was never an accepted object.

New regression tests prove both directions:

- Accepted Memory and supported Knowledge are returned in a later task's Context with
  their Experience/Event/Memory provenance.
- Candidate (provisional) Knowledge is not projected into trusted Context.

No code change was made to the retrieval filters or default limits.

## 5. Verification matrix

| Recovery test | Coverage | Result |
| --- | --- | --- |
| Event → Experience | `TestMCPCognitiveRecoveryLoop`, `TestMCPReturnedProposalIDsAreReusableAsEntityIDs`, real Claude run | Pass |
| Experience → Proposal | `TestMCPCognitiveRecoveryLoop`, `TestMCPReturnedProposalIDsAreReusableAsEntityIDs`, real Claude run | Pass |
| Wrong source ID | `TestMCPWrongSourceIDsAreDeferredWithTypedReasons`, `TestWrongIDTypesStayPendingWithTypedValidationErrors` | Pass; proposal stays pending, entity is not created, typed `decision_reason` is returned |
| Proposal → Adoption | `TestMCPCognitiveRecoveryLoop`, existing Phase 7 integration tests | Pass; L0 Experience/Memory auto-applied, L1 Knowledge accepted as `supported` |
| Adoption → Context | `TestMCPCognitiveRecoveryLoop`, `TestPhase7...`, real Claude follow-up | Pass; Memory and Knowledge returned with provenance |
| Provisional → Context | `TestMCPProvisionalKnowledgeIsNotProjected` | Pass; candidate Knowledge excluded |
| Agent did not call ALAYA | Existing Phase 8 runner artifacts: `tool_call_counts`, `alaya_tool_event_count`, `alaya_tool_events.json` | Detectable; no success is inferred when `alaya_tool_event_count=0` (for example `build/phase8/pilot/runs/P8-T23/B/result.json`) |
| Provider alignment | `TestMCPProviderMatchesHookAgent`, CLI `--provider` stdio test | Pass |
| Hook Task ID association | `TestExplicitTaskID`, Claude/Codex adapter tests, `TestHookExplicitTaskIDAssociation` | Pass; flag, env and input paths verified |
| Explicit `source_event_ids` contract | MCP schema/error tests and `TestSubmitExperienceTool` | Pass; evidence-only input rejected, no implicit conversion |

## 6. Commands and results

All commands were run from the repository root on Windows:

```text
go test ./... -count=1          -> PASS
go test -race ./... -count=1    -> PASS
go vet ./...                    -> PASS
go build -o build/p8r/alaya.exe ./cmd/alaya -> PASS
```

### Real Claude Code verification

- Claude Code `2.1.353`, model `opencode-go/deepseek-v4.1-flash`.
- Real task: fixed a failing `CountWords` whitespace test in an isolated Go repo;
  `go test ./...` passed after the fix.
- The real run called `alaya_get_context`, `alaya_submit_event`,
  `alaya_submit_experience`, and `alaya_propose_learning`; the persisted chain was
  Memory `active` + Knowledge `supported`, and a second real task retrieved both via
  `alaya_get_context`.
- Full IDs, statuses, provenance, audit entries and Context output are recorded in
  [`P8_RECOVERY_E2E_RECORD.md`](P8_RECOVERY_E2E_RECORD.md).

## 7. Remaining limitations

- Experience → Memory/Knowledge remains an explicit Agent action by design. The
  recovery proves the existing entry works; it does not introduce automatic induction.
- If hook users omit `--task-id`, `ALAYA_TASK_ID`, and `alaya_task_id`, hooks still
  create an inferred task row separate from later MCP `task_id` values. The supported
  fix is to pass the explicit Task ID consistently.
- L3 proposals still require human review, and Seed adoption still follows existing
  candidate → validated → active rules. P8-R does not claim a Seed exists in the
  recovery run.
- Codex real-authentication execution and Linux/macOS runtime verification remain
  outside P8-R; their existing status is unchanged.
- Proposal omission of the required `source_event_ids` field is rejected by MCP schema
  validation before the handler; empty lists and wrong ID values receive the explicit
  Event-ID/type diagnostics described above.

## 8. Deliverables

1. [`docs/P8_RECOVERY_AUDIT.md`](P8_RECOVERY_AUDIT.md) — R1 code/test audit.
2. [`docs/P8_RECOVERY_REPORT.md`](P8_RECOVERY_REPORT.md) — this report.
3. [`docs/P8_RECOVERY_E2E_RECORD.md`](P8_RECOVERY_E2E_RECORD.md) — real run record.
4. Code fixes in MCP, CLI, hooks/adapters, lifecycle correlation and cognitive
   reference diagnostics.
5. Unit/integration tests in `internal/integration/mcp/p8_recovery_test.go`,
   `internal/application/cognitive/p8_recovery_test.go`, and the existing MCP, hook,
   adapter and CLI test suites.
6. Updated `skills/alaya/SKILL.md`, README, Phase 5/6 design notes and Phase 8 usage
   guide.
