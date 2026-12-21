# ALAYA Governance Revision Report

**Date:** 2026-12-21
**Policy version:** `governance-revision-v1`
**Schema version:** 5 (unchanged)
**Scope:** Phase 3–7 cognitive governance (proposals, Memory, Knowledge, Seed, Evaluation)
**Related documents:** `docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md` (pre-change audit),
`docs/design/governance_model_revision.md` (design and as-built notes),
`docs/TECHNICAL_DECISIONS.md` (D29).

## 1. Summary of Previous Behavior

- Every cognitive change required human approval. All proposal types (Experience,
  Memory, Knowledge, Seed, Evaluation) were stored `pending`; only
  `ApproveProposal` created authoritative entities.
- Knowledge status came from the proposal payload (default `candidate`). There was
  no Runtime evidence validation, automatic adoption rule, conflict detection or
  stale/superseded handling beyond the existing statuses.
- Seeds always became `candidate` on approval. `AdoptSeed` was explicit and always
  required. `governance.require_seed_approval` had to be `true` and was never
  consulted by the cognitive service.
- Caller-supplied metadata was copied without filtering reserved governance keys.
  No governance level, policy version, decision reason or decision status was
  recorded on proposals, entities, transitions or audit logs.
- Application review and adoption accepted any actor string, including `llm` and
  `runtime`; no human/runtime authorization boundary was enforced.
- MCP `alaya_submit_experience` and `alaya_propose_learning` returned `pending` for
  every proposal, and tool descriptions stated that proposals never change
  authoritative state before review.
- `cognitiveTx.GetSeed` did not load Seed provenance links, so provenance-aware
  evaluation inside a transaction was not possible from that read path.

## 2. Summary of New Behavior

- A small trusted Runtime policy evaluator (`governance-revision-v1`) classifies
  every proposal into L0–L3. L0–L2 decisions execute inside the `CreateProposals`
  transaction; L3 proposals remain `pending` for human review. Caller/LLM metadata
  is stripped of reserved governance keys and stamped only by Runtime.
- Experience, Evaluation and ordinary Memory (L0) persist automatically. Knowledge
  (L1) is validated by Runtime and adopted automatically when evidence requirements
  pass. Low-risk Seed (L2) is created and adopted `candidate -> validated -> active`
  in the same transaction.
- High-impact Seeds and protected-policy Memory/Knowledge payloads are L3.
  `governance.require_seed_approval: true` forces all Seeds to L3.
- `ApproveProposal`, `RejectProposal` and `AdoptSeed` require a human actor. Runtime
  may reject or retire L2 Seeds only; L3 Seed rejection/retirement requires a human
  actor. Rejected, retired and provisional objects are excluded from ordinary active
  retrieval/activation as before.
- Missing provenance references defer only the affected proposal
  (`decision_status=deferred`, `proposal.validation_deferred` audit) instead of
  failing the batch. Invalid payloads still roll back the entire transaction.
- Every automatic, deferred and human decision records governance level, policy
  version, decision reason, evidence refs, actor/trigger and timestamp using the
  existing `cognitive_transitions` and `audit_logs` tables. No parallel audit system
  was created.
- `governance.require_seed_approval` now defaults to `false` and both boolean values
  are accepted.
- MCP still exposes seven tools with no approval, rejection or adoption tool; the
  batch `status` field is now `accepted`, `pending` or `mixed`.
- Retrieval and activation filters are unchanged: active Memory only,
  `supported` + `validated` Knowledge (or `validated` only when
  `require_knowledge_review` is set), and active Seeds only.

## 3. Governance Policy Defaults

| Object | Default level | Runtime classification input | Automatic action | Human boundary |
|---|---|---|---|---|
| Experience | L0 | proposal type | create Experience with provenance | none required (Runtime actor `runtime`) |
| Evaluation | L0 | proposal type | create Evaluation (`causal_status = not_established`) | none required |
| Memory | L0 | payload contains no protected-policy phrase | create Memory with payload status (default `active`; explicit `archived`/`superseded` preserved) | protected-policy phrase -> L3 |
| Knowledge | L1 | payload contains no protected-policy phrase | create Knowledge and validate status (`candidate`/`supported`/`validated`) | protected-policy phrase -> L3 |
| Seed (low risk) | L2 | confidence `>= 0.4`, maturity `>= 0.2`, `>= 2` unique provenance ids, applicability has none of `all`/`global`/`security`/`permission`, expected effect has no `irreversible` | create Seed and adopt `candidate -> validated -> active` | any trigger below -> L3 |
| Seed (high impact) | L3 | any high-impact trigger, or `require_seed_approval: true` | none; proposal stays `pending` | explicit human approval, then human adoption |
| Unknown proposal type | L3 | default branch | none | human only |

