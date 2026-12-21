# Phase 7 — Cognitive Learning Loop: Design Blueprint

**Status:** Implemented (2026-12-21); verified against `go vet ./...`, `go build ./...`,
`go test ./... -count=1` and CGO-free cross-compilation.
**Sources:** `docs/mvp-design.md` §6.5, §6.9, §6.11, §9 (Evolution Runtime), §11 (MCP Interface),
§12 (CLI), §17.3 (End-to-End Test), §18 Phase 7, §19 (Explicit Architectural Constraints);
`docs/IMPLEMENTATION_PLAN.md`; `docs/TECHNICAL_DECISIONS.md` D23–D26.

**Governance revision note (D29, 2026-12-21):** The Phase 7 baseline below
required proposal approval and explicit Seed adoption for every change. Under
Runtime L0–L3 policy, Evaluation and ordinary proposals may be auto-applied on
creation: Evaluation/Experience/Memory are L0, Knowledge is L1, local low-risk
Seed with database-verified trusted provenance is L2 (auto-adopted
`candidate -> validated -> active` in the proposal transaction), and
high-impact, weak/unverified-provenance or `require_seed_approval: true` Seeds
are L3 (pending proposal approval, then human `seed adopt` for the candidate).
`AdoptSeed` and proposal approval/rejection require a human actor; Runtime may
retire/reject only database-verified L2 Seeds. The schema, migration `0005`, evaluation causal
semantics, seven-tool MCP surface and CLI command shapes are unchanged. See
[`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md) and
`TECHNICAL_DECISIONS.md` D29.

## 1. Scope

Delivered in Phase 7:

1. **Evaluation records** — a new immutable `evaluation.Record` domain type and `evaluations`
   table (migration `0005_learning_loop.sql`) recording the task/Experience, optional
   Seed activation, context and task, observable behavior, task outcome, evidence
   references, whether a meaningful comparison exists, and a conservative non-causal
   conclusion.
2. **Experience evaluation** — an `evaluation` proposal type applied through the existing
   proposal/review workflow (extended by D29: Evaluation is L0 and normally auto-applied
   at creation; pending/deferred proposals can still be approved or rejected by a human
   in the CLI) with transitions and audit records.
3. **Seed adoption workflow** — explicit governed Seed lifecycle commands on top of the
   existing `seed.Status` transitions: `candidate -> validated -> active` for adoption,
   `candidate -> deprecated` for rejection, and any non-retired state -> `retired` for
   withdrawal, each with transitions and audit records.
4. **Memory / Knowledge / Seed proposal chain** — reuses the Phase 3/5 proposal workflow;
   evaluation proposals are added to `alaya_propose_learning`, and an evaluation record's
   ID can be recorded in a Seed proposal's free-form metadata while provenance remains
   the existing Experience/Knowledge links. The Phase 7 baseline did not auto-adopt
   Seeds; D29 adds Runtime L2 low-risk Seed adoption and L3 human boundaries.
5. **Task A → Learning → Task B end-to-end acceptance test** over real SQLite using the
   application services and CLI commands.
6. **Documentation** — this blueprint, README, `docs/IMPLEMENTATION_PLAN.md` and
   `docs/TECHNICAL_DECISIONS.md` D27.

Explicitly **not** in Phase 7 (the first two were added later by D29): beliefs,
automatic proposal adoption, automatic Seed adoption or scoring updates,
statistical/causal inference, controlled A/B experiments, evaluation update/supersede
workflows, new MCP approval/adoption tools, HTTP transports, or a daemon. The MVP
keeps the seven spec §11 tools.

## 2. Architecture and dependency flow

```text
CLI (alaya evaluation list/inspect, alaya seed adopt/reject/retire)
MCP (alaya_propose_learning accepts type=evaluation; Runtime L0–L3 policy, no approval tool)
        │
        ▼
internal/application/cognitive
  Service.ApproveProposal / CreateProposal(s) / governancePolicy / ListEvaluations / InspectEvaluation
  Service.AdoptSeed / RejectSeed / RetireSeed
        │  declares Store / Tx ports
        ▼
internal/domain/evaluation, internal/domain/seed, internal/domain/governance
        ▲
        │ implements ports
internal/storage/sqlite.CognitiveStore (evaluations queries, guarded Seed status updates)
        │
        ▼
SQLite schema (migration 0005_learning_loop.sql)
```

- `internal/domain/evaluation` depends only on the standard library.
- `internal/application/cognitive` owns validation orchestration, signature/reference
  checks at approval time, transaction boundaries and audit/transition recording; it
  never imports SQLite, CLI, MCP or agent packages.
- `internal/storage/sqlite` maps SQLite rows/errors to domain types and sentinel errors
  (`cognitive.ErrNotFound`, `seed.ErrInvalidTransition`, `cognitive.ErrInvalidReference`);
  SQL stays in the adapter.
- CLI and MCP remain thin peers calling the same application services.

## 3. Domain model — `evaluation.Record`

| Field | Type | Rules |
|---|---|---|
| `id` | string | required, UUIDv4 assigned by the service |
| `kind` | `experience` \| `seed_contribution` | required, one of the two values |
| `task_id` | string | required; must exist at approval; matches proposal `source_task_id` if both present |
| `task_description` | string | task text snapshot (optional, printed in inspect) |
| `context` | string | working-context snapshot (optional) |
| `experience_id` | string | required for `experience`; optional supporting Experience reference for `seed_contribution`; must exist at approval when present |
| `seed_id` | string | required for `seed_contribution`; must exist at approval; empty for `experience` |
| `seed_activation_id` | string | required for `seed_contribution`; must exist at approval and belong to the same `seed_id` and `task_id`; empty for `experience` |
| `observed_behavior` | string | observable Agent behavior/strategy where available (optional) |
| `task_outcome` | string | required |
| `evidence_refs` | []string | required, non-empty, trimmed/deduplicated first-seen order; approval merges proposal-level `evidence_refs` |
| `has_comparison` | bool | declares whether a meaningful comparison is available |
| `comparison` | string | comparison description; required when `has_comparison=true` unless `comparison_task_id` is set; must be empty when false |
| `comparison_task_id` | string | optional task reference for the comparison; must exist at approval and differ from `task_id`; must be empty when `has_comparison=false` |
| `conclusion` | enum | `inconclusive` (default), `not_attributed`, `consistent_with_comparison`, `inconsistent_with_comparison`; comparison-based conclusions require `has_comparison=true` |
| `causal_status` | `not_established` | fixed conservative value; `Normalize` defaults empty to `not_established`, any other value is rejected |
| `created_at` | time | required, UTC; immutable record (no `updated_at`) |
| `metadata` | map | copied on normalize |

### 3.1 Conservative evaluation semantics

- Activation is **not** contribution: `seed_activations` records that a Seed was
  contextual; an Evaluation of kind `seed_contribution` merely records evidence about
  observable behavior and task outcome **around** an activation record. `causal_status`
  is always `not_established`.
- `conclusion` values that mention a comparison (`consistent_with_comparison`,
  `inconsistent_with_comparison`) require `has_comparison=true`; without a comparison
  only `inconclusive` or `not_attributed` are meaningful and accepted.
- `causal_status` is not accepted in proposal payloads (strict JSON decoding rejects it
  as an unknown field); callers cannot propose causal claims.
- Evaluation records are immutable: no update/delete service, no status field. The Seed
  scores/status and activation rows are never modified by evaluation creation or listing.
- No automated causal attribution, statistics or outcome scoring is performed.

### 3.2 Proposal payload schema

`proposal_type = "evaluation"`; strict JSON object (unknown fields and trailing data
rejected):

```json
{
  "kind": "experience | seed_contribution",
  "task_id": "string",
  "task_description": "string",
  "context": "string",
  "experience_id": "string",
  "seed_id": "string",
  "seed_activation_id": "string",
  "observed_behavior": "string",
  "task_outcome": "string",
  "evidence_refs": ["string"],
  "has_comparison": false,
  "comparison": "string",
  "comparison_task_id": "string",
  "conclusion": "inconclusive | not_attributed | consistent_with_comparison | inconsistent_with_comparison",
  "metadata": {"key": "value"}
}
```

- `CreateProposal` validates the payload and task foreign key; `CreateProposals` then
  classifies the proposal under Runtime policy. Evaluation is L0, so it is normally
  inserted in the creation transaction with its transitions/audits. Missing or
  mismatched provenance defers only that proposal (`pending`, audit
  `proposal.validation_deferred`, metadata `decision_status=deferred`).
- `ApproveProposal` (human-only) performs in one immediate transaction: pending check,
  payload validation, reference checks (`task_id`, `experience_id`, `seed_id`,
  `seed_activation_id` ownership, `comparison_task_id`), `evaluations` insert, proposal
  transition `pending -> accepted`, evaluation transition `"" -> created`, proposal and
  evaluation audit records. Any missing/mismatched reference rolls back everything and
  leaves the proposal pending.
- `RejectProposal` (human-only) records the rejection and creates no evaluation.
- Existing proposal/governance schema was extended for `proposal_type = 'evaluation'`
  and `entity_type = 'evaluation'`.

## 4. Seed adoption workflow

Existing Seed statuses are preserved (`candidate`, `validated`, `active`, `deprecated`,
`retired`) and existing domain transition guards remain the single authority:

| Operation | Allowed starting status | Transition(s) | Audit action | Trigger |
|---|---|---|---|---|
| `alaya seed adopt <id>` | `candidate` only | `candidate -> validated`, then `validated -> active` (same transaction) | `seed.adopted` | `seed.adopted` |
| `alaya seed reject <id>` | `candidate` only | `candidate -> deprecated` | `seed.rejected` | `seed.rejected` |
| `alaya seed retire <id>` | any non-retired (`candidate`, `validated`, `active`, `deprecated`) | `<status> -> retired` | `seed.retired` | `seed.retired` |

Rules enforced in every path:

- A Seed proposal first creates a **candidate** Seed; a candidate is never active and is
  never projected by `BuildContext`. Under D29, L2 low-risk Seed proposals with
  database-verified provenance (at least two distinct existing Experiences or
  `supported`/`validated` Knowledge sources) are then auto-adopted
  `candidate -> validated -> active` in the same transaction through the Runtime
  authorization path; L3/high-impact or unverified-provenance Seeds remain
  candidates after human proposal approval until explicitly adopted.
- `AdoptSeed` (CLI/application) is human-only and can reach `active` for a candidate;
  there is no MCP adoption tool. `governance.require_seed_approval` defaults to `false`
  (risk-based L2/L3 policy) and when `true` forces every Seed to L3 human authorization.
  No caller (MCP tool, LLM-generated proposal or CLI flag) can bypass the human check
  for L3 or activate a candidate directly without an authorized path.
- Adoption never changes the Seed row's `strength`, `confidence`, `maturity`, provenance
  or metadata; it only changes `status` and `updated_at` and appends explicit
  transitions/audit carrying governance metadata and proposal evidence.
- Each update is guarded (`WHERE id = ? AND status = <expectedFrom>`) inside the same
  immediate transaction; a concurrent or repeated adoption sees the new status and fails
  with `seed.ErrInvalidTransition` (wrapped explicit message "only candidate seeds can be
  adopted"). Exactly one concurrent adopter succeeds.
- Explicit boundaries: adopting active/validated/deprecated/retired Seeds, rejecting a
  non-candidate, retiring a retired Seed, and unknown IDs all return explicit errors
  (`seed.ErrInvalidTransition` / `cognitive.ErrNotFound`) with the Seed unchanged.
- Runtime policy may reject/retire database-verified L2 Seeds through the
  application service (there is no scheduler); L3 rejection/retirement requires a
  human actor.
- Retiring an active Seed withdraws it from later context projections; previously
  recorded activation and evaluation history is preserved.
- `seed inspect` shows the complete transition and audit history.

## 5. Migration `0005_learning_loop.sql`

`0001`–`0004` are untouched and remain checksum-verified. `0005` runs in one transaction:

1. **Rebuild `proposals`** to extend `CHECK (proposal_type IN (...))` with `'evaluation'`;
   all rows copied, old table dropped, renamed, indexes
   `idx_proposals_status_created`, `idx_proposals_type_created`, `idx_proposals_source_task`
   recreated.
2. **Rebuild `cognitive_transitions` and `audit_logs`** to extend
   `CHECK (entity_type IN (...))` with `'evaluation'`, preserving rows and recreating
   their indexes.
3. **Create `evaluations`** with FKs to `tasks`, `experiences`, `seeds`,
   `seed_activations` (`ON DELETE RESTRICT`), `has_comparison` 0/1 CHECK, kind-specific
   CHECKs, comparison consistency CHECKs, `causal_status = 'not_established'` CHECK, and
   indexes `idx_evaluations_task_created`, `idx_evaluations_experience`,
   `idx_evaluations_seed_created`, `idx_evaluations_activation`,
   `idx_evaluations_kind_created`, `idx_evaluations_created`.

`TestLearningMigrationUpgradeFrom0004` applies `0001`–`0004`, inserts representative
lifecycle/cognitive/proposal/transition/audit rows, verifies pending status, applies
`0005`, confirms row/index/checksum preservation, accepts valid experience and Seed
contribution evaluations, rejects invalid enums/kinds/comparisons/causal statuses/FKs,
and confirms idempotent re-application. Existing migration tests were advanced to schema
version 5 and their pending-migration fixture renamed to `0006_pending.sql`.

## 6. Application, CLI and MCP interfaces

### 6.1 Application service additions (`internal/application/cognitive`)

- `ListEvaluations(ctx, EvaluationFilter)` — exact filters `TaskID`, `ExperienceID`,
  `SeedID`, `SeedActivationID`, `Kind`; default limit 50, max 1000; invalid `Kind`
  rejected explicitly; newest first, empty slice not nil.
- `GetEvaluation(ctx, id)`, `InspectEvaluation(ctx, id) (EvaluationDetail, error)` —
  record plus transitions and audit logs (EntityType `evaluation`).
- `AdoptSeed`, `RejectSeed`, `RetireSeed` — each returns `SeedDetail` (Seed + full
  transitions + audit logs); request validation and explicit transition errors.
- `CreateProposal`/`CreateProposals` accept `governance.ProposalEvaluation`;
  `ApproveProposal` builds the evaluation record and validates references; ports gained
  `Tx.GetSeed`, `Tx.UpdateSeedStatus`, `Tx.GetActivation`, `Tx.CreateEvaluation` and
  store methods `ListEvaluations`/`GetEvaluation`; sentinel `ErrInvalidReference`.

### 6.2 CLI (`internal/cli`)

| Command | Behavior |
|---|---|
| `alaya seed adopt <id> [--actor NAME] [--note TEXT] [--json]` | Governed adoption `candidate -> validated -> active`; text or JSON `SeedDetail` |
| `alaya seed reject <id> [--actor NAME] [--note TEXT] [--json]` | Candidate rejection `candidate -> deprecated` |
| `alaya seed retire <id> [--actor NAME] [--note TEXT] [--json]` | Withdraw non-retired Seed to terminal `retired` |
| `alaya evaluation list [--task ID] [--experience ID] [--seed ID] [--activation ID] [--kind KIND] [--limit N] [--json]` | List evaluation records, newest first; empty prints `No evaluations found.` |
| `alaya evaluation inspect <id> [--json]` | Show record, transitions and audit history |

All new commands use the existing uninitialized and pending-migration guards and share
the application services. Existing `proposal list/approve/reject` accept the
`evaluation` type.

### 6.3 MCP (`internal/integration/mcp`)

- Tool count remains seven; no approval, rejection, adoption or raw DB tool is exposed.
- `alaya_propose_learning` accepts proposal type `evaluation` in addition to `memory`,
  `knowledge`, `seed`; Runtime policy may auto-apply L0–L2 entries in the same atomic
  batch (including L0 Evaluation and L2 Seed adoption), while L3 or missing-provenance
  entries stay pending. Aggregate `status` is `accepted`, `pending` or `mixed`.
  Human approval of pending entries stays CLI/application-only.
- `alaya_submit_experience` normally auto-applies an L0 Experience; search/list/
  get-context tools are unchanged.

## 7. Task A → Learning → Task B acceptance mapping

Acceptance test: `internal/cli/phase7_test.go`
`TestPhase7TaskAToTaskBLearningLoopEndToEnd` (real SQLite, temp home, CLI commands plus
application services for event ingestion/proposal submission).

| Spec §17.3 / §18 expectation | Demonstrated by the test |
|---|---|
| Task A events recorded | Claude Code-style events ingested in `session-A`, task completed |
| Experience proposal submitted and reviewed | L0 Experience proposal auto-applied (CLI review helper handles accepted/pending); Experience ID used as provenance |
| Experience evaluation | L0 evaluation proposal auto-applied; `evaluation inspect` shows immutable record, `inconclusive`, `causal_status=not_established` |
| Memory / Knowledge / Seed proposals | Memory L0 and Knowledge L1 auto-applied; high-impact Seed proposal stays L3 pending and human approval creates `candidate` |
| Seed adoption governed by human | candidate not active before adoption; baseline context has 0 Seeds and 0 activations; `seed adopt` records `candidate -> validated -> active`, audit `seed.adopted`; repeated adopt fails explicitly |
| Task B in a new session | Task B events in `session-B`; `memory search`/`knowledge search` retrieve Task A history across sessions without creating activations |
| Context based on history + activated Seed | baseline vs post-adoption `context build`: same Memories/Knowledge, Seed count 0 → 1, projected Seed text 0 → >0 runes; activation row recorded for Task B with activation ID |
| Retrieval distinguishable from activation | memory/knowledge search does not change activation count; only context projection records the activation |
| New Experience and evaluation evidence | Task B experience approved; seed_contribution evaluation references Task A as comparison task and completion conclusion `consistent_with_comparison` with `causal_status=not_established` |
| Activation independent from contribution | evaluation references activation ID; activation row byte-for-byte unchanged (DeepEqual), Seed scores/timestamps unchanged, activation count remains 1 |
| Traceable state changes | proposal statuses, evaluation transitions/audit (`evaluation.created`), Seed transitions/audit, activation list, evaluation filters |
| Governance enforced | high-impact L3 Seed requires human approval + adoption; candidate never projected/active; rejected/retired Seeds cannot be adopted; retirement removes Seed from future context while history stays; uninitialized/pending-schema guards fail explicitly |
| Comparison / measurable difference | `has_comparison=true`, `comparison_task_id=Task A`, explicit comparison text, and measured context difference before/after adoption |

Additional test matrix:

- `internal/domain/evaluation/evaluation_test.go`: normalization/defaults/copying,
  kind validation, all invalid-field cases, comparison/causal-status rules, conservative
  defaults.
- `internal/domain/governance/governance_test.go`: evaluation proposal/entity types.
- `internal/storage/sqlite/learning_migration_test.go`: upgrade from `0004` to `0005`
  (rows, indexes, checksums, CHECK/FK constraints, re-apply).
- `internal/application/cognitive/phase7_integration_test.go`: evaluation proposal
  approval/transition/audit/listing/filter/errors; strict payload validation; missing
  reference rollback; Seed adoption/reject/retire/governance; activation/seed mismatch
  reference rollback; repeated/concurrent adoption; evaluation does not mutate Seed or
  activation; `seed_contribution` with comparison.
- `internal/integration/mcp/server_test.go`: `TestProposeEvaluationTool` — evaluation
  proposal through MCP is auto-applied at L0, record created, repeated review refused,
  invalid payloads rejected with no side effects.
- `internal/cli/phase7_test.go`: end-to-end acceptance test plus CLI text/JSON outputs,
  invalid filters, repeated/withdrawn/rejected boundaries, uninitialized and pending
  migration guards for every new command.

## 8. Limits

- Comparison support is declarative (`has_comparison`, `comparison`,
  `comparison_task_id`) and reference-checked; there is no automated statistical test,
  counterfactual inference or causal attribution. `causal_status` is always
  `not_established`.
- Evaluations are immutable evidence records; there is no update/supersede/retract
  evaluation workflow (append a new evaluation record instead).
- Under D29, low-risk L2 Seed adoption with database-verified provenance is
  automatic in the proposal transaction and Runtime may retire/reject verified L2
  Seeds via the application service (no scheduler); L3/high-impact or
  unverified-provenance Seeds require human approval and human adoption, and
  `governance.require_seed_approval: true` forces every Seed to L3. There is no CLI
  command to create proposals (submission is through MCP tools or
  `app.Runtime.Cognitive()`), consistent with earlier phases.
- Evaluation proposals submitted through MCP have no idempotency key, like other
  proposal-creating tools; retries create new proposals (auto-applied or pending
  depending on policy).
- `BuildContext` still appends a new activation row per call; evaluations reference
  individual activation IDs. Activation records are not deduplicated.
- Seed scores are not recalculated from evaluations; any future score update would be a
  separate governed workflow.
- Migration `0005` rebuilds three tables in one transaction; on large databases it
  briefly blocks writers (normal for SQLite migrations; substitute with migration/backup
  maintenance if data grows).
- Runtime verification is Windows/amd64 only; macOS/Linux are cross-compiled only.
  `go test -race` is covered by CI; local environment lacks a C compiler/CGO.
