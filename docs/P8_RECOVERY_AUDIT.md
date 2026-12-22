# P8-R — Cognitive Pipeline Recovery Audit

**Date:** 2026-12-22  
**Scope:** R1 audit of the existing Event → Experience → Proposal → Governance → Context path  
**Code baseline:** `d6c5e84`  
**Evidence:** current Go code, existing tests, and the Phase 8 records under `build/phase8/pilot/records/`
**Implementation status:** R2–R5 completed; see [`P8_RECOVERY_REPORT.md`](P8_RECOVERY_REPORT.md) and [`P8_RECOVERY_E2E_RECORD.md`](P8_RECOVERY_E2E_RECORD.md).

## 1. Audit conclusion

The minimal cognitive entry point **already exists**:

`Event → Experience → (Agent explicitly calls)` `alaya_propose_learning` `→ Memory/Knowledge proposal → Runtime governance → persisted entity → alaya_get_context`.

ALAYA does **not** automatically derive a Memory, Knowledge, or Seed from an accepted Experience. The derivation step is an explicit Agent action through `alaya_propose_learning`. This is consistent with the domain boundary that an Event does not automatically become an Experience and an Experience does not automatically become Memory/Knowledge.

Therefore P8-R does not need a new background learning worker or an automatic induction pipeline. The confirmed gaps are instead:

1. The ID and provenance contract is ambiguous and one path silently converts `evidence_refs` into `source_event_ids`.
2. Hook-inferred tasks and MCP explicit task IDs are not associated in the baseline.
3. MCP events use source provider `mcp`, while hook events use `claude-code`/`codex`; reusing the hook agent ID from MCP causes an agent-provider conflict.
4. Deferred proposals do not return their decision reason in the MCP response, making ID mistakes hard to diagnose.
5. The Skill describes the learning loop but does not give an unambiguous ID contract and required ordering.

The existing retrieval layer is not the cause of the empty Phase 8 contexts: no Memory, Knowledge, or Seed was accepted in the first place.

## 2. Actual call path

### 2.1 Event creation and Task association

**Automatic path (hooks):**

1. `alaya hook claude` / `alaya hook codex` reads one provider hook JSON object.
2. The provider adapter (`internal/integration/claude` or `codex`) normalizes it into `event.LifecycleEvent`.
3. `internal/cli/hook.go` calls `lifecycle.IngestionService.Ingest`.
4. `Ingest` assigns an Event ID when the provider did not provide one, validates/normalizes the event, and runs `correlate`.
5. `correlate` materializes the Agent, Session and Task rows, applies correlation rules and inserts the Event in one transaction.
6. Hook events return no Event ID to the Agent.

**Explicit path (MCP):**

1. The Agent calls `alaya_submit_event` with `event_type`, `agent_id`, and optionally `session_id`, `task_id`, `payload`, `idempotency_key`.
2. `handlers.submitEvent` calls the same `IngestionService.Ingest`.
3. The MCP response returns the stored `event.id`, correlation result and task ID.

**Finding:** the Agent can obtain a real Event ID only from the explicit MCP call. Passing a Task ID or Experience ID as an Event ID cannot satisfy `EventExists` validation.

### 2.2 Experience creation

`alaya_submit_experience` is the only MCP entry:

1. `handlers.submitExperience` constructs an Experience proposal with `task_id`, `summary`, optional narrative fields, `evidence_refs`, `source_event_ids` and confidence.
2. It calls `cognitive.Service.CreateProposal` with type `experience`.
3. `CreateProposals` validates the strict payload and privacy, persists the proposal, and classifies it as L0.
4. Runtime applies the L0 Experience in the same transaction, provided:
   - the `source_task_id` exists as a Task;
   - every `source_event_ids` value exists as an Event.
5. When applied, the returned proposal ID is also the created Experience ID (`d866222` ID-continuity contract).

**Finding:** the baseline handler silently sets `source_event_ids = evidence_refs` when `source_event_ids` is omitted. This is an ID-type conversion, not a validation rule: an arbitrary evidence reference is not necessarily an Event ID. P8-R must remove this fallback and require explicit `source_event_ids`.

### 2.3 Experience → Memory / Knowledge

There is no automatic call from Experience acceptance to Memory/Knowledge.

The only code entry is:

1. Agent calls `alaya_propose_learning` with `task_id` and a `proposals` array.
2. Each proposal has `type: memory|knowledge|seed|evaluation` and a strict typed `payload`.
3. `handlers.proposeLearning` passes all items to `cognitive.Service.CreateProposals`.
4. For a Memory, `memory.source_experience_ids` must contain Experience IDs. `validateReferences` calls `ExperienceExists` for every value.
5. For a Knowledge item, `source_memory_ids` must contain Memory IDs. `validateReferences` calls `MemoryExists`; `evidence_refs` is free-form evidence and is not a typed foreign-key field.
6. For a Seed, `source_experience_ids`, `source_knowledge_ids` and `lineage` are validated; L2 Seed provenance requires at least two distinct trusted sources.

**Finding:** the absence of Memory/Knowledge in Phase 8 is not caused by a missing creation entry. The Agents mostly stopped after submitting Experiences and did not perform the explicit proposal step. The single B Memory proposal in P8-T09 supplied an Event ID in `source_experience_ids`, so Runtime correctly deferred it as a missing Experience reference.