Policy details (`internal/application/cognitive/governance.go`):

- **Policy version:** `governance-revision-v1`, recorded in metadata and audit rows.
- **Protected policy phrases** (case-insensitive substring over every string value
  in a Memory/Knowledge payload): `security policy`, `permission policy`,
  `access control policy`, `governance policy`, `permission boundary`.
- **Seed high-impact triggers:** confidence `< 0.4`; maturity `< 0.2`; fewer than
  two unique provenance ids across `source_experience_ids` and
  `source_knowledge_ids`; applicability containing `all`, `global`, `security` or
  `permission`; expected effect containing `irreversible`.
- **Knowledge validation (L1 automatic path):** explicit `rejected`/`deprecated`
  statuses are preserved; confidence `>= 0.7` with at least one evidence ref and at
  least one source Memory yields `supported` (explicit `validated` is preserved
  when evidence is sufficient); otherwise the object is created `candidate`.
- **Reserved metadata keys** stripped from caller input and written only by
  Runtime: `governance_level`, `policy_version`, `decision_reason`, `evidence_refs`,
  `decision_status`. Runtime also adds `proposal_id`.
- **Actor rules:** a human actor is any non-empty actor other than `llm`, `mcp`,
  `agent`, `runtime` and `system` (CLI defaults to `cli`; empty actor becomes
  `system`, which is non-human). Only `runtime` is a Runtime actor. MCP passes no
  actor capable of approving or adopting.
- **Authorization failure:** `ErrHumanAuthorizationRequired` is returned when a
  transition requires a human actor and none was provided; nothing is persisted.

## 4. Changed Files and Rationale

### Application and storage

- `internal/application/cognitive/governance.go` (new) — explicit, testable L0–L3
  policy evaluator: level constants, policy version, Knowledge validation, Seed
  impact and adoption/transition decisions, protected-policy detection, reserved
  metadata sanitization/stamping, actor helpers, `ErrHumanAuthorizationRequired`.
- `internal/application/cognitive/service.go` — applies L0–L2 decisions inside the
  `CreateProposals` transaction, defers missing-reference proposals, stamps
  governance metadata/audits, requires human actors for `ApproveProposal` and
  `RejectProposal`, threads `RequireSeedApproval`.
- `internal/application/cognitive/learning.go` — shared
  `adoptSeedInTransaction`; human-only `AdoptSeed` with policy enforcement;
  actor-aware `RejectSeed`/`RetireSeed` (Runtime for L2 only, human for L3);
  recovers originating proposal evidence refs for audit metadata; preserves
  guarded Seed status updates.
- `internal/storage/sqlite/cognitive_store.go` — makes `loadSeedProvenance`
  package-level and calls it from `cognitiveTx.GetSeed` so in-transaction policy
  evaluation sees Seed provenance.
- `internal/config/config.go`, `internal/app/app.go` — `require_seed_approval`
  defaults to `false`, both booleans accepted, value passed through
  `ServiceOptions`.
- `internal/integration/mcp/tools.go`, `types.go`, `server.go` — aggregate batch
  status (`accepted`/`pending`/`mixed`), updated tool descriptions and server
  instructions; tool count remains seven with no approval/adoption tool.
- `internal/cli/cognitive.go`, `learning.go` — help text only; command names,
  arguments, flags and JSON output are unchanged.

### Tests

- `internal/application/cognitive/governance_runtime_test.go` (new, 13 tests):
  `TestAutomaticProposalGovernanceLevels`, `TestKnowledgePolicyInsufficientEvidence`,
  `TestSeedProposalHighImpactRequiresHumanAuthorization`,
  `TestLLMCannotApproveRuntimeProposal`, `TestAdoptSeedPolicyAndGovernanceAudit`,
  `TestMemoryExplicitStatusPreservedAndMaintenance`,
  `TestKnowledgeValidationStatusHandling`,
  `TestReservedGovernanceMetadataCannotBeForged`,
  `TestSeedDuplicateProvenanceCountsOnce`,
  `TestProtectedPolicyPayloadRequiresHumanAuthorization`,
  `TestRequireSeedApprovalForcesHumanAuthorization`,
  `TestRuntimeSeedRetirementPolicyAndContextEligibility`,
  `TestSeedActivationDoesNotImplyCausalContribution`.
