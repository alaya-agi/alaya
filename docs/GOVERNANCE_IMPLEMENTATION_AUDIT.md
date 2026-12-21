# ALAYA Governance Implementation Audit

> **Historical audit (pre-D29).** This document records the baseline audit performed before the governance model revision (D29). Statements below such as "no automatic path", "`require_seed_approval` must be `true`", or "candidate Seeds always require explicit human adoption" describe the pre-revision behavior and are superseded by the L0–L3 Runtime policy. The current model is documented in [`README.md`](../README.md), [`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md), and [`TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) D29. Original audit findings are retained for history.

**Scope:** Baseline audit of `main` before implementing the governance model revision (Phase 1–7 complete).
**Target principle:** Autonomous by Default, Governed by Policy, Human-Controlled at Boundaries.

## 1. Current Behavior (Pre-Revision)

All authoritative cognitive writes flow through `internal/application/cognitive` as
`governance.CognitiveProposal` records:

- `Service.CreateProposal` / `CreateProposals` validate proposal type, strict typed payload
  semantics and, when supplied, the `source_task_id` foreign key. They persist every proposal
  as `pending` with a creation transition and `proposal.created` audit record, but never create
  Experiences, Memories, Knowledge, Seeds or Evaluations.
- `Service.ApproveProposal` is the only path that turns a proposal into authoritative state.
  In one transaction it requires `pending`, builds the entity, validates referenced task/event/
  experience/memory/knowledge/seed/activation records, inserts the entity and provenance,
  accepts the proposal and records proposal/entity transitions and audit records.
- `Service.RejectProposal` records rejection and creates nothing.
- `Service.AdoptSeed`, `RejectSeed` and `RetireSeed` are explicit Seed lifecycle operations with
  no automatic or Runtime-triggered path. An accepted Seed proposal only creates a `candidate`.
- MCP tools (`alaya_submit_experience`, `alaya_propose_learning`) submit proposals through the
  same service and always return `status: "pending"`; there is no MCP approval or adoption tool.
- The CLI exposes human review (`alaya proposal approve/reject`) and Seed lifecycle commands
  (`alaya seed adopt/reject/retire`).

### Actual approval requirements

| Object | Creation path | Effective / active path | Human action before revision |
|---|---|---|---|
| Experience | Proposal | `ApproveProposal` creates immutable Experience | Proposal approval required |
| Memory | Proposal | `ApproveProposal` creates Memory with payload status (default `active`) | Proposal approval required |
| Knowledge | Proposal | `ApproveProposal` creates Knowledge with payload status (default `candidate`) | Proposal approval required |
| Seed | Proposal | `ApproveProposal` creates `candidate`; `AdoptSeed` moves `candidate -> validated -> active` | Proposal approval + explicit Seed adoption required |
| Evaluation | Proposal | `ApproveProposal` creates immutable Evaluation | Proposal approval required |
| Reject / retire Seed | CLI/service | `candidate -> deprecated` or non-retired -> `retired` | Explicit caller action, no actor-role check |

`governance.require_seed_approval` was validated as required (`true` only; `false` rejected at
config validation) but was not consulted by the cognitive service, because automatic Seed
adoption did not exist. `governance.require_knowledge_review` was wired only as a default
retrieval/context status filter (`validated` instead of `supported` + `validated`).

## 2. Relevant Source Files and Functions

### Domain

- `internal/domain/experience/experience.go` — immutable Experience, required source Events.
- `internal/domain/memory/memory.go` — Memory fields and statuses `active`, `superseded`,
  `archived`; no transition helper beyond status validation.
- `internal/domain/knowledge/knowledge.go` — Knowledge fields and statuses `candidate`,
  `supported`, `validated`, `rejected`, `deprecated`; no transition helper.
- `internal/domain/seed/seed.go` — `Seed.Transition` and `Status.CanTransition`:
  `candidate -> validated | deprecated | retired`, `validated -> active | deprecated | retired`,
  `active -> deprecated | retired`, `deprecated -> retired`; `candidate -> active` forbidden.
- `internal/domain/governance/proposal.go` — `CognitiveProposal`, pending/accepted/rejected/
  superseded guards; `internal/domain/governance/records.go` — `CognitiveTransition`,
  `AuditLog`, supported entity types.
- `internal/domain/evaluation/evaluation.go` — immutable evaluation record with fixed
  `causal_status = not_established`.