### 2.4 Governance and persistence

Runtime classification in `internal/application/cognitive/governance.go`:

- Experience: L0, automatic apply when valid.
- Memory: L0, automatic apply when valid (protected-policy text escalates to L3).
- Knowledge: L1; Runtime validates evidence and stores `supported` or `candidate`, never self-promotes to `validated`.
- Seed: L2 only with verified low-risk provenance; L3 stays pending for human review.
- Missing/incorrect provenance: the proposal stays pending with `decision_status=deferred` and a `proposal.validation_deferred` audit record.

**Finding:** the existing governance behavior is correct for the minimal loop. P8-R must not lower these gates. The missing piece is diagnostic visibility: `proposalView` currently returns `status` but not `decision_status` or `decision_reason`, so a deferred ID error is not visible to the Agent in the MCP response.

### 2.5 Context retrieval

`cognitive.Service.BuildContext` does the following:

1. Requires `task_id` and `task_description`.
2. Extracts query units from the description and optional working context.
3. Searches Memory with status `active` and `matchAll=false`.
4. Searches Knowledge with statuses `supported` and `validated` (or `validated` only when `governance.require_knowledge_review=true`).
5. Loads all active Seeds, evaluates applicability/strength/confidence/maturity and caps the Seed section.
6. Applies per-section defaults (5 Memory / 5 Knowledge / 3 Seeds; max 50), total item/token caps, minimum relevance `0.25`.
7. Returns provenance and records Seed activations.

**Finding:** Experiences are deliberately not part of Context projection. There is also no Task/Session-based exclusion in the retrieval query. Accepted Memory/Knowledge would be returned if their text matched the task description and their status passed the filters.

### 2.6 Actual Phase 8 state check

Inspecting the persistent B/C1 pilot homes confirms:

- B: 0 accepted Memory, 1 pending deferred Memory (`346e98ed-d02d-473d-aecc-38ccc4db7f00`), 0 Knowledge, 0 Seed.
- C1: 0 accepted Memory, 0 Knowledge, 0 Seed.
- The pending B Memory reason is `references missing experience "9d06a99b-dcb3-4a8d-8ac2-90dccad59e69"`; this is the Event ID that was used where an Experience ID was required.

There is therefore **no accepted-but-unretrieved Memory/Knowledge/Seed** in the Phase 8 state. The empty context is explained by the absence of accepted Memory/Knowledge/active Seed, not by a retrieval filter bug.

## 3. ID contract defects

| Concept | Intended meaning | Current producer | Current consumer / issue |
| --- | --- | --- | --- |
| Task ID | One unit of work | Hook inference or explicit MCP `task_id` | Hook-inferred UUID and MCP manifest ID are separate rows; hook events cannot carry an explicit ID in baseline |
| Session ID | Agent session | Provider hook / explicit event | Validated by `trackSession`; not exposed by hooks to the Agent |
| Event ID | One stored event | `Ingest` (`uuid.NewString` when absent) | Returned by `alaya_submit_event`; not returned by hooks |
| Experience ID | One stored Experience | Proposal ID when Experience L0 applies | Must be used in Memory `source_experience_ids`; baseline may be confused with Event ID |
| Proposal ID | One proposal; becomes entity ID when applied/approved | `CreateProposals` | `proposalView` omits decision reason when deferred |

Confirmed defect list:

1. `alaya_submit_experience` uses `evidence_refs` as a silent fallback for `source_event_ids`.
2. Wrong-type references return generic `missing <kind>` errors instead of stating the expected ID type and the actual ID type when detectable.
3. `alaya_propose_learning` requires an existing `task_id`; the current hook/MCP task split makes a manifest task ID appear missing unless an explicit event/task was first created.
4. Hook and MCP use different source providers (`claude-code`/`codex` vs `mcp`) for the same logical agent ID, causing `ErrAgentConflict`.
5. MCP responses do not expose `decision_status`/`decision_reason` for deferred proposals.

## 4. Minimal repair plan

The repair stays inside existing services, MCP, CLI, adapters and Skill:

1. **ID validation:** remove implicit `evidence_refs → source_event_ids` conversion; require explicit Event IDs and return typed diagnostics when an ID belongs to another entity type.
2. **Proposal diagnostics:** expose decision status and reason in MCP proposal responses; keep deferred provenance and existing governance unchanged.
3. **Provider alignment:** add an MCP server source-provider setting so a Claude/Codex MCP server can use the same provider as its hook adapter.
4. **Task association:** allow hooks to accept an explicit task ID (`--task-id`, `ALAYA_TASK_ID`, or reserved `alaya_task_id` input) and record task origin metadata; document the hook/MCP contract.
5. **Skill and docs:** replace ambiguous ID wording with an explicit Event → Experience → Memory/Knowledge sequence and warnings against cross-ID substitution.
6. **Regression suite:** cover valid and invalid ID chains, deferred provenance, provider alignment, task binding, adoption, and Context retrieval; add one real Claude Code end-to-end run.

No automatic Experience→Memory/Knowledge synthesis and no new status or background worker are required for this recovery.