- Updated existing tests for automatic application, manual L3 paths, actor
  boundaries, config defaults and MCP status aggregation:
  `internal/application/cognitive/cognitive_integration_test.go`
  (`TestHighImpactProposalCreationDoesNotCreateCognitiveState`,
  `TestAutomaticExperienceProposalCreatesProvenance`,
  `TestAutomaticMemoryKnowledgeSeedChain`, `TestAutomaticSeedWithLineage`,
  `TestCreateProposalsBatchAppliesWithProvenance`),
  `phase5_application_test.go`, `phase7_integration_test.go`,
  `internal/config/config_test.go` (`TestGovernanceSeedApprovalValuesAccepted`),
  `internal/cli/phase3_test.go`, `phase4_test.go`, `phase7_test.go`,
  `internal/integration/mcp/server_test.go`.

### Documentation and skill

- `docs/design/governance_model_revision.md` (new) — governance revision design
  with §16 as-built notes.
- `docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md` (new) — pre-change audit.
- `docs/GOVERNANCE_REVISION_REPORT.md` (new) — this report.
- `docs/TECHNICAL_DECISIONS.md` — D29 and snapshot updates; D28 Seed-approval rule
  marked superseded.
- `README.md`, `docs/IMPLEMENTATION_PLAN.md`, `docs/mvp-design.md`,
  `docs/PHASE3_DESIGN.md`–`docs/PHASE7_DESIGN.md` — describe Runtime auto-application,
  human boundaries and the new default.
- `skills/alaya/SKILL.md` — explains L0–L2 auto-application, pending L3/deferred
  review and human-only adoption.
- No migration files or dependencies were added.

## 5. State Machine Changes

### Proposal

- **Before:** `pending -> accepted` (human approval) or `pending -> rejected`
  (human rejection); no automatic path.
- **After:** `pending -> accepted` by Runtime auto-apply (L0–L2) or by human
  approval; `pending -> rejected` by human rejection. L3 stays `pending` with no
  transition. A proposal whose provenance cannot be validated stays `pending` with
  `decision_status=deferred` and a `proposal.validation_deferred` audit; invalid
  payloads still roll back the whole batch.
- Deferred proposals are not retried automatically; later human approval
  re-validates references and applies the proposal.
- Domain proposal statuses are unchanged (`superseded` remains domain-only).

### Experience and Evaluation

- Creation transition remains `"" -> created`. They are now normally created
  automatically at L0 by Runtime with the same reference validation and audit
  records. Evaluation records still fix `causal_status = not_established`.

### Memory

- No new statuses or transitions. L0 auto-creates Memory with the payload status
  (default `active`; explicit `archived`/`superseded` preserved) and existing
  provenance. Protected-policy payloads are L3 and wait for human approval. No
  content-level deduplication/merge or lifecycle scheduler was added.

### Knowledge

- **Before:** payload chose the status (default `candidate`); human approval was
  always required.
- **After (L1):** Runtime validates status — explicit `rejected`/`deprecated`
  preserved; `supported` when confidence `>= 0.7` with at least one evidence ref
  and one source Memory; explicit `validated` only with sufficient evidence;
  otherwise `candidate` (provisional and excluded from default retrieval). The
  Knowledge entity is created with a `knowledge.validated` transition/audit.
  Protected-policy payloads remain L3 pending.
- Human approval remains available for pending/L3 proposals and preserves the
  existing payload-status behavior. No conflict or stale status was added.

### Seed

- **Before:** approval created `candidate`; human `AdoptSeed` performed
  `candidate -> validated -> active`.
- **After:** an L2 Seed proposal is created and adopted
  `candidate -> validated -> active` in the creation transaction
  (`seed.proposal.applied`, then `seed.adopted`, with both transitions and audit).
  An L3 Seed proposal (high impact or `require_seed_approval: true`) stays
  `pending`; after human approval it becomes `candidate`; human `AdoptSeed`
  performs the two transitions. Runtime auto-application only occurs for L2.
