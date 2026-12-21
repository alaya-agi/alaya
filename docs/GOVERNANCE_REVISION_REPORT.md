# ALAYA Governance Revision Report

**Date:** 2026-12-21
**Policy version:** `governance-revision-v1`
**Schema version:** 5 (unchanged)
**Scope:** Phase 3–7 cognitive governance (proposals, Memory, Knowledge, Seed, Evaluation)
**Review status:** Initial commit `e3fe905` received an independent FAIL review;
all findings were fixed in the follow-up commit documented in §11.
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
  (L1) is validated by Runtime and adopted automatically as `supported` when evidence
  requirements pass (otherwise `candidate`); Runtime never self-promotes Knowledge to
  `validated`, which is recorded only through explicit human approval. Low-risk Seed
  (L2) is created and adopted `candidate -> validated -> active` in the same
  transaction only after database-verified provenance passes.
- High-impact Seeds and protected-policy Memory/Knowledge payloads are L3. Seed
  payload fields can only escalate to L3; L2 additionally requires at least two
  distinct existing source Experiences and/or `supported`/`validated` Knowledge
  records (candidate/rejected/deprecated Knowledge does not count).
  `governance.require_seed_approval: true` forces all Seeds to L3.
- `ApproveProposal`, `RejectProposal` and `AdoptSeed` require a human actor. Actor
  matching is trimmed/case-insensitive and rejects exact or separator-prefixed machine
  markers (`llm`, `mcp`, `agent`, `runtime`, `system`, `assistant`, `bot`, `model`,
  `codex`, `claude`, common provider/product names such as `gpt`, `chatgpt`, `openai`,
  `anthropic`, `gemini`, `deepseek`, `copilot`, `llama` and `ai`). Runtime may reject or retire L2 Seeds only after the same
  database-verified provenance check passes; L3 Seed rejection/retirement requires a
  human actor. Rejected, retired and provisional objects are excluded from ordinary
  active retrieval/activation as before.
- Missing provenance references defer only the affected proposal
  (`decision_status=deferred`, `proposal.validation_deferred` audit) instead of
  failing the batch. Invalid payloads still roll back the entire transaction.
- Proposal payloads, metadata and evidence refs containing credential-like keys or
  token patterns are rejected with `ErrPrivacyRestricted` before persistence (whole
  batch rolls back). Shared heuristic credential detection/redaction lives in
  `internal/privacy` and is used by hooks and proposal creation.
- Every automatic, deferred and human decision records governance level, policy
  version, decision reason, evidence refs, actor/trigger and timestamp using the
  existing `cognitive_transitions` and `audit_logs` tables. Evidence refs merge
  proposal-level refs with payload/provenance IDs (Experience evidence/source events;
  Memory source experiences/events; Knowledge evidence/source memories; Seed source
  experiences/knowledge; Evaluation evidence) and deduplicate; entity provenance
  fields are not mutated. No parallel audit system was created.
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
| Knowledge | L1 | payload contains no protected-policy phrase | create Knowledge and validate status (`candidate`/`supported`; Runtime never emits `validated`) | protected-policy phrase -> L3; `validated` requires human approval |
| Seed (low risk) | L2 | confidence `>= 0.4`, maturity `>= 0.2`, `>= 2` unique declared/verified sources, no high-impact text trigger, and >= 2 distinct existing trusted DB sources (Knowledge only `supported`/`validated`) | create Seed and adopt `candidate -> validated -> active` | any trigger below or weak/unverified provenance -> L3 |
| Seed (high impact) | L3 | any high-impact trigger, or `require_seed_approval: true` | none; proposal stays `pending` | explicit human approval, then human adoption |
| Unknown proposal type | L3 | default branch | none | human only |

Policy details (`internal/application/cognitive/governance.go`):

- **Policy version:** `governance-revision-v1`, recorded in metadata and audit rows.
- **Protected policy phrases** (case-insensitive substring over every string value
  in a Memory/Knowledge payload): `security policy`, `permission policy`,
  `access control policy`, `governance policy`, `permission boundary`.