### Application service

- `internal/application/cognitive/service.go` — `CreateProposal`, `CreateProposals`,
  `prepareProposal`, `ApproveProposal`, `RejectProposal`, reference validation, transition/audit
  recording; `ServiceOptions` carried context limits and `RequireKnowledgeReview`.
- `internal/application/cognitive/payload.go` — strict payload decoding and `buildEntity`;
  Memory defaults to `active`, Knowledge defaults to `candidate`, Seed is always `candidate`
  and rejects a payload `status` field.
- `internal/application/cognitive/learning.go` — `AdoptSeed`, `RejectSeed`, `RetireSeed`,
  `transitionSeed`; Seed lifecycle was never automatic.
- `internal/application/cognitive/retrieval.go` and `context.go` — default retrieval
  statuses: Memory `active`; Knowledge `supported` + `validated` (or `validated` when
  `RequireKnowledgeReview`); context processes only `active` Seeds.
- `internal/application/cognitive/ports.go` — `Store`/`Tx` ports including guarded
  `UpdateSeedStatus(seed, expectedFrom)`.

### Storage, configuration and wiring

- `internal/storage/sqlite/cognitive_store.go` — `CognitiveStore`/`cognitiveTx`; proposal
  updates only match `status = 'pending'`; Seed updates are guarded by expected previous
  status; `GetSeed` on the transaction type did not load Seed provenance links.
- `migrations/0003_cognitive_state.sql`, `0004_cognitive_runtime.sql`,
  `0005_learning_loop.sql` — schema version 5; proposals, transitions, audits, provenance
  join tables, activation and evaluation tables; metadata is free-form key/value JSON.
- `internal/config/config.go` — `GovernanceConfig{RequireSeedApproval,
  RequireKnowledgeReview}`; default was `RequireSeedApproval: true` and validation rejected
  `false`; `internal/app/app.go` passed context and knowledge-review options into the service.

### Interfaces and tests

- `internal/cli/cognitive.go` — `proposal list/approve/reject`; `internal/cli/learning.go` —
  `seed adopt/reject/retire`, `evaluation list/inspect`.
- `internal/integration/mcp/server.go`, `types.go`, `tools.go` — seven MCP tools; proposal
  submission always returned `pending`; no approval/adoption tool.
- Tests in `internal/application/cognitive`, `internal/cli`, `internal/integration/mcp`,
  `internal/config` and SQLite migration tests covered proposal transactions, guarded Seed
  transitions, evaluation independence, and retrieval/activation behavior.

## 3. Current State Transitions

- **Proposal:** `pending -> accepted` (approval) or `pending -> rejected` (rejection);
  `pending -> superseded` exists on the domain type but has no application command.
  Accepted/rejected proposals cannot transition again; storage updates match `pending` only.
- **Experience:** no lifecycle status; creation transition `"" -> created`.
- **Memory:** status is chosen by the payload (default `active`) and written at creation; no
  service transition command or automatic maintenance exists.
- **Knowledge:** status is chosen by the payload (default `candidate`) and written at creation;
  no Runtime evidence validation, conflict/stale detection, or status transition command exists.
- **Seed:** adoption performs `candidate -> validated -> active` in one transaction; rejection
  performs `candidate -> deprecated`; retirement performs any non-retired status -> `retired`.
  All status updates are guarded by the expected prior status.
- **Evaluation:** immutable record created at `"" -> created`.
- **Audit:** each approval/rejection/adoption/retirement writes transitions and audit records
  in the same transaction, but caller-supplied metadata is copied without reserved governance
  keys and no policy level/version/decision metadata exists.

## 4. Existing Reusable Mechanisms

- Single-transaction proposal, transition and audit writes with rollback on error.
- Strict payload decoding (`DisallowUnknownFields`, trailing-data rejection, bounded scores).
- Relational provenance with foreign keys and stable ordering; provenance validation at apply
  time.
- Guarded proposal and Seed status updates (`WHERE status = expected`), including concurrent
  approval/adoption safety tests.
- Existing lifecycle statuses already express `active`, `superseded`/`archived`, `candidate`,
  `supported`, `validated`, `rejected`/`deprecated`, `retired`; retrieval already excludes
  provisional, rejected, retired and inactive objects by status.
- `CognitiveTransition` and `AuditLog` already carry actor, trigger, reason, timestamp and a
  free-form metadata map, so governance decisions can reuse them without a schema migration.