- `RejectSeed` (`candidate -> deprecated`) and `RetireSeed` (non-retired ->
  `retired`) keep the same domain transitions and guarded
  `WHERE status = expected` updates. Actor policy is new: humans are always
  allowed; Runtime is allowed only for L2; L3 is denied with
  `ErrHumanAuthorizationRequired`.
- Adoption and retirement never change Seed scores or provenance, never create
  activations, and never establish causal contribution; contribution evaluations
  remain `not_established`.

## 6. Migration Details

- **No database migration.** Schema stays at version 5; `migrations/0001`–`0005`
  are untouched and no `0006` was added.
- No new dependency; the policy evaluator uses the standard library only.
- Governance decisions reuse existing `cognitive_transitions`, `audit_logs` and
  free-form metadata maps. There is no parallel audit system and no new table.
- Historical data: existing pending proposals are **not** automatically approved
  during upgrade; they remain pending for human review. Existing accepted/rejected
  proposals and entities remain readable.
- Configuration behavior: `governance.require_seed_approval` changed default from
  `true` to `false`. Configs that explicitly set `true` keep strict L3 behavior
  for all Seeds; configs that omit the key now use the autonomous L2 default;
  `false` is now valid.
- No data rewrite or backfill of existing metadata or audit rows.

## 7. API Compatibility Analysis

- **CLI:** command names, arguments, flags and JSON shapes are unchanged
  (`proposal list/approve/reject`, `seed list/inspect/adopt/reject/retire`,
  `evaluation list/inspect`, retrieval and context commands). Only help text
  changed. Behavior: `proposal list` can now show automatically `accepted`
  proposals; `proposal approve/reject` and `seed adopt` reject machine actors
  (`llm`, `mcp`, `agent`, `runtime`, `system`) with
  `ErrHumanAuthorizationRequired`; `seed reject/retire` accept `runtime` only for
  L2. Existing scripts using `--actor cli` or ordinary identities are unaffected.
- **MCP:** tool count remains seven; no approval, rejection or adoption tool was
  added. Input schemas are unchanged. Output shapes are unchanged, but values
  changed: `alaya_submit_experience` can return `status: "accepted"` (L0 applied)
  or `"pending"` (deferred); `alaya_propose_learning` batch `status` is
  `accepted`, `pending` or `mixed`, and per-proposal `status` is `accepted` or
  `pending`. Clients that assumed `pending` must treat `accepted` as already
  applied. Tool descriptions and server instructions document this.
- **Application API:** `ServiceOptions` gains `RequireSeedApproval`; new sentinel
  `ErrHumanAuthorizationRequired`; `CreateProposals` may return proposals already
  `accepted` (re-read from the store); `ApproveProposal`/`RejectProposal`/
  `AdoptSeed` enforce human actors and `RejectSeed`/`RetireSeed` enforce actor
  policy (an intentional change for callers passing `llm`/`runtime`/`mcp`
  actors). Existing transaction semantics, guarded status updates, payload
  strictness and not-found sentinels are preserved.
- **Config:** both boolean values accepted; default changed as documented above.
- **Data/schema:** schema version 5 unchanged, so existing databases open without
  migration and schema-version guards are unaffected.
- **Skill/Hooks:** hook ingestion, normalization and redaction are unchanged; the
  Skill explains Runtime auto-application and human boundaries, while tool names
  and parameters are unchanged.
- **Retrieval:** status filters are unchanged; provisional, rejected, deprecated
  and retired objects remain excluded from ordinary active retrieval; L3 objects
  cannot reach active state without human authorization.

## 8. Test Commands and Actual Results

Environment: Windows/amd64, Go 1.26.0 (module `go 1.26.0`), 2026-12-21. Commands
were run from the repository root.

| Command | Result |
|---|---|
| `gofmt -l` on the 20 changed/new Go files | no output (clean) |
| `go vet ./...` | exit 0 |
| `go build ./...` | exit 0 |
| `go test ./... -count=1` | exit 0; all 24 packages with test files `ok`; 3 packages without test files (`cmd/alaya`, `internal/buildinfo`, `migrations`) |
| `go test -race ./... -count=1` | exit 0 in this environment; all 24 test packages `ok` |
| `go test ./... -list '^Test'` | 237 top-level test functions across 24 test packages (27 packages total) |
| `git diff --check` | clean (no whitespace errors) |