- **Seed high-impact triggers (payload fields escalate only):** confidence `< 0.4`;
  maturity `< 0.2`; fewer than two unique declared provenance ids across
  `source_experience_ids` and `source_knowledge_ids`; any of `name`, `description`,
  `disposition`, `applicability` or `expected_effect` containing the whole token
  `all` (so `small`/`fallback` do not match) or the substrings `global`, `security`,
  `permission` or `irreversible`. L2 then requires `verifiedSeedProvenance` to count
  at least two distinct existing source Experiences and/or Knowledge records whose
  status is `supported` or `validated`; missing references defer the proposal, and
  fewer than two verified sources reclassifies it to L3 pending. The same
  database-verified level check is applied to Runtime Seed rejection/retirement.
- **Knowledge validation (L1 automatic path):** explicit `rejected`/`deprecated`
  statuses are preserved; confidence `>= 0.7` with at least one evidence ref and at
  least one source Memory yields `supported`; otherwise the object is created
  `candidate`. Runtime never self-promotes to `validated`; explicit human approval
  is the only path that records `validated` (and preserves payload statuses).
- **Reserved metadata keys** stripped from caller input and written only by
  Runtime: `governance_level`, `policy_version`, `decision_reason`, `evidence_refs`,
  `decision_status`, `proposal_id`, `actor_role`, `human_note`, `decision_note`.
  Runtime stamps entity `proposal_id`, Seed lifecycle `proposal_id`, and human/Seed
  `actor_role` after sanitization.
- **Actor rules:** actors are trimmed and lowercased; empty becomes `system`
  (non-human); exact machine markers or markers followed by `:`, `-`, `_` or `/`
  from `llm`, `mcp`, `agent`, `runtime`, `system`, `assistant`, `bot`, `model`,
  `codex`, `claude`, `gpt`, `chatgpt`, `openai`, `anthropic`, `gemini`, `deepseek`,
  `copilot`, `llama`, `ai` are non-human (CLI defaults to `cli`). Only `runtime` is a
  Runtime actor. Actor identity is caller-asserted locally; there is no
  authentication provider. MCP passes no actor capable of approving or adopting.
- **Privacy gate:** `containsSensitiveProposalFields` checks the proposal payload
  (decoded JSON), proposal metadata and evidence refs through
  `internal/privacy.ContainsSensitive`; a match returns `ErrPrivacyRestricted`
  before any proposal/entity/audit is persisted. Human approval also re-checks
  pending proposals. This is heuristic credential/token detection, not full PII
  scanning.
- **Authorization failure:** `ErrHumanAuthorizationRequired` is returned when a
  transition requires a human actor and none was provided; nothing is persisted.

## 4. Changed Files and Rationale

### Application and storage

- `internal/application/cognitive/governance.go` (new) — explicit, testable L0–L3
  policy evaluator: level constants, policy version, `seedPolicyView` /
  `seedTextHighImpact` (whole-token `all`, substring escalation terms over
  name/description/disposition/applicability/expected_effect), Knowledge validation
  capped at `supported`, level-aware Seed adoption/transition decisions,
  protected-policy detection, reserved metadata sanitization/stamping, evidence-ref
  merge/provenance helpers, case-insensitive actor helpers with machine markers,
  `ErrHumanAuthorizationRequired` and `ErrPrivacyRestricted`.
- `internal/application/cognitive/service.go` — applies L0–L2 decisions inside the
  `CreateProposals` transaction, returns resulting proposals from inside the
  transaction (no post-commit re-read), verifies Seed provenance against existing
  Experiences and `supported`/`validated` Knowledge, defers missing-reference
  proposals, computes/merges payload and proposal evidence refs, rejects
  credential-like payloads/metadata/evidence refs via `internal/privacy`, stamps
  governance metadata/audits, requires human actors for `ApproveProposal` and
  `RejectProposal`, and threads `RequireSeedApproval`.
