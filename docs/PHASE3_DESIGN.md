# Phase 3 Design — Cognitive State

**Status:** design blueprint for Phase 3 implementation (2026-12-20)
**Source of truth:** [mvp-design.md](mvp-design.md) §6.5–6.11, §9.1–9.2, §10, §12, §14, §17; [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md) Phase 3.

**Governance revision note (D29, 2026-12-21):** The Phase 3 baseline below
required human approval for every proposal. The proposal/transition/audit model
and existing CLI command shapes remain, but current behavior adds Runtime
L0–L3 policy in `Service.CreateProposals`: L0–L2 proposals can be auto-applied
in the creation transaction (Knowledge through Runtime validation capped at
`supported`, low-risk Seeds with database-verified provenance through supervised
adoption), while L3, high-impact, weak-provenance and missing-provenance
proposals remain `pending` for human `proposal approve/reject`. Reserved
governance metadata is stamped only by Runtime, and `ApproveProposal` /
`RejectProposal` require a human actor. Credential-like proposal payloads,
metadata or evidence refs fail with `ErrPrivacyRestricted`. See
[`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md) and
`TECHNICAL_DECISIONS.md` D29.

## 1. Scope

Phase 3 adds the authoritative cognitive state layer and the review workflow that
gates it:

- Domain models and invariants for `Experience`, `Memory`, `Knowledge`, `Seed`
  and the governance records `CognitiveProposal`, `CognitiveTransition` and
  `AuditLog`.
- Persistence in SQLite (migration `0003_cognitive_state.sql`), including
  relational provenance links with foreign keys.
- Application services for submitting proposals, listing/inspecting them,
  approving/rejecting pending proposals, and listing/inspecting Seeds. Approval
  applies a proposal to authoritative state inside one transaction, recording
  cognitive transitions and audit records in that same transaction.
- Thin CLI commands: `proposal list/approve/reject`, `seed list/inspect`.

Out of scope for Phase 3 (later phases):

- `seed_activations` recording, contextual activation, retrieval ranking,
  FTS5 search, context projection (Phase 4). The `seed_activations` table is
  therefore deferred to Phase 4 where its write semantics are introduced.
- Belief runtime, `beliefs` table, Goal/Intention runtime.
- MCP tools and concrete agents (Phases 5–6).
- Seed adoption/activation transitions (`candidate → validated → active`) are
  modelled and unit-tested in the domain, but no Phase 3 CLI/service exposes
  them. An accepted Seed proposal only creates a **candidate** Seed.

## 2. Domain models (`internal/domain/*`, standard library only)

All entities require `id`, `created_at`, `updated_at` (UTC) where listed and
reject non-finite scores. `Validate()` reports every problem at once.

### 2.1 Experience (`internal/domain/experience`)

Fields: `id`, `task_id`, `summary`, `situation`, `actions []string`, `outcome`,
`lessons []string`, `evidence_refs []string`, `source_event_ids []string`,
`confidence float64`, `created_at`, `updated_at`, `metadata map[string]string`.

Invariants:

- `task_id`, `summary` non-empty; `confidence ∈ [0,1]`.
- `source_event_ids` non-empty (an Experience must cite the Events it
  interprets), every ID non-empty and unique; `evidence_refs` entries non-empty.
- `Normalize()` trims/dedupes string slices preserving first-seen order, UTC
  timestamps.

### 2.2 Memory (`internal/domain/memory`)

Fields: `id`, `memory_type` (`episodic|semantic|procedural`), `content`,
`summary`, `source_experience_ids []string`, `source_event_ids []string`,
`tags []string`, `status` (`active|superseded|archived`), timestamps, metadata.

Invariants: type/status valid; `content` non-empty; `source_experience_ids`
non-empty (Memory must preserve provenance through Experiences); event IDs and
tags optional but non-empty when present.

### 2.3 Knowledge (`internal/domain/knowledge`)

Fields: `id`, `title`, `claim`, `explanation`, `context`,
`evidence_refs []string`, `source_memory_ids []string`, `confidence float64`,
`limitations`, `status` (`candidate|supported|validated|rejected|deprecated`),
timestamps, metadata.

Invariants: `title`, `claim` non-empty; status valid; `confidence ∈ [0,1]`;
`evidence_refs` non-empty with non-empty entries (Knowledge must cite evidence).
Evidence refs are opaque strings; the convention `event:<id>`,
`experience:<id>`, `memory:<id>`, `knowledge:<id>`, `seed:<id>` is recommended
and preserved verbatim.

### 2.4 Seed (`internal/domain/seed`)

Fields: `id`, `name`, `description`, `disposition`, `applicability`,
`expected_effect`, `origin_type`, `source_experience_ids []string`,
`source_knowledge_ids []string`, `strength`, `confidence`, `maturity`
(each `float64 ∈ [0,1]`), `status`
(`candidate|validated|active|deprecated|retired`), `lineage []string`,
timestamps, metadata.

Invariants:

- `name`, `description`, `disposition`, `origin_type` non-empty; status valid;
  the three dimensions are independent scores in `[0,1]`.
- At least one provenance source (`source_experience_ids` or
  `source_knowledge_ids`) is required.
- `lineage` holds ancestor Seed IDs (non-empty entries); it is preserved
  verbatim and validated against existing Seeds when applied from a proposal.
- Seed lifecycle (`Transition(to, at)`): `candidate → validated|deprecated|retired`,
  `validated → active|deprecated|retired`, `active → deprecated|retired`,
  `deprecated → retired`. A candidate can never jump directly to `active`.

### 2.5 Governance (`internal/domain/governance`)

`CognitiveProposal` matches spec §9.2: `id`, `proposal_type`
(`experience|memory|knowledge|seed`), `payload json.RawMessage`,
`source_task_id`, `evidence_refs []string`, `status`
(`pending|accepted|rejected|superseded`), `created_at`, `reviewed_at`, metadata.
Methods `Approve(at)`, `Reject(at)`, `Supersede()` enforce that only a pending
proposal can transition; accepted/rejected require `reviewed_at`, while
pending/superseded must not have one.

`CognitiveTransition`: `id`, `entity_type` (`proposal|experience|memory|knowledge|seed`),
`entity_id`, `from_status`, `to_status`, `reason`, `trigger`, `actor`,
`created_at`, metadata.

`AuditLog`: `id`, `entity_type`, `entity_id`, `action`, `actor`, `details`,
`created_at`, metadata.

## 3. Proposal workflow (`internal/application/cognitive`)

### 3.1 Proposal payload schemas

Payloads are strict JSON objects (unknown fields rejected, no trailing data).
`task_id` in an Experience payload falls back to the proposal's
`source_task_id`; if both are set they must match. Seeds never accept a
`status` field — creation always yields `status = candidate`.

- Experience: `task_id`, `summary`, `situation`, `actions`, `outcome`,
  `lessons`, `evidence_refs`, `source_event_ids`, `confidence`, `metadata`.
- Memory: `memory_type`, `content`, `summary`, `source_experience_ids`,
  `source_event_ids`, `tags`, `status` (optional, default `active`), `metadata`.
- Knowledge: `title`, `claim`, `explanation`, `context`, `evidence_refs`,
  `source_memory_ids`, `confidence`, `limitations`, `status` (optional,
  default `candidate`), `metadata`.
- Seed: `name`, `description`, `disposition`, `applicability`,
  `expected_effect`, `origin_type`, `source_experience_ids`,
  `source_knowledge_ids`, `strength`, `confidence`, `maturity`, `lineage`,
  `metadata`.

### 3.2 Service operations

- `CreateProposal(ctx, input)`: validates type/payload semantics and, when an
  explicit `source_task_id` is supplied, that the task exists (missing →
  `ErrNotFound`); persists the proposal plus `proposal: "" → pending`
  transition and `proposal.created` audit record. `CreateProposals` then
  classifies it under trusted Runtime policy (D29): L0–L2 proposals are
  applied in the same transaction, while L3 stays pending for human review;
  missing provenance references defer only that proposal
  (`decision_status=deferred`). Invalid payloads still roll back the batch.
- `ApproveProposal(ctx, id, ReviewOptions{Actor, Note})` (human-only): in one
  transaction:
  1. load proposal, require `pending`;
  2. parse/validate the payload and build the entity with a new UUID,
     timestamps, and initial state (`experience` created, `memory` active by
     default, `knowledge` default `candidate`, `seed` always `candidate`);
  3. verify referenced records exist (`task`, source events, source
     experiences, source memories, source knowledge, lineage seeds) — missing
     references fail with `ErrNotFound` and roll back everything;
  4. insert entity + provenance join rows;
  5. mark proposal `accepted` with `reviewed_at`;
  6. record `proposal: pending → accepted` and entity `"" → initial` transitions
     and `proposal.accepted` + `<entity>.created` audit logs.
- `RejectProposal(ctx, id, opts)` (human-only): requires pending; marks `rejected`, records
  `proposal: pending → rejected` transition and `proposal.rejected` audit.
- Queries: `ListProposals(filter status/type/limit)`, `GetProposal`,
  `GetExperience`, `GetMemory`, `GetKnowledge`, `ListSeeds(filter status/origin/limit)`,
  `InspectSeed` (Seed + provenance + transition/audit history).
- Limits follow Phase 2: default 50, max 1000; empty slices in JSON.

### 3.3 Provenance

Provenance is stored in relational join tables with composite primary keys,
`position` for stable ordering, and `ON DELETE RESTRICT` foreign keys:

- `experience_source_events(experience_id, event_id)`
- `memory_source_experiences(memory_id, experience_id)`
- `memory_source_events(memory_id, event_id)`
- `knowledge_source_memories(knowledge_id, memory_id)`
- `seed_source_experiences(seed_id, experience_id)`
- `seed_source_knowledge(seed_id, knowledge_id)`

## 4. SQLite schema (migration `0003_cognitive_state.sql`)

Tables: `experiences`, `experience_source_events`, `memories`,
`memory_source_experiences`, `memory_source_events`, `knowledge`,
`knowledge_source_memories`, `seeds`, `seed_source_experiences`,
`seed_source_knowledge`, `proposals`, `cognitive_transitions`, `audit_logs`.

- Fixed-width UTC timestamp layout, JSON `TEXT` for arrays/metadata, CHECK
  constraints on entity status/type enums and `[0,1]` scores,
  `reviewed_at` nullable. (`cognitive_transitions.from_status`/`to_status` are
  free-form history snapshots and are deliberately not CHECK-constrained.)
- Indexes: entity task/type/status/created lookups, proposal status/type/task,
  transition and audit `(entity_type, entity_id, created_at)` plus created/action
  lookups, and reverse provenance lookups.
- `0001_init.sql` and `0002_lifecycle_core.sql` remain untouched; upgrade tests
  cover 0002 → 0003 preserving existing rows and checksums.
- `SeedStore`/`LifecycleStore` style: application declares `Store`/`Tx` ports;
  `internal/storage/sqlite.CognitiveStore` implements them and returns domain
  types. `CreateProposal` checks an explicit `source_task_id` through
  `TaskExists` and maps a missing task to `cognitive.ErrNotFound`;
  `UpdateProposal` matches `status = 'pending'` rows only, returning
  `governance.ErrNotPending` when a decided proposal would be overwritten, so
  stale/concurrent reviews can never change an accepted or rejected proposal.

## 5. CLI

- `alaya proposal list [--status pending|accepted|rejected|superseded] [--type ...] [--limit N] [--json]`
- `alaya proposal approve <id> [--actor NAME] [--note TEXT] [--json]` (pending L3/deferred human review)
- `alaya proposal reject <id> [--actor NAME] [--note TEXT] [--json]` (pending L3/deferred human review)
- `alaya seed list [--status ...] [--origin ...] [--limit N] [--json]`
- `alaya seed inspect <id> [--json]`

Handlers resolve config, open the existing database, verify no pending
migrations (same as Phase 2 inspection commands), call `app.Runtime.Cognitive()`
and render table/JSON. No business logic in handlers; approval/rejection logs
go through `slog` without payload contents.

## 6. Test matrix

- Domain unit tests per package: validation (all problems reported), normalize,
  score bounds, status enums, proposal approve/reject/supersede guards, Seed
  transition rules (candidate→active forbidden).
- SQLite migration test: 0002 → 0003 upgrade preserving agents/sessions/tasks/
  events and checksums; schema constraint checks.
- Application integration tests on real SQLite: proposal creation touches no
  authoritative entity; missing explicit `source_task_id` fails with
  `ErrNotFound` and persists nothing; approve each type creates entity +
  provenance + joins; missing provenance references roll back proposal and
  entity; reject records history and creates nothing; payload unknown
  fields/invalid values rejected; seed proposal always yields candidate;
  repeated approve rejected; list filters/limits; InspectSeed returns
  provenance and transition/audit history.
- Storage test: `UpdateProposal` only updates pending proposals (a second
  review returns `governance.ErrNotPending` and leaves the decided row
  unchanged); missing proposal → `cognitive.ErrNotFound`.
- CLI integration tests in `t.TempDir()` sandbox: proposal list/approve/reject
  (text + JSON), seed list/inspect (text + JSON), uninitialized/pending-schema
  errors, invalid filters.