New governance tests (13) are listed in §4. They cover automatic L0–L2
application, insufficient Knowledge evidence, high-impact Seed human
authorization, LLM approval rejection, human adoption policy/audit, explicit
Memory status preservation, Knowledge validation statuses, reserved-metadata
forgery, duplicate provenance counting, protected-policy payloads,
`require_seed_approval: true`, Runtime L2 retirement versus L3 denial with
context eligibility, and activation-versus-contribution separation.

Not executed or claimed: no real authenticated Claude Code or Codex workflow was
run; adapter behavior remains fixture-tested. Runtime verification is
Windows-only; macOS/Linux builds were not exercised in this revision.

## 9. Known Limitations

- **Memory:** no content-level deduplication or merge beyond existing
  normalization and statuses; no automatic memory lifecycle/archival scheduler;
  explicit `archived`/`superseded` statuses are preserved as supplied.
- **Knowledge:** no separate conflict, stale or superseded status and no
  transition command; validation is a confidence/evidence/provenance threshold,
  not semantic verification, so `supported` remains a policy label rather than a
  guarantee of factual correctness. `require_knowledge_review` remains a
  retrieval filter.
- **Seed:** no suspension or downgrade state, no background monitoring/sampling
  scheduler and no separate counter-evidence store. Runtime L2 rejection and
  retirement exist in the application service (and CLI actor path) but are not
  scheduled. Seed scores are not recalculated.
- **High-impact detection** is an explicit heuristic: keyword matching for
  English policy phrases and Seed applicability/effect terms, and fixed
  confidence/maturity/provenance thresholds. Non-English descriptions are not
  matched; confidence/maturity values originate in the proposal payload but the
  thresholds and metadata stamping are Runtime-owned and metadata cannot lower a
  level.
- **Deferred proposals** are not retried automatically; a human must approve or
  reject them after provenance exists.
- **Privacy/redaction** remains at hook ingestion and raw-payload retention
  (`capture.retention_days`); the cognitive layer performs no additional PII
  scanning or redaction.
- **Actor model:** `isHumanActor` treats any non-machine actor string as human;
  the CLI defaults to `cli` and an empty actor defaults to `system` (non-human).
  There is no identity provider or authentication.
- **Historical proposals:** pending proposals from before the revision are not
  auto-approved.
- **Causal semantics:** adoption, activation and evaluation never establish
  causal contribution; `causal_status` remains `not_established`.
- **Platform:** runtime tests were executed on Windows only; no real Codex or
  Claude Code authenticated workflow was executed.

## 10. Intentionally Unimplemented Requirements and Reasons

| Requirement area | Status | Reason |
|---|---|---|
| Content-level Memory deduplication/merging | Not implemented | No existing similarity/key mechanism; adding one would require new schema/index and semantics beyond the minimal revision. Existing normalization, provenance and explicit statuses are preserved. |
| Knowledge conflict detection and stale/superseded lifecycle | Not implemented | The Knowledge domain has only `candidate`/`supported`/`validated`/`rejected`/`deprecated` and no evidence-comparison machinery; new states would require a migration and retrieval changes. Requirements were qualified "where supported". |
| Seed suspension/downgrade state | Not implemented | Seed domain/enum lacks these states; adding them requires domain and CHECK-constraint changes via migration. Existing `deprecated` and `retired` withdrawal paths are used. |
| Background Seed monitoring, sampling and counter-evidence store | Not implemented | ALAYA is request-driven (CLI/MCP) with no daemon or scheduler; adding one is an architectural addition outside the minimal change. Runtime L2 reject/retire is available when invoked explicitly. |
| Generic policy engine/DSL or workflow engine | Not implemented (by design) | Task constraints require a small, explicit, testable evaluator; the implementation uses a fixed Go policy evaluator. |
| Web console, vector database, distributed event bus, microservices | Not implemented (by design) | Explicitly excluded by task constraints. |
| Automatic approval of historical pending proposals | Not implemented (by design) | Explicitly forbidden; existing pending proposals remain pending. |
| Cognitive-layer PII scanning beyond hook redaction | Not implemented | Privacy/redaction and raw-payload retention already live at hook ingestion; duplicating heuristics in the cognitive layer was out of scope. |
| Real Claude Code / Codex authenticated end-to-end run | Not executed | Not available in this test environment; no claim of Codex integration passing is made. |