- `internal/application/cognitive/learning.go` — shared
  `adoptSeedInTransaction`; human-only `AdoptSeed` with database-verified level;
  actor-aware `RejectSeed`/`RetireSeed` (Runtime for verified L2 only, human for
  L3); recovers originating proposal evidence/`proposal_id` after sanitization and
  records `actor_role`; preserves guarded Seed status updates.
- `internal/application/cognitive/ports.go` — adds `Tx.GetKnowledge` so Seed
  provenance policy can inspect Knowledge status inside a transaction.
- `internal/storage/sqlite/cognitive_store.go` — makes `loadSeedProvenance`
  package-level, calls it from `cognitiveTx.GetSeed`, and implements
  `cognitiveTx.GetKnowledge` through package-level `getKnowledge`.
- `internal/privacy/redact.go` (new) — shared credential-key/token redaction rules
  (`Redact`, `ContainsSensitive`, `Redacted`), moved from hooks so ingestion and
  proposal boundaries use one implementation.
- `internal/integration/hooks/redact.go` — thin wrapper delegating to
  `privacy.Redact`; hook behavior unchanged.
- `internal/config/config.go`, `internal/app/app.go` — `require_seed_approval`
  defaults to `false`, both booleans accepted, value passed through
  `ServiceOptions`.
- `internal/integration/mcp/tools.go`, `types.go`, `server.go` — aggregate batch
  status (`accepted`/`pending`/`mixed`), updated tool descriptions and server
  instructions; tool count remains seven with no approval/adoption tool.
- `internal/cli/cognitive.go`, `learning.go` — help text only; command names,
  arguments, flags and JSON output are unchanged.

### Tests

- `internal/application/cognitive/governance_runtime_test.go` (new, 17 tests):
  `TestAutomaticProposalGovernanceLevels`, `TestKnowledgePolicyInsufficientEvidence`,
  `TestSeedProposalHighImpactRequiresHumanAuthorization`,
  `TestLLMCannotApprovePendingProposal`, `TestAdoptSeedPolicyAndGovernanceAudit`,
  `TestMemoryExplicitStatusPreservedAndMaintenance`,
  `TestKnowledgeValidationStatusHandling`,
  `TestReservedGovernanceMetadataCannotBeForged`,
  `TestSeedDuplicateProvenanceCountsOnce`,
  `TestProtectedPolicyPayloadRequiresHumanAuthorization`,
  `TestRequireSeedApprovalForcesHumanAuthorization`,
  `TestRuntimeSeedRetirementPolicyAndContextEligibility`,
  `TestSeedActivationDoesNotImplyCausalContribution`,
  `TestPrivacyRestrictedProposalRejected`,
  `TestSeedL2RequiresVerifiedTrustedProvenance`,
  `TestSeedScopeTokenDoesNotMatchOrdinaryWords`,
  `TestPayloadEvidenceRefsCapturedInGovernanceAudit`.
- `internal/privacy/redact_test.go` (new, 1 test): `TestContainsSensitive` covers
  plain text, ordinary `small`/`fallback` words, bearer tokens, API-key
  assignments, camelCase credential keys and nested maps.
- Updated existing tests for automatic application, manual L3 paths, actor
  boundaries, config defaults, MCP status aggregation and audit evidence:
  `internal/application/cognitive/cognitive_integration_test.go`
  (`TestHighImpactProposalCreationDoesNotCreateCognitiveState`,
  `TestAutomaticExperienceProposalCreatesProvenance`,
  `TestAutomaticMemoryKnowledgeSeedChain`, `TestAutomaticSeedWithLineage`,
  `TestCreateProposalsBatchAppliesWithProvenance`),
  `phase5_application_test.go`, `phase7_integration_test.go`,
  `internal/config/config_test.go` (`TestGovernanceSeedApprovalValuesAccepted`),
  `internal/cli/phase3_test.go`, `phase4_test.go`, `phase7_test.go`,
  `internal/integration/mcp/server_test.go` (`TestProposeLearningTool` asserts
  deferred Memory/audit `evidence_refs`).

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
  payloads and credential-like payloads/metadata/evidence refs
  (`ErrPrivacyRestricted`) roll back the whole batch.