- `ServiceOptions` and `app.Runtime.Cognitive()` already transport configuration policy into
  the service; the MCP/CLI adapters share the same service.
- Seed activation is already recorded separately from Seed rows and evaluation records keep
  `causal_status = not_established`.

## 5. Gaps Relative to the Target Model

1. **Universal human gate:** every Experience, Memory, Knowledge and Evaluation proposal
   required approval; no L0/L1/L2 automatic path existed.
2. **No governance policy evaluator:** no trusted Runtime classification by object type, risk,
   scope, reversibility, evidence quality or provenance; no policy version.
3. **No automatic Knowledge validation:** an LLM-supplied `validated` Knowledge payload was
   accepted unchanged at approval; insufficient evidence did not force provisional state.
4. **No autonomous Seed evolution:** candidate Seeds always required explicit human adoption;
   `require_seed_approval: false` was rejected; no risk classification, Runtime L2 lifecycle
   policy, or high-impact human boundary.
5. **No trusted metadata boundary:** caller/LLM metadata could contain arbitrary governance-
   looking keys; no reserved-key stripping or Runtime-stamped level/reason/evidence metadata.
6. **No actor-role boundary:** application review/adoption accepted any actor string (including
   `llm`/`runtime`), and MCP submission had no explicit distinction between Runtime auto-
   execution and human authorization.
7. **No deferred validation:** missing provenance at apply time failed the whole review rather
   than leaving only the unverifiable proposal pending with an audit trail.
8. **Transaction Seed provenance gap:** `Tx.GetSeed` did not load provenance links, which a
   Seed policy evaluator inside a transaction would need.
9. **MCP aggregate status:** `alaya_propose_learning` always reported `status: "pending"` and
   help text claimed proposals never change state before review.
10. **Known existing limits not addressed by governance levels:** no content-based Memory
    deduplication/merge, no Knowledge conflict/stale status, no Seed suspension/downgrade or
    background monitoring/sampling scheduler; privacy/redaction lives at hook ingestion.

## 6. Proposed Minimal Implementation Changes

1. Add a small, explicit, testable policies file (`internal/application/cognitive/governance.go`)
   defining L0–L3, default classifications, Knowledge evidence threshold, Seed high-impact
   triggers, reserved metadata enforcement, human actor recognition and Seed transition
   authorization. Do not add a rule DSL, workflow engine or new module boundary.
2. Extend `CreateProposals`: after storing the proposal/creation history, apply L0–L2 decisions
   in the same transaction; keep L3 pending; defer only proposals with missing provenance
   (`decision_status=deferred` + audit); continue rolling back invalid payloads. Reuse
   `ApproveProposal`/entity creation/transition/audit machinery and add governance metadata.
3. Add Knowledge Runtime validation: keep explicit `rejected`/`deprecated`; otherwise
   `candidate` when confidence `< 0.7` or evidence/source-Memory provenance is missing, and
   `supported` (or explicit `validated` when sufficient) otherwise.
4. Add Seed L2 supervised auto-adoption (`candidate -> validated -> active` in the creation
   transaction), Runtime L2 reject/retire authorization, and human-only guards for
   `ApproveProposal`, `RejectProposal`, `AdoptSeed` and L3 Seed transitions. Preserve existing
   domain transitions, guarded updates and causal-status separation.
5. Preserve explicit Memory statuses (including `archived`/`superseded`), sanitize metadata on
   proposals and entities, and stamp level/policy version/reason/evidence/actor on transitions,
   audits and entity metadata.
6. Load Seed provenance in `Tx.GetSeed`; thread `RequireSeedApproval` from config through
   `ServiceOptions`, change its default to `false`, allow both booleans, and force all Seeds to
   L3 when `true`.
7. Update MCP aggregate proposal status (`accepted`/`pending`/`mixed`) and tool help, CLI help,
   Skill guidance, README, phase docs and technical decisions; change no database schema, CLI
   command shape or MCP tool set; do not auto-approve historical pending proposals.
8. Add focused tests for automatic levels, insufficient evidence, high-impact Seed human
   authorization, LLM rejection, reserved-metadata forgery, duplicate provenance counting,
   protected-policy phrases, explicit Memory status preservation, Runtime L2 retirement vs L3
   denial, activation-vs-contribution separation, and batch auto-apply/deferral/atomicity.