- Deferred proposals are not retried automatically; later human approval
  re-validates references and applies the proposal.
- `CreateProposals` returns resulting proposal states from inside the transaction;
  there is no post-commit `GetProposal` re-read that could fail after commit.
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
  and one source Memory; otherwise `candidate` (provisional and excluded from
  default retrieval). Runtime never self-promotes to `validated`; only explicit
  human approval can record `validated`. The Knowledge entity is created with a
  `knowledge.validated` transition/audit. Protected-policy payloads remain L3
  pending.
- Human approval remains available for pending/L3 proposals and preserves the
  payload-status behavior (including explicit `validated`). No conflict or stale
  status was added.

### Seed

- **Before:** approval created `candidate`; human `AdoptSeed` performed
  `candidate -> validated -> active`.
- **After:** an L2 Seed proposal requires database-verified trusted provenance
  (at least two distinct existing Experiences or `supported`/`validated`
  Knowledge records) and is created and adopted
  `candidate -> validated -> active` in the creation transaction
  (`seed.proposal.applied`, then `seed.adopted`, with both transitions and audit).
  An L3 Seed proposal (high impact, weak/unverified provenance or
  `require_seed_approval: true`) stays `pending`; after human approval it becomes
  `candidate`; human `AdoptSeed` performs the two transitions. Runtime
  auto-application only occurs for verified L2.
- `RejectSeed` (`candidate -> deprecated`) and `RetireSeed` (non-retired ->
  `retired`) keep the same domain transitions and guarded
  `WHERE status = expected` updates. Actor policy is new: humans are always
  allowed; Runtime is allowed only for database-verified L2; L3 is denied with
  `ErrHumanAuthorizationRequired`. Seed lifecycle transitions carry deduplicated
  evidence refs, originating `proposal_id` and `actor_role` in governance
  metadata.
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
  (exact or separator-prefixed `llm`, `mcp`, `agent`, `runtime`, `system`,
  `assistant`, `bot`, `model`, `codex`, `claude`, `gpt`, `chatgpt`, `openai`,
  `anthropic`, `gemini`, `deepseek`, `copilot`, `llama`, `ai`, case-insensitive) with
  `ErrHumanAuthorizationRequired`; `seed reject/retire` accept `runtime` only for
  database-verified L2. Existing scripts using `--actor cli` or ordinary
  identities are unaffected.
- **MCP:** tool count remains seven; no approval, rejection or adoption tool was
  added. Input schemas are unchanged. Output shapes are unchanged, but values
  changed: `alaya_submit_experience` can return `status: "accepted"` (L0 applied)
  or `"pending"` (deferred); `alaya_propose_learning` batch `status` is
  `accepted`, `pending` or `mixed`, and per-proposal `status` is `accepted` or
  `pending`. Clients that assumed `pending` must treat `accepted` as already
  applied. Credential-like proposal payloads/metadata/evidence refs now fail with
  `ErrPrivacyRestricted` (tool error) without persisting the batch. Tool
  descriptions and server instructions document the status behavior.
- **Application API:** `ServiceOptions` gains `RequireSeedApproval`; new sentinel
  `ErrHumanAuthorizationRequired` and `ErrPrivacyRestricted`; `CreateProposals`
  may return proposals already `accepted`, built inside the transaction without a
  post-commit re-read; `ApproveProposal`/`RejectProposal`/`AdoptSeed` enforce
  human actors and `RejectSeed`/`RetireSeed` enforce actor and database-verified
  provenance policy (an intentional change for callers passing
  `llm`/`runtime`/`mcp` actors). `Tx` gains `GetKnowledge` (internal persistence
  port; SQLite implementation added). Existing transaction semantics, guarded
  status updates, payload strictness and not-found sentinels are preserved.
- **Config:** both boolean values accepted; default changed as documented above.
- **Data/schema:** schema version 5 unchanged, so existing databases open without
  migration and schema-version guards are unaffected.
- **Skill/Hooks:** hook ingestion/normalization behavior is unchanged; shared
  redaction code moved to `internal/privacy` and proposal creation now rejects
  credential-like inputs. The Skill explains Runtime auto-application, the
  `supported`-only automatic Knowledge cap, privacy rejection and human
  boundaries, while tool names and parameters are unchanged.
- **Retrieval:** status filters are unchanged; provisional, rejected, deprecated
  and retired objects remain excluded from ordinary active retrieval; L3 objects
  cannot reach active state without human authorization.

## 8. Test Commands and Actual Results

Environment: Windows/amd64, Go 1.26.0 (module `go 1.26.0`), 2026-12-21. Commands
were run from the repository root.

| Command | Result |
|---|---|
| `gofmt -l` on the 11 changed/new Go files | no output (clean) |
| `go vet ./...` | exit 0 |
| `go build ./...` | exit 0 |
| `go test ./... -count=1` | exit 0; all 25 packages with test files `ok`; 3 packages without test files (`cmd/alaya`, `internal/buildinfo`, `migrations`) |
| `go test -race ./... -count=1` | exit 0 in this environment; all 25 test packages `ok` |
| `go test ./... -list '^Test'` | 242 top-level test functions across 25 test packages (28 packages total) |
| CGO-free `go build ./...` | passes for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64 (build-only) |
| `git diff --check` | clean (no whitespace errors) |

The dedicated governance/privacy test files contain 18 tests listed in §4
(17 governance runtime + 1 privacy). They cover automatic L0–L2 application,
insufficient Knowledge evidence and the `supported`-only Runtime cap,
high-impact Seed human authorization, database-verified L2 provenance and weak
source reclassification, LLM approval rejection on a real pending L3 proposal,
human adoption policy/audit, explicit Memory status preservation, reserved
metadata forgery (including `proposal_id`/actor/note keys), duplicate provenance
counting, token-aware Seed scope text, protected-policy payloads,
`require_seed_approval: true`, Runtime L2 retirement versus L3 denial with
context eligibility, privacy-restricted payload/metadata rejection, payload
evidence propagation into governance audit rows, and
activation-versus-contribution separation.

Not executed or claimed: no real authenticated Claude Code or Codex workflow was
run; adapter behavior remains fixture-tested. Runtime tests remain Windows-only;
macOS/Linux were cross-compiled only (not executed).

## 9. Known Limitations

- **Memory:** no content-level deduplication or merge beyond existing
  normalization and statuses; no automatic memory lifecycle/archival scheduler;
  explicit `archived`/`superseded` statuses are preserved as supplied.
- **Knowledge:** Runtime auto-validation caps at `supported`; `validated` is
  only a human-approval outcome. There is no separate conflict, stale or
  superseded status and no
  transition command; validation is a confidence/evidence/provenance threshold,
  not semantic verification, so `supported` remains a policy label rather than a
  guarantee of factual correctness. `require_knowledge_review` remains a
  retrieval filter.
- **Seed:** no suspension or downgrade state, no background monitoring/sampling
  scheduler and no separate counter-evidence store. Runtime L2 rejection and
  retirement exist in the application service (and CLI actor path) only when
  database-verified provenance passes, but are not scheduled. Seed scores are not
  recalculated.
- **High-impact detection** is an explicit heuristic: keyword matching for
  English policy phrases and Seed name/description/disposition/applicability/
  expected-effect terms (`all` whole token; `global`/`security`/`permission`/
  `irreversible` substrings), plus fixed confidence/maturity/provenance
  thresholds. Payload fields can only escalate to L3 and metadata cannot lower a
  level; L2 also requires the database-verified provenance gate. Non-English
  descriptions are not matched.
- **Deferred proposals** are not retried automatically; a human must approve or
  reject them after provenance exists.
- **Privacy/redaction** uses shared credential/token heuristics at hook ingestion
  and cognitive proposal creation (`internal/privacy`, `ErrPrivacyRestricted`,
  plus `capture.retention_days` for raw payload retention). It is not full PII
  detection or semantic redaction; free-form text without matching credential
  patterns still needs caller discipline.
- **Actor model:** machine names and prefixes are rejected case-insensitively,
  but the prompt-identified local caller can still assert any human-looking name
  through CLI `--actor` or application `Actor`; there is no identity provider,
  authentication or cryptographic proof of human involvement.
- **Evidence references:** relational provenance IDs (task/event/experience/
  memory/knowledge/seed/activation) are checked against the database, but
  free-form `evidence_refs` strings are opaque and not DB-validated.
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
| Full PII scanning/redaction beyond shared credential/token heuristics | Not implemented | The shared `internal/privacy` gate covers credential-like keys and common token patterns at hooks and proposal creation; full PII detection or semantic redaction would require broader rules and was outside the minimal revision. |
| Authenticated human identity / identity provider | Not implemented | ALAYA is local-first with no authentication service; actor names remain caller-asserted and machine markers only block obvious accidental or spoofed machine labels. |
| Real Claude Code / Codex authenticated end-to-end run | Not executed | Not available in this test environment; no claim of Codex integration passing is made. |

## 11. Independent Review Follow-up

An independent reviewer reviewed commit `e3fe905` against the task requirements
and returned **FAIL** overall, while confirming that `gofmt`, `go vet`,
`go build`, `go test ./... -count=1` and `go test -race ./... -count=1` passed.
The review identified governance-boundary gaps that were fixed before this
report's follow-up commit:

1. **Actor spoofing:** `isHumanActor` now trims/lowercases and rejects exact or
   separator-prefixed machine markers (`llm`, `mcp`, `agent`, `runtime`,
   `system`, `assistant`, `bot`, `model`, `codex`, `claude`, `gpt`, `chatgpt`,
   `openai`, `anthropic`, `gemini`, `deepseek`, `copilot`, `llama`, `ai`), including empty
   actors; tests cover case/prefix variants and real pending L3 approval refusal.
2. **Seed classification trusted payload fields:** payload fields are now
   escalation-only; L2 requires database-verified provenance (`verifiedSeedProvenance`
   via `Tx.GetKnowledge`), with Knowledge only counting when `supported`/`validated`;
   the same check governs Runtime reject/retire; `all` is whole-token matched across
   name/description/disposition/applicability/expected_effect; tests cover candidate
   Knowledge exclusion, weak-source reclassification and ordinary words
   (`small`/`fallback`).
3. **Knowledge status escalation:** Runtime auto-validation now caps at
   `supported` and never emits `validated`; explicit human approval remains the
   only path recording `validated`. Tests cover explicit payload `validated`
   staying `supported` on the automatic path and succeeding via human approval.
4. **Missing audit evidence:** proposal preparation now merges proposal-level
   evidence refs with payload/provenance IDs (Experience evidence/source events;
   Memory source experiences/events; Knowledge evidence/source memories; Seed
   source experiences/knowledge; Evaluation evidence), and review/Seed lifecycle
   paths reuse stored proposal evidence; tests assert proposal/entity/audit
   `evidence_refs` including deferred MCP Memory proposals.
5. **Privacy gate:** shared `internal/privacy` rules gate proposal payloads,
   metadata and evidence refs with `ErrPrivacyRestricted` before persistence
   (approval re-checks stored proposals); hook redaction delegates to the same
   package. Tests cover credential content, credential metadata keys and
   credential-like proposal metadata.
6. **Minor fixes:** removed the post-commit `GetProposal` re-read; made L3 default
   reason explicit; added `proposal_id`, `actor_role`, `human_note` and
   `decision_note` to reserved metadata and stamped them after sanitization
   (including Seed adoption/retirement audit metadata); renamed
   `TestLLMCannotApproveRuntimeProposal` to `TestLLMCannotApprovePendingProposal`
   with a real pending L3 proposal; converted the adoption audit fixture to a real
   L3 candidate Seed.

Residual risks remain explicitly disclosed in §9–§10: heuristic credential/PII
coverage, English keyword/threshold high-impact detection, caller-asserted local
actor identity without authentication, free-form `evidence_refs` not
DB-validated, and intentionally unimplemented Memory merge/Knowledge stale/Seed
scheduler features. No schema migration or new dependency was introduced by the
follow-up.
