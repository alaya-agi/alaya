# ALAYA

**The cognitive layer for AI Agents.** ALAYA is a local-first cognitive architecture that helps existing AI Agents accumulate experiences, organize knowledge, form governed cognitive dispositions (Seeds), and carry useful context across sessions and tasks.

> Status: **Phase 1 (Project Foundation) — Done.** **Phase 2 — Core Domain & Lifecycle Event Protocol — Done.** **Phase 3 — Cognitive State — Done.** **Phase 4 — Cognitive Runtime — Done** (retrieval, context projection, Seed activation recording). **Phase 5 — MCP Server — Done**: `alaya serve` runs a stdio MCP server exposing seven tools — `alaya_get_context`, `alaya_submit_event`, `alaya_submit_experience`, `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`, `alaya_propose_learning` — as thin adapters over the same application services the CLI uses. MCP tools never directly approve, reject or adopt state, but Runtime governance policy may auto-apply ordinary L0–L2 proposals submitted through them; L3 or deferred proposals remain `pending` for human review, and the MCP response reports `accepted`, `pending` or `mixed`. **Phase 6 — Agent Integrations — Done**: `alaya hook claude` and `alaya hook codex` normalize Claude Code and Codex lifecycle hooks into observed events with redaction and capture-policy controls, the MCP server registration and hook configuration are documented below, and the portable Agent Skill lives at `skills/alaya/SKILL.md`. **Phase 7 — Cognitive Learning Loop — Done**: evaluation proposals (`kind` `experience` or `seed_contribution`) can be submitted through `alaya_propose_learning` and become immutable, evidence-backed evaluation records with conservative non-causal conclusions (`causal_status: not_established`); candidate Seeds are governed through `alaya seed adopt|reject|retire` (`candidate -> validated -> active` for adoption); and the Task A → Learning → Task B workflow is verified end to end against real SQLite. **Governance Model Revision — Done**: Runtime policy classifies cognitive changes at L0 (automatic), L1 (validated), L2 (supervised automatic evolution) and L3 (explicit human authorization), with every decision recorded in transitions/audit logs (see `docs/GOVERNANCE_REVISION_REPORT.md` and `docs/TECHNICAL_DECISIONS.md` D29); `runtime.max_context_items` / `runtime.max_context_tokens`, `capture.retention_days`, `governance.require_knowledge_review` and `governance.require_seed_approval` are enforced at runtime (D28/D29). Design details: [`docs/PHASE3_DESIGN.md`](docs/PHASE3_DESIGN.md), [`docs/PHASE4_DESIGN.md`](docs/PHASE4_DESIGN.md), [`docs/PHASE5_DESIGN.md`](docs/PHASE5_DESIGN.md), [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md), [`docs/PHASE7_DESIGN.md`](docs/PHASE7_DESIGN.md).
>
> Full product and technical specification: [`docs/mvp-design.md`](docs/mvp-design.md).

## Requirements

- **Go 1.26 or newer** (the pure-Go SQLite driver requires Go ≥ 1.26; with the default `GOTOOLCHAIN=auto` the Go command downloads the right toolchain automatically).
- No C compiler or CGO is needed — ALAYA builds as a single executable on Windows, macOS and Linux.

## Build

```bash
git clone git@github.com:alaya-agi/alaya.git
cd alaya

# build a local binary
go build -o bin/alaya ./cmd/alaya          # bin/alaya.exe on Windows

# optionally stamp release metadata
go build -trimpath \
  -ldflags "-X github.com/alaya-agi/alaya/internal/buildinfo.Version=0.1.0" \
  -o bin/alaya ./cmd/alaya

# or compile every package
go build ./...
```

## Install

```bash
# from the repository (installs into $(go env GOPATH)/bin, or GOBIN if set)
go install ./cmd/alaya
```

Make sure `$(go env GOPATH)/bin` is on your `PATH` (on Windows, `%USERPROFILE%\go\bin`).

## Quick Start

```bash
alaya version        # build information
alaya init           # create data directory, config.yaml, SQLite DB and apply migrations
alaya status         # runtime, config and database status
alaya doctor         # environment, file, SQLite and migration health checks
alaya config show    # effective configuration after defaults and overrides

alaya agent list     # agents materialized from lifecycle events
alaya session list   # sessions
alaya task list      # tasks (correlated from events)
alaya event list     # lifecycle events, most recent first

alaya proposal list                  # cognitive state proposals (newest first)
alaya proposal approve <id>          # human review: apply a pending L3/deferred proposal
alaya proposal reject <id>           # human review: reject without creating anything
alaya seed list                      # Seeds (auto-adopted L2 or pending/human-governed)
alaya seed inspect <id>              # Seed detail with provenance, transitions and audit history
alaya seed adopt <id>                # explicit human adoption: candidate -> validated -> active
alaya seed reject <id>               # reject a candidate Seed (candidate -> deprecated)
alaya seed retire <id>               # withdraw a Seed; retired is terminal
alaya evaluation list                # evidence-backed evaluation records (newest first)
alaya evaluation inspect <id>        # evaluation record with transitions and audit history

alaya memory search --query parser   # ranked Memory search (exact id/tag/metadata/status filters)
alaya knowledge search --query parser  # ranked Knowledge search (defaults to supported + validated)
alaya context build --task T --description "Fix parser bug"  # context projection; records Seed activations
alaya activation list                # recorded Seed activations (independent from Seed state)

alaya serve [--provider PROVIDER]    # run the MCP server over stdio (default provider: mcp)

alaya hook claude [--task-id ID]     # ingest a Claude Code hook payload from stdin (fail-open; --strict for testing)
alaya hook codex [--task-id ID]      # ingest a Codex hook payload from stdin

alaya backup create                  # consistent SQLite snapshot in <data dir>/backups/
alaya backup restore <file>          # restore into a missing database (stop other ALAYA processes first)
alaya backup restore <file> --replace  # explicitly overwrite an existing database (stop other ALAYA processes first)
```

Example (Windows, abbreviated):

```text
> alaya init
ALAYA initialized
  data directory: C:\Users\me\AppData\Roaming\alaya
  config file:    C:\Users\me\AppData\Roaming\alaya\config.yaml (created)
  database:       C:\Users\me\AppData\Roaming\alaya\alaya.db
  schema:         version 5 (applied 5)
  instance id:    5c2c2a7e-...
  initialized at: 2026-12-18T08:30:37Z

> alaya status
ALAYA status
  version:        0.1.0
  data directory: C:\Users\me\AppData\Roaming\alaya (default)
  config file:    C:\Users\me\AppData\Roaming\alaya\config.yaml (default, loaded)
  database:       C:\Users\me\AppData\Roaming\alaya\alaya.db (ok, 360.0 KiB)
  sqlite:         3.54.1 (journal: wal, foreign keys: on)
  schema:         version 5 (up to date)
  instance:       5c2c2a7e-... (initialized 2026-12-18T08:30:37Z)

> alaya doctor
[ OK ] config: loaded C:\Users\me\AppData\Roaming\alaya\config.yaml
[ OK ] runtime: windows/amd64, go1.26.0
[ OK ] data directory: C:\Users\me\AppData\Roaming\alaya is writable
[ OK ] database: connected to C:\Users\me\AppData\Roaming\alaya\alaya.db (SQLite 3.54.1, 360.0 KiB)
[ OK ] foreign keys: enforced on this connection
[ OK ] journal mode: wal
[ OK ] referential integrity: no foreign key violations
[ OK ] integrity: ok
[ OK ] migrations: schema version 5, up to date

doctor: 9 ok, 0 warning(s), 0 failed

> alaya event list --limit 2
ID                                    TYPE              AGENT    SESSION    TASK                                  RELIABILITY    OCCURRED_AT
0f5c0e1c-...                          prompt.submitted  agent-1  session-1  6a1f...                                observed       2026-02-01T10:02:00Z
...                                   task.started      agent-1  session-1  6a1f...                                observed       2026-02-01T10:01:00Z

> alaya backup create
Backup created
  file:           C:\Users\me\AppData\Roaming\alaya\backups\alaya-20260201T100500Z-1a2b3c4d.db
  schema version: 5 (up to date)
  size:           360.0 KiB
  integrity:      ok
```

Structured logs (slog, `level=INFO ...`) are written to **stderr**; command results go to **stdout**, so output can be piped safely.

## Commands

| Command | Purpose |
|---|---|
| `alaya version` | Print version, commit, build date and Go version |
| `alaya init` | Create data layout (`logs/`, `backups/`, `skills/`), write `config.yaml` if absent, create the SQLite database and apply pending migrations. Safe to repeat and concurrent-safe: existing config and data are kept |
| `alaya status` | Show config source, database state, SQLite settings and schema version. On an uninitialized data directory prints a hint and exits 0 |
| `alaya doctor` | Run checks: config, runtime, data directory writability, DB connection, foreign keys, journal mode, FK violations, `PRAGMA integrity_check`, migration state. Exits non-zero if any check fails |
| `alaya config show` | Print the effective configuration (defaults + file + overrides resolved to absolute paths) as YAML with source comments |
| `alaya agent list [--limit N] [--json]` | List agents materialized from events (oldest first) |
| `alaya session list [--agent ID] [--limit N] [--json]` | List sessions (most recent first) |
| `alaya task list [--agent ID] [--session ID] [--status STATUS] [--limit N] [--json]` | List correlated tasks; status ∈ active, completed, failed, aborted |
| `alaya event list [--agent ID] [--session ID] [--task ID] [--type TYPE] [--correlation ID] [--limit N] [--json]` | List lifecycle events, most recent occurrence first |
| `alaya proposal list [--status STATUS] [--type TYPE] [--limit N] [--json]` | List cognitive state proposals (types: experience, memory, knowledge, seed, evaluation; statuses: pending, accepted, rejected, superseded) |
| `alaya proposal approve <id> [--actor NAME] [--note TEXT] [--json]` | Human review of a pending proposal (L3/human-governed or deferred validation): validate provenance, create the entity, proposal transition and audit records in one transaction |
| `alaya proposal reject <id> [--actor NAME] [--note TEXT] [--json]` | Human review: reject a pending proposal and record the review without creating an entity |
| `alaya seed list [--status STATUS] [--origin TYPE] [--limit N] [--json]` | List Seeds (Seed proposals create candidates; Runtime policy auto-adopts low-risk L2 Seeds, while L3 candidates wait for human adoption; only `active` Seeds are projected) |
| `alaya seed inspect <id> [--json]` | Show a Seed with source provenance, transition history and audit log |
| `alaya seed adopt <id> [--actor NAME] [--note TEXT] [--json]` | Explicit human adoption of a candidate Seed: `candidate -> validated -> active` in one transaction with transitions and audit record; non-candidate/repeated adoption fails explicitly |
| `alaya seed reject <id> [--actor NAME] [--note TEXT] [--json]` | Reject a candidate Seed (`candidate -> deprecated`) without ever making it active; human actors may always reject, Runtime L2 policy only in the application service |
| `alaya seed retire <id> [--actor NAME] [--note TEXT] [--json]` | Withdraw any non-retired Seed to terminal `retired`; human actors may always retire and authorized Runtime L2 policy may retire low-risk Seeds; history is preserved and later context projections omit it |
| `alaya memory search [--query TEXT] [--id ID]... [--tag TAG]... [--status STATUS]... [--meta key=value]... [--limit N] [--json]` | Search Memories: all query units must match; defaults to `active`; includes provenance |
| `alaya knowledge search [--query TEXT] [--id ID]... [--status STATUS]... [--meta key=value]... [--limit N] [--json]` | Search Knowledge: all query units must match; defaults to `supported` and `validated`; includes provenance |
| `alaya context build --task ID --description TEXT [--context TEXT] [--agent ID] [--session ID] [--memory-limit N] [--knowledge-limit N] [--seed-limit N] [--max-chars N] [--json]` | Build a cognitive context projection and record applicable active Seed activations in one transaction |
| `alaya activation list [--seed ID] [--task ID] [--limit N] [--json]` | List recorded Seed activations, newest first |
| `alaya evaluation list [--task ID] [--experience ID] [--seed ID] [--activation ID] [--kind KIND] [--limit N] [--json]` | List evaluation records (`kind`: `experience`, `seed_contribution`), newest first, with exact filters |
| `alaya evaluation inspect <id> [--json]` | Show an evaluation record with its conclusion, `causal_status`, comparison details, transitions and audit log |
| `alaya serve [--provider PROVIDER]` | Run the MCP server over stdin/stdout (protocol on stdout, logs on stderr). `--provider` sets the source provider for MCP-submitted events (default `mcp`; use `claude-code` or `codex` to align with that provider's hooks). Requires an initialized database at the current schema version; exits when the client disconnects or on SIGINT/SIGTERM |
| `alaya hook claude [--strict] [--task-id ID]` | Normalize a Claude Code hook JSON payload from stdin and ingest it as an observed lifecycle event. Fail-open by default (errors on stderr, exit 0, stdout always empty); `--strict` returns errors for testing. `--task-id` (or `ALAYA_TASK_ID`) associates every event with an explicit task ID |
| `alaya hook codex [--strict] [--task-id ID]` | Normalize a Codex hook JSON payload from stdin and ingest it as an observed lifecycle event (same fail-open contract and explicit task association) |
| `alaya install <codex\|claude> [--agent-home DIR] [--command PATH] [--dry-run] [--force]` | Globally install MCP registration, lifecycle hooks, the embedded Agent Skill and managed cognitive-loop instructions for Codex or Claude Code. Existing configuration is merged, not replaced |
| `alaya backup create` | Write a consistent `VACUUM INTO` snapshot to `<data directory>/backups/alaya-<UTC timestamp>-<short id>.db` and verify it read-only |
| `alaya backup restore <file> [--replace]` | Validate the backup read-only, apply pending migrations to a staged copy, verify it, install it atomically and verify the restored database. Never overwrites an existing database without `--replace`: the no-replace install is an exclusive atomic hard-link operation with no rename fallback, and filesystems without hard links fail explicitly. Stop all ALAYA processes that have the target database open before restoring (maintenance operation) |

All inspection commands and `backup create` require an initialized database at the current schema version; otherwise they fail with an explicit hint to run `alaya init`.

Global flags (before the subcommand):

```bash
alaya --home /path/to/data init     # override the data directory
alaya --config /path/to/config.yaml status
```

Seed adoption, evaluation records and the Task A → Task B learning workflow are available through `seed adopt|reject|retire`, `proposal approve`, `evaluation list|inspect` and the Phase 5 MCP tools; see [Cognitive Learning Loop (Phase 7)](#cognitive-learning-loop-phase-7).

## Lifecycle Events (Phase 2)

- **Domain:** `Agent`, `Session`, `Task` and `Event` live in `internal/domain/{agent,session,task,event}` and depend only on the Go standard library.
- **Protocol:** `LifecycleEvent` carries event ID, protocol version (`1`), source provider, adapter identity, agent ID, session ID, task ID, event type, occurrence timestamp, observation timestamp, normalized JSON payload, raw provider event, correlation ID, idempotency key and reliability (`authoritative`, `observed`, `inferred`). Unknown event types are accepted and preserved verbatim.
- **Ingestion:** `EventIngestionService` validates required fields, normalizes timestamps to UTC (and an absent payload to `{}`), applies the raw-payload capture policy, correlates the event, and persists agent/session/task/event in one transaction. The normalized payload is always stored; the raw provider event is only retained when `capture.raw_payloads` is enabled (default `false`).
- **Idempotency:** callers may provide an idempotency key (≤ 512 characters); otherwise a deterministic SHA-256 key is derived from provider, adapter, agent, session, task, event type, occurrence time (UTC), correlation ID and **canonical JSON payload** — deliberately excluding event ID, observation time, reliability, metadata and raw provider event. Canonicalization (`event.CanonicalJSON`, standard library only) removes insignificant whitespace, sorts object keys, preserves array order, decodes/re-encodes strings so equivalent escapes match, and normalizes numbers to `<sign><digits>e<exponent>` without floating-point conversion (so `1`, `1.0`, `1e0` and `100e-2` are identical while distinct values and large integers stay distinct). Duplicate object keys are rejected at every nesting level with a deterministic error before map decoding, so ambiguous first/last-value behavior cannot change idempotency identity. The original normalized payload is stored unchanged, the raw provider event follows the existing `capture.raw_payloads` policy unchanged, and invalid JSON is still rejected by validation. `events.idempotency_key` is `UNIQUE`, so concurrent writers are arbitrated by the database. A duplicate returns the previously stored event with `Duplicate=true`; reusing an event ID for different content is an explicit conflict error.
- **Task correlation priority:** (1) explicit task ID → (2) correlation ID → (3) existing active task in the same session → (4) create a new task. Associations from rules 3 and 4 are marked inferred in the event metadata (`alaya.correlation.basis`, `alaya.association.reliability`); explicit IDs are explicit associations. Session-scoped events (`session.started`, `session.ended`) without an explicit task or correlation ID stay task-less. Conflicting task/session/agent ownership or a correlation ID mapping to multiple tasks is an error and rolls back — unrelated tasks are never merged.
- **Session lifecycle and out-of-order events:** lifecycle events are immutable and always preserved; the derived Session projection is deterministic and independent of event arrival order for any consistent event set. Inside the ingestion transaction, ingestion reads the occurrence times of all accepted events carrying the session ID, appends the current event, and recomputes the projection (`session.Session.ApplyProjection`) before inserting the event. `StartedAt` is the earliest occurrence time among all accepted events for the session (including non-lifecycle events), `EndedAt` is the earliest occurrence time among accepted `session.ended` events, and `Status` is `ended` once any `session.ended` is accepted (`active` otherwise). Tie-breaking is by occurrence time: the earliest session event wins `StartedAt` and the earliest ended event wins `EndedAt`. A late or stale `session.started` therefore never reopens an ended session; repeated `session.started`/`session.ended` events with distinct identities stay in history and only tighten the earliest boundaries (exact redeliveries still deduplicate by idempotency key), and equal timestamps are accepted (a zero-duration session has `StartedAt == EndedAt`). Contradictory occurrence orders are rejected explicitly rather than silently discarded: if any accepted `session.started` occurred after any accepted `session.ended` (`max(started) > min(ended)`), ingestion fails with `lifecycle.ErrSessionLifecycleConflict` wrapping `session.ErrLifecycleConflict` and rolls back the transaction, so the conflicting event is not persisted. Projection updates and event insertion share the same transaction (an event whose session ID is resolved from an existing task updates the projection in that transaction too). `ObserveStarted`/`ObserveEnded` remain monotonic single-event helpers for direct callers (`ObserveEnded` also keeps the earliest end). Task terminal-state behavior: the first recorded terminal state and its timestamp win, and stale non-terminal or later terminal events never regress a completed/failed/aborted task.
- **CLI inspection:** `agent list`, `session list`, `task list`, `event list` reuse the application query service and support `--json`.

## Cognitive State (Phase 3)

- **Entities:** `Experience`, `Memory`, `Knowledge` and `Seed` live in `internal/domain/{experience,memory,knowledge,seed}` (standard library only); proposals, transitions and audit records live in `internal/domain/governance`.
- **Provenance is mandatory:** an Experience must cite at least one Event; a Memory must cite at least one Experience; Knowledge must cite evidence references; a Seed must cite at least one Experience or Knowledge item. Provenance is stored in relational join tables with foreign keys and stable positions. Seed lineage IDs are validated against existing Seeds when a proposal is applied.
- **Governance policy (L0–L3):** `internal/application/cognitive/governance.go` contains a small trusted Runtime evaluator (policy version `governance-revision-v1`). Defaults: Experience/Evaluation `L0`; ordinary Memory `L0`; ordinary Knowledge `L1`; local low-risk Seed `L2`; high-impact Seed `L3`; unknown types `L3`. Memory/Knowledge payloads containing protected-policy phrases (`security policy`, `permission policy`, `access control policy`, `governance policy`, `permission boundary`) are `L3`. Seed payload fields are escalation signals only: confidence `< 0.4`, maturity `< 0.2`, fewer than 2 unique declared provenance sources, or any of `name`/`description`/`disposition`/`applicability`/`expected_effect` containing the whole token `all` or the substrings `global`/`security`/`permission`/`irreversible` force `L3`. L2 additionally requires database-verified provenance at execution time: at least 2 distinct existing source Experiences and/or Knowledge items whose Knowledge sources are `supported` or `validated` (candidate/rejected/deprecated Knowledge does not count), and the same database check applies to Runtime Seed rejection/retirement. `governance.require_seed_approval: true` forces every Seed to `L3`.
- **Automatic application versus review:** `CreateProposals` validates payloads, privacy restrictions and (for an explicit `source_task_id`) the task up front, stores each proposal with its creation transition/audit, then applies L0–L2 in the same transaction: Experience/Memory/Evaluation are created directly; Knowledge is validated by Runtime to `candidate` when confidence `< 0.7` or evidence/source-Memory provenance is missing, otherwise `supported` (Runtime never self-promotes Knowledge to `validated`; explicit `rejected`/`deprecated` are preserved; only explicit human approval can record `validated`). L2 Seeds are created as candidates and immediately admitted `candidate -> validated -> active`. L3 proposals remain pending for human review. Missing provenance references defer only that proposal (`pending`, audit `proposal.validation_deferred`, metadata `decision_status=deferred`); invalid or privacy-restricted payloads roll back the whole batch. `alaya proposal approve/reject` are human-only: approval validates the typed payload and every referenced record in one transaction, creates the entity, marks the proposal `accepted`/`reviewed_at`, and records proposal + entity transitions and audit logs; rejection records the transition/audit and creates nothing. Rejected or accepted proposals cannot be reviewed again.
- **Reserved metadata and audit:** caller/LLM metadata keys `governance_level`, `policy_version`, `decision_reason`, `evidence_refs`, `decision_status`, `proposal_id`, `actor_role`, `human_note` and `decision_note` are removed and stamped only by Runtime. Transitions and audit logs record actor, trigger, previous/new state, decision reason, governance level, policy version and evidence references; payload/provenance evidence IDs (Experience evidence/source events, Memory source experiences/events, Knowledge evidence/source memories, Seed source experiences/knowledge, Evaluation evidence) are merged with proposal-level refs and deduplicated into governance/audit metadata without mutating entity provenance fields. Seed adoption/withdrawal also carries the originating proposal evidence, `proposal_id` and actor role.
- **Privacy gate:** shared credential detection/redaction rules live in `internal/privacy` and are used by both hook ingestion and cognitive proposal creation. Proposal payloads, metadata or evidence refs containing credential-like keys or token patterns fail with `ErrPrivacyRestricted` before persistence (no proposal, transition, audit or entity is written); this is a heuristic gate, not full PII detection.
- **Seed proposals and lifecycle:** a Seed payload cannot carry a `status` field; every Seed proposal first creates a `candidate` Seed (strength, confidence and maturity are independent `[0,1]` scores). Under default policy, L2 candidates with database-verified provenance are automatically adopted after creation; L3 or unverified-provenance candidates remain `candidate` until a human approves the proposal and explicitly adopts the Seed (`alaya seed adopt`). Candidate → active remains forbidden at the domain layer (candidate → validated → active). Runtime may reject/retire only database-verified L2 Seeds; L3 rejection/retirement requires a human actor. Activation remains contextual and never proves causal contribution.
- **Payloads are strict:** unknown fields and trailing data are rejected; `confidence`/`strength`/`maturity` must be between 0 and 1. Memory defaults to `active` when no status is supplied and preserves explicit `archived`/`superseded`; Knowledge status is assigned by Runtime validation as described above.
- **Migration `0003`:** adds `experiences`, `memories`, `knowledge`, `seeds`, `proposals`, `cognitive_transitions`, `audit_logs` and their provenance join tables, CHECK constraints and indexes. `0001`/`0002` remain immutable. `seed_activations` arrived in Phase 4 (migration `0004`); `beliefs` remains deferred to later phases.
- **Known limits:** proposal creation is available through the MCP tools `alaya_submit_experience` and `alaya_propose_learning` (Phase 5) and the application service `app.Runtime.Cognitive()`, but there is no direct CLI command to create proposals; Seed adoption/rejection/retirement and evaluation records were delivered in Phase 7; Memory has no content-level deduplication/merge beyond existing normalization and lifecycle statuses; Knowledge has no separate conflict/stale status; actor identity in the local CLI/application is caller-asserted (`--actor` / `Actor`) and there is no authentication provider; privacy gating uses shared credential/token heuristics and does not scan all PII; free-form `evidence_refs` strings are not DB-validated (relational provenance IDs are); no belief runtime; macOS/Linux remain cross-compile-only in verification. See [`docs/PHASE3_DESIGN.md`](docs/PHASE3_DESIGN.md) and [`docs/GOVERNANCE_REVISION_REPORT.md`](docs/GOVERNANCE_REVISION_REPORT.md).

## Cognitive Runtime (Phase 4)

- **Retrieval:** `SearchMemories` and `SearchKnowledge` (also via `memory search` / `knowledge search`) support exact ID lookup, exact tag matching (all requested tags), metadata `key=value` filters, status filters and full-text queries. Query text is split into lowercase letter/digit units plus overlapping 2-rune Han bigrams; all units must match. Candidates come from SQLite FTS5 `trigram` indexes (`MATCH` for units ≥ 3 runes, `LIKE ... ESCAPE` for shorter units such as Chinese bigrams). Ranking is deterministic rule-based: exact ID `1.0`, otherwise `0.8 × unit coverage + 0.2` phrase bonus (tag-only retrieval: `0.8`), rounded to 4 decimals, ordered by relevance DESC, `created_at` DESC, ID ASC. Defaults: Memories `active` only; Knowledge `supported`/`validated` (or `validated` only when `governance.require_knowledge_review` is `true`; explicit `--status` filters still win); limit 10 (max 100). Every hit carries its provenance.
- **Context projection:** `BuildContext` (also via `context build`) requires `task_description` and accepts an optional `task_id` (plus optional working context/agent/session). If `task_id` is omitted, it allocates a UUIDv4 and returns it in `CognitiveContext{task_id, agent_id, session_id, memories, knowledge, seeds, constraints, uncertainties, generated_at}`; callers reuse that ID for later calls in the same task, and each omitted call allocates a new ID. Memories/Knowledge use OR matching over description units with minimum relevance `0.25`; Knowledge uses `supported`/`validated` by default (`validated` only when `governance.require_knowledge_review` is enabled).
- **Seed activation:** only `active` Seeds are considered. Applicability terms (whitespace/punctuation split of `applicability`; empty means broadly applicable) must match the task text; `relevance = 0.6 × applicabilityFit + 0.4 × textOverlap` and `activation = relevance × (0.4·strength + 0.3·confidence + 0.3·maturity)` are distinct values, rounded to 4 decimals; Seed sorts by activation DESC, relevance DESC, `created_at` DESC, ID ASC. Seeds are never modified (no counters); each projected Seed gets a `seed_activations` row via one transaction and its `activation_id` in the projection; repeated builds append new activations.
- **Limits & transparency:** built-in defaults are 5 Memories / 5 Knowledge / 3 Seeds per build; `runtime.max_context_items` (default 20; `0` = no additional total cap) caps the total projected items across all three sections, and `runtime.max_context_tokens` (default 8000; `0` = built-in 4000-rune fallback) sets the default projected text budget, conservatively enforced in runes (a token spans at least one rune). Explicit CLI flags (`--memory-limit`, `--knowledge-limit`, `--seed-limit`, `--max-chars`) or request fields override those defaults; per-section max is 50 and budget max is 100000 runes. Items are admitted in section order Memories → Knowledge → Seeds by rank; items skipped by the total item cap or budget are reported in `uncertainties`, and Seeds beyond the cap are neither projected nor activated. Uncertainties also note that Seed activation is contextual (not causal contribution), low Seed maturity (`< 0.5`) and non-`validated` Knowledge. `constraints` stays empty (no authoritative constraint store yet).
- **Migration `0004`:** adds `seed_activations` (CHECK scores in `[0,1]`, FK to `seeds`) and rebuildable FTS5 trigram tables `memory_fts`/`knowledge_fts` with insert/update/delete sync triggers and backfill. `0001`–`0003` remain immutable. See [`docs/PHASE4_DESIGN.md`](docs/PHASE4_DESIGN.md) for schemas, formulas and the test matrix.

## MCP Server (Phase 5)

`alaya serve` runs the ALAYA MCP server over stdin/stdout using the official Go SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1). Register it in an MCP client, for example:

```json
{
  "mcpServers": {
    "alaya": {
      "command": "alaya",
      "args": ["serve", "--provider", "claude-code"]
    }
  }
}
```

Tools (all structured inputs/outputs with provenance; tool errors surface as explicit `isError` results):

| Tool | Purpose |
|---|---|
| `alaya_get_context` | Build the task context projection (Memories, Knowledge, applicable active Seeds, uncertainties). Records Seed activation rows. `task_id` is optional: omit it for a new task to allocate a UUIDv4, then reuse the returned ID within that task |
| `alaya_submit_event` | Submit a lifecycle event through the idempotent ingestion service. Source provider is configured by `alaya serve --provider` (default `mcp`; adapter `alaya-mcp`), reliability is `observed`; the response `event.id` is the Event ID. Optional `idempotency_key` makes retries safe |
| `alaya_submit_experience` | Submit an Experience proposal. `source_event_ids` is required and must contain Event IDs returned by `alaya_submit_event`; `evidence_refs` is free-form and is never converted into Event IDs. This tool does not accept `agent_id`. Normally auto-applied at L0; missing provenance defers it as pending with `decision_status`/`decision_reason`; `confidence` defaults to `0.5` |
| `alaya_search_memory` | Ranked Memory search with provenance (default status `active`, limit 10) |
| `alaya_search_knowledge` | Ranked Knowledge search with provenance (default statuses `supported`/`validated`, limit 10) |
| `alaya_list_seeds` | List Seeds with optional `query`, `status` and `limit` filters |
| `alaya_propose_learning` | Submit Memory/Knowledge/Seed/Evaluation proposals in one transaction; Runtime policy auto-applies authorized L0–L2 and leaves L3/deferred proposals pending; aggregate status is `accepted`, `pending` or `mixed`, and each proposal reports `decision_status`, `decision_reason` and `governance_level` |

Notes:

- Protocol messages use **stdout** only; structured logs go to stderr. The command fails with the standard hints when the database is uninitialized or migrations are pending.
- No MCP tool approves, rejects, adopts or retires proposals or Seeds, and there is no raw database access tool. MCP submission goes through the same Runtime policy as other callers, so ordinary L0–L2 proposals may be applied automatically; explicit human review and Seed adoption stay in the CLI/application (`alaya proposal approve/reject`, `alaya seed adopt/reject/retire`).
- `alaya_get_context` is additive: it records `seed_activations` rows just like `context build`; Seed rows are never modified.
- **Task ID lifecycle:** Task ID is an internal correlation identifier, not a user-supplied task field. A new task calls `alaya_get_context` without `task_id`, saves the returned UUIDv4, and reuses it for later `alaya_get_context`, `alaya_submit_event`, `alaya_submit_experience` and `alaya_propose_learning` calls. Each omitted call allocates a new ID; explicit `task_id` preserves an existing task or resumes it.
- Events submitted through the generic tool use the server's configured source provider. The default is `mcp`; use `--provider claude-code` or `--provider codex` when pairing MCP with that provider's hooks so both paths can share the same agent identity without a provider conflict.
- **ID contract:** Task, Session, Event, Experience and Proposal IDs are distinct. `alaya_submit_event` returns the Event ID; an accepted `alaya_submit_experience` returns the Experience ID; accepted `alaya_propose_learning` Memory/Knowledge IDs are the entity IDs. Memory `source_experience_ids` require Experience IDs, Knowledge `source_memory_ids` require Memory IDs, and `evidence_refs` is never a substitute for either. Deferred/pending proposals are not existing entities.

## Agent Integrations (Phase 6)

ALAYA integrates with Claude Code and Codex through three complementary mechanisms: **MCP** (`alaya serve`, tools), **lifecycle hooks** (automatic event capture through `alaya hook claude` / `alaya hook codex`) and the portable **Agent Skill** (`skills/alaya/SKILL.md`). The Skill loads the static default persona from `skills/alaya/SOUL.md`; Memory, Knowledge and Seed represent accumulated cognition, while Governance remains Runtime-controlled. `SOUL.md` is frozen for Phase 9, and persona compliance is behavioral guidance, not a security boundary.

### One-command installation

After `alaya init`, install the global integration for one Agent:

```bash
alaya install codex
alaya install claude
```

The installer uses the current ALAYA executable's absolute path and the default Agent home. For Codex it safely merges `~/.codex/config.toml` and `~/.codex/hooks.json`, copies the embedded Skill to `~/.codex/skills/alaya`, and adds a managed cognitive-loop block to `~/.codex/AGENTS.md` (or `AGENTS.override.md` when that file exists). For Claude it safely merges `~/.claude.json` and `~/.claude/settings.json`, copies the Skill to `~/.claude/skills/alaya`, and adds the managed block to `~/.claude/CLAUDE.md`.

Use `--dry-run` before writing, `--agent-home <parent-home>` for a non-default Agent home, `--command <alaya-path>` when the executable should not be the currently running binary, and `--force` to replace a modified Skill or differing Claude MCP entry. Existing hook groups, MCP entries and user instructions are preserved. Codex still requires hook trust review in `/hooks`.

### Claude Code

The automatic command is preferred:

```bash
alaya install claude
```

Manual equivalent:

Register the MCP server and install the Skill:

```bash
claude mcp add --transport stdio alaya -- alaya serve --provider claude-code
mkdir -p ~/.claude/skills && cp -r skills/alaya ~/.claude/skills/
```

Add ALAYA hooks to `~/.claude/settings.json` (or `.claude/settings.json` for one project):

```json
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "SessionEnd": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "PostToolUse": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "PostToolUseFailure": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "SubagentStart": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "SubagentStop": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "PreCompact": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}],
    "PostCompact": [{"hooks": [{"type": "command", "command": "alaya hook claude"}]}]
  }
}
```

### Codex

The automatic command is preferred:

```bash
alaya install codex
```

Manual equivalent:

Register the MCP server:

```bash
codex mcp add alaya -- alaya serve --provider codex
```

or add to `~/.codex/config.toml`:

```toml
[mcp_servers.alaya]
command = "alaya"
args = ["serve", "--provider", "codex"]
```

Add hooks to `~/.codex/hooks.json` (`$CODEX_HOME/hooks.json`):

```json
{
  "description": "ALAYA lifecycle capture",
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "SessionEnd": [{"hooks": [{"type": "command", "command": "alaya hook codex", "timeout": 3}]}],
    "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "PreToolUse": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "PostToolUse": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "SubagentStart": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "SubagentStop": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "PreCompact": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "PostCompact": [{"hooks": [{"type": "command", "command": "alaya hook codex"}]}],
    "Interrupt": [{"hooks": [{"type": "command", "command": "alaya hook codex", "timeout": 3}]}]
  }
}
```

Codex requires reviewing and trusting non-managed hooks in `/hooks` before they run. Place the Skill directory according to your Codex setup (the same portable `skills/alaya/SKILL.md` file). If `alaya` is not on the agent's PATH, use its absolute path in the hook command; for a non-default data directory pass `--home <dir>` to the hook command or set `ALAYA_HOME`.

**Verification status:** Claude Code 2.1.346 has passed real local Windows integration verification. A P8.1 readiness probe on Claude Code 2.1.353 also verified MCP tool discovery, `alaya` Skill loading, core hook capture and accepted Experience submission (see [`docs/PHASE8_OPERATIONAL_READINESS.md`](docs/PHASE8_OPERATIONAL_READINESS.md)). Codex 0.179.0-alpha.5.1 has passed MCP registration/discovery only; its isolated `codex exec` authentication is still an open integration-verification item, so real Codex task execution, lifecycle capture and learning-loop behavior are not yet claimed.

### Hook behavior and capture policy

- **Normalization:** `alaya hook claude` / `alaya hook codex` read one JSON hook payload from stdin and emit an observed `LifecycleEvent` (provider `claude-code` / `codex`, adapter `claude-hooks` / `codex-hooks`, agent `claude-code` / `codex`) through the shared ingestion service, so idempotency, session/task correlation and storage are the same as for MCP/CLI events. The mapping table is in [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md).
- **Explicit task association:** pass `--task-id <id>` (or set `ALAYA_TASK_ID`, or include the reserved `alaya_task_id` input field) so hook events join the same Task ID used by `alaya_submit_event`, `alaya_submit_experience` and `alaya_propose_learning`. The event and task metadata record `alaya.task.id_source` (`hook_option` or `hook_input`) and `alaya.task.origin` (`explicit`). On Claude `TaskCreated`/`TaskCompleted`, the provider's `task_id` remains `provider_task_id` and is not mistaken for an ALAYA Task ID. Without an explicit ID, task boundaries remain inferred from prompt/Stop events and session correlation.
- **Fail-open hooks:** errors go to stderr and the command exits 0 so an agent hook never disrupts the agent; stdout is never written (Claude Code injects stdout from some hook events as context). `--strict` returns errors (non-zero exit) for manual testing.
- **Capture flags:** `capture.events: false` disables hook ingestion; `capture.tool_details: false` (default) omits `tool_input`, `tool_response` and `error` from normalized payloads and raw events (including `StopFailure` `error`); `capture.raw_payloads: false` (default) discards the redacted raw event during ingestion. `capture.retention_days: N` (default `0` = disabled) clears stored `raw_event` payloads on events created more than N days ago inside the ingestion transaction; normalized events, payloads and provenance are always preserved.
- **Redaction before persistence:** sensitive keys (`authorization`, `cookie`, `password`, `secret`, `token`, `api_key`, access/private key and credential names; camelCase and `authorization_*` variants included) are replaced with `[REDACTED]`, and common token formats (Bearer/Basic authorization, `sk-…`, `ghp_…`, `AKIA…`, URL credentials, `password=…` and other key/value assignments of any length) are scrubbed inside free text. Free-form text that does not match these patterns is not redacted; disable event capture or tool details for stricter privacy.
- **Deduplication:** tool, prompt, stop/interrupt and subagent events use provider-stable ids (`tool_use_id`, `prompt_id`/`turn_id`, `agent_id`, `task_id`) for idempotent retries; `SessionStart`, `SessionEnd`, compaction and unknown events have no provider id and are stored per invocation.
- **Limits:** `alaya install` writes configuration but does not make an Agent trust non-managed hooks (Codex still requires `/hooks` review); adapters are fixture-tested and the real agents are not run in CI; Claude Code 2.1.346 is real-environment verified (MCP tools, lifecycle capture, governed Seed adoption, Task B context activation and fail-open behavior — see `docs/FINAL_ACCEPTANCE_REPORT.md`); Codex 0.179.0-alpha.5.1 has registration/discovery verification only because isolated `codex exec` could not authenticate, so real Codex task execution and lifecycle capture are not claimed; Codex hooks require trust review and can be disabled by policy; unknown/future hook events are tolerated as `<provider>.hook.<name>`; without an explicit task ID, ALAYA task boundaries are inferred from prompt/Stop events and session correlation.

## Cognitive Learning Loop (Phase 7)

- **Evaluation records:** `internal/domain/evaluation.Record` is an immutable, evidence-backed evaluation with `kind` `experience` (evaluates a completed task/Experience) or `seed_contribution` (evaluates observable behavior around a recorded Seed activation), task/context snapshots, `observed_behavior`, `task_outcome`, required `evidence_refs`, `has_comparison` plus comparison text/task reference, and a conservative `conclusion` (`inconclusive`, `not_attributed`, `consistent_with_comparison`, `inconsistent_with_comparison`). `causal_status` is always `not_established`: activation or a later success never proves causal contribution, comparison-based conclusions require a real comparison, and `causal_status` is rejected in proposal payloads. Evaluations never modify Seed scores/status or activation rows.
- **Evaluation proposals:** `alaya_propose_learning` accepts proposal `type: "evaluation"` (payload `kind`, `task_id`, optional `experience_id`, `seed_id`, `seed_activation_id`, comparison fields, `evidence_refs`, `task_outcome`, `conclusion`). Runtime classifies Evaluation as `L0`, so it is normally auto-applied when created; if referenced records are missing it remains pending (`decision_status=deferred`) for human `alaya proposal approve`, which validates references in one transaction, creates the evaluation record, and records proposal/evaluation transitions and audit logs (`evaluation.created`). Missing or mismatched references (e.g. an activation belonging to another Seed/task) roll back the auto-application and leave the proposal pending. `alaya evaluation list/inspect` expose records, filters and history.
- **Seed adoption workflow:** a Seed proposal initially creates a `candidate` (never projected or activatable in that state). Under the default policy, low-risk `L2` candidates with database-verified trusted provenance are adopted automatically in the proposal transaction (`candidate -> validated -> active` with both transitions, `seed.adopted` audit, and governance metadata). A high-impact or unverified-provenance `L3` Seed proposal remains pending; after human `alaya proposal approve` creates the candidate, `alaya seed adopt <id>` (human-only) explicitly moves `candidate -> validated -> active`. `alaya seed reject <id>` moves `candidate -> deprecated`; `alaya seed retire <id>` moves any non-retired Seed to terminal `retired`. Human actors may always reject/retire; the trusted Runtime actor may reject/retire L2 Seeds only when the same database-verified provenance check passes, and L3 Seeds require a human actor. Each status update is guarded by the expected previous status, so repeated, stale or concurrent adoption/rejection/retirement fails explicitly (`seed: invalid status transition`) and leaves history unchanged. Adoption never changes Seed strength/confidence/maturity or provenance; no MCP tool can adopt a Seed, `governance.require_seed_approval: true` forces every Seed to L3 human review (default `false`), and `governance.require_knowledge_review` restricts default Knowledge search and context projection to `validated` Knowledge when `true`.
- **Learning chain:** Task A events → Experience proposal (L0 auto) → evaluation record (L0 auto) → Memory/Knowledge/Seed proposals (Seed proposal metadata may reference the evaluation ID) → candidate Seed (L2 auto-adopted or L3 human-approved + human-adopted) → Task B in a new session retrieves Memory/Knowledge and projects/activates the active Seed → new Experience and `seed_contribution` evaluation with comparison evidence. Retrieval (`memory search`/`knowledge search`) never records activations; `context build`/`alaya_get_context` records an independent `seed_activations` row, and later evaluations reference that activation without mutating it. Activation or adoption never proves causal contribution.
- **Proposal/entity ID continuity:** an accepted proposal's returned `id` is also the created cognitive entity's ID (both for Runtime L0–L2 application and explicit human approval), so an MCP caller can chain Experience → Memory → Knowledge → Seed provenance and reference `experience_id` without database access.
- **Migration `0005_learning_loop.sql`:** adds `evaluations` (FKs to tasks/experiences/seeds/seed_activations, kind/comparison/conclusion/causal CHECKs, indexes) and rebuilds `proposals`, `cognitive_transitions` and `audit_logs` to permit the `evaluation` type while preserving every row and index; `0001`–`0004` remain immutable.
- **Limits:** comparison support is declarative/reference-checked (no statistical or causal inference); evaluation records are append-only with no update/supersede workflow; no background Seed monitoring/sampling or score recalculation (Runtime L2 retirement is exposed through the application service but has no scheduler); proposal creation remains available through MCP/application services (no CLI create command); proposal-creating MCP tools have no idempotency key; each context build appends a new activation row; migration `0005` rebuilds three tables in one transaction. See [`docs/PHASE7_DESIGN.md`](docs/PHASE7_DESIGN.md) and [`docs/GOVERNANCE_REVISION_REPORT.md`](docs/GOVERNANCE_REVISION_REPORT.md) for details.

## Backup and Restore

- `alaya backup create` uses SQLite's `VACUUM INTO`, producing a consistent single-file rollback-journal snapshot even while the database is open, then verifies it read-only (`PRAGMA integrity_check`, `PRAGMA foreign_key_check`, migration status).
- `alaya backup restore <file>` verifies the backup read-only, copies it to a staged file next to the target, applies pending migrations to the staged copy, folds it to `journal_mode=DELETE`, verifies the staged copy, installs it atomically, and verifies the restored target again. Any failure before installation leaves the existing database and its sidecar files untouched, and staged temporary files are always removed.
- **No-replace installation is exclusively atomic.** Without `--replace` (or when the target did not exist when restore began), the verified staged file is installed with `os.Link`, which atomically fails if the destination already exists. There is deliberately no `Stat` + `Rename` fallback: `os.Rename` replaces an existing destination and would reintroduce a TOCTOU overwrite race. Concurrent no-replace restores to the same target therefore let exactly one succeed; all others fail with `backup.ErrTargetExists`. If the target filesystem cannot create hard links, restore fails explicitly with `backup.ErrExclusiveInstallUnsupported` (the CLI prints a hint) and nothing is installed.
- **Explicit replace:** with `--replace` and an existing target, restore atomically replaces the file with `os.Rename`, then removes stale `-wal`/`-shm`/`-journal` sidecars belonging to the previous database. Restoring to a missing target next to orphaned sidecar files is refused before anything is touched, because replaying a stale WAL/journal against the new file would corrupt it.
- **Maintenance requirement:** restore is a maintenance operation — stop every ALAYA process (and any other process) that has the target database open before running it. Restore does not lock out or coordinate with other processes. Observed behavior on Windows: with another connection/SQLite handle holding the target open (the same kind of OS-level file handle another ALAYA process would hold), `--replace` fails with an access-denied rename error (`TestRestoreReplaceWhileTargetOpen`) and the old database remains byte-for-byte intact and usable; on Unix-like systems the rename may succeed while the old process keeps the old file and can still write stale WAL/SHM sidecars beside the restored database, so stopping all processes first is mandatory.
- **Known limitations:** restore requires hard-link support for no-replace installs (otherwise pass `--replace` explicitly or choose another target path); backups are local files on the same disk with no automatic backup retention/rotation or point-in-time WAL archiving (distinct from `capture.retention_days`, which only clears raw provider payloads older than the configured window); restore is not coordinated with running processes; rows written before the canonical-JSON fix keep their old derived idempotency keys (no rekey migration; fresh events use canonical keys).

## Configuration

Default location of `config.yaml`:

- **Windows:** `%AppData%\alaya\config.yaml` (resolved with `os.UserConfigDir()`)
- **macOS / Linux:** `~/.alaya/config.yaml`

Generated default:

```yaml
version: 1
data:
  directory: ~/.alaya          # absolute path on Windows
storage:
  driver: sqlite
  path: alaya.db               # relative to the data directory
  busy_timeout: 5000           # milliseconds
runtime:
  max_context_items: 20        # total projected items across sections; 0 = no extra total cap
  max_context_tokens: 8000     # default projected text budget (conservatively counted in runes); 0 = 4000 fallback
capture:
  events: true
  tool_details: false
  raw_payloads: false
  retention_days: 0            # clear raw_event older than N days during ingestion; 0 = no automatic deletion
governance:
  require_seed_approval: false       # true = force every Seed to L3 human review; false = Runtime L2 risk policy
  require_knowledge_review: false    # true = default Knowledge search/projection uses validated only
logging:
  level: info                  # debug | info | warn | error
  format: text                 # text | json
```

Resolution rules:

- **Data directory:** `--home` > `ALAYA_HOME` > `data.directory` > OS default.
- **Config file:** `--config` > `ALAYA_CONFIG` > `<data directory>/config.yaml`.
- **Everything else:** config file > built-in defaults.
- `~` expands to your home directory. Relative `data.directory` resolves against the config file's directory; relative `storage.path` resolves against the data directory.
- Unknown keys, unsupported versions, invalid values or **multiple YAML documents** are rejected with an explicit error naming the config file and every problem found (a trailing empty document such as a final `---` is tolerated). Both boolean values of `governance.require_seed_approval` are accepted: `false` (default) uses Runtime risk policy (L2 local low-risk auto-adoption, L3 human authorization), while `true` forces every Seed proposal/adoption to L3 human review.
- `alaya init` never overwrites an existing config file, even when several `init` processes run concurrently: the default config is published atomically and exactly one process reports it as created.

Data directory layout:

```text
<data directory>/
├── config.yaml
├── alaya.db          (+ SQLite -wal / -shm files while open)
├── backups/          alaya-<timestamp>-<id>.db snapshots
├── logs/
└── skills/
```

## Development

```bash
go fmt ./...
go vet ./...
go test ./...
go build ./...
```

GitHub Actions CI (`.github/workflows/ci.yml`) runs on pushes and pull requests: `gofmt -l .` gate, `go vet ./...`, `go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`, and CGO-free cross-compilation for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64.

Tests never touch your real profile: config/CLI tests inject temp home/config directories and every CLI test passes `--home` (or `ALAYA_HOME`) pointing into `t.TempDir()`. SQLite tests run against real database files in temp directories (no mocks), including migration upgrades from `0001` to `0005`, idempotent and concurrent event ingestion across connections, out-of-order/duplicate session lifecycle events, deterministic projection across repeated events and ingestion orders, conflict rollbacks, canonical-JSON idempotency (including duplicate object keys at every nesting level), proposal creation/review transactions (strict payloads, missing provenance deferral, invalid-payload rollbacks, concurrent approval, pending-only updates), Seed provenance inspection, Phase 4 retrieval/context/activation behavior (FTS5 and Chinese bigram matching, ranking, metadata/tag/status filters, applicability and activation formulas, projections with provenance/uncertainties, character budgets, independent activation recording, migration `0004` trigger sync and constraints), exclusive no-replace restore (including concurrent restores, unsupported hard-link filesystems, orphan sidecars, concurrent-creation races and failures preserving the existing database and sidecars), replace-mode sidecar cleanup, backup/restore round trips, Phase 5 MCP behavior (tool schemas/annotations, all seven tools over the SDK in-memory transport against real SQLite, batch proposal atomicity, Seed query filtering, and `alaya serve` end-to-end over injected stdin/stdout pipes with SDK client plus uninitialized/pending-migration guards), and Phase 6 hook behavior (Claude Code/Codex fixture normalization, redaction and capture flags, idempotent retries, fail-open/strict error paths, pending-migration guard, and the Skill document). Runtime tests run on Windows; macOS and Linux builds are verified by cross-compilation only (windows/amd64, darwin/arm64, linux/amd64 and linux/arm64 all cross-compile), which is not runtime verification. Phase 7 adds domain evaluation validation, migration `0004 -> 0005` row/index/checksum/CHECK/FK upgrade tests, application tests for evaluation proposals/approval/reference rollback, Seed adoption/rejection/retirement governance and concurrent adoption, evaluation/activation independence, MCP `evaluation` proposal handling, CLI review/history commands and guards, and the Task A → Learning → Task B end-to-end acceptance test with measured context differences. The governance revision adds L0–L3 classification tests, Knowledge evidence threshold and provisional-state tests (Runtime caps auto-validated Knowledge at `supported`), high-impact Seed human-authorization tests, database-verified Seed provenance and token-aware scope tests, reserved governance metadata forgery tests (including `proposal_id` and actor-role keys), duplicate-provenance counting, Runtime L2 retirement vs L3 denial, explicit Memory status preservation/retrieval, privacy-restricted proposal rejection for payload/metadata credentials, payload-evidence governance audit tests, and reserved-policy phrase classification.

Final delivery evidence, the exact real-environment limits, and the acceptance matrix are recorded in [`docs/FINAL_ACCEPTANCE_REPORT.md`](docs/FINAL_ACCEPTANCE_REPORT.md); governance revision evidence is in [`docs/GOVERNANCE_REVISION_REPORT.md`](docs/GOVERNANCE_REVISION_REPORT.md). ALAYA is a local-first cognitive layer for AI Agents that accumulates experience, organizes cognitive state, provides task-relevant context, and supports governed cognitive evolution. Autonomy is bounded by Runtime policy and human authorization at L3, and ALAYA does not claim causal learning has been established.

Repository layout:

```text
cmd/alaya/                     CLI entry point (signal context, exit handling)
internal/app/                  composition root and runtime lifecycle
internal/buildinfo/            version metadata
internal/cli/                  Cobra commands: lifecycle inspection, cognitive proposal/seed review/adoption, evaluation inspection, retrieval/context/activation, serve (MCP stdio), hook (Claude/Codex capture), backup
internal/config/               configuration schema, precedence, validation, template
internal/logging/              slog setup
internal/domain/{agent,session,task,event}/       pure domain models and lifecycle event protocol
internal/domain/{experience,memory,knowledge,seed,governance}/  cognitive state models, proposal review and audit records
internal/domain/{activation,cogcontext}/          activation records and context projection values
internal/domain/evaluation/                       immutable evaluation records and conservative conclusions
internal/application/lifecycle/  ingestion, correlation, query services + persistence ports
internal/application/cognitive/  proposals/review, evaluation records, Seed adoption/reject/retire, retrieval, context projection, Seed activations + persistence ports
internal/application/backup/     backup/restore services + storage port
internal/integration/mcp/      MCP server over stdio: seven tools, schemas and structured output
internal/integration/hooks/    shared hook parsing, redaction, payload and idempotency helpers
internal/integration/claude/   Claude Code hook payload normalization
internal/integration/codex/    Codex hook payload normalization
skills/alaya/SKILL.md          portable Agent Skill (workflow guidance)
internal/storage/sqlite/       SQLite connection, migrations, metadata, health, lifecycle/cognitive stores, backup engine (VACUUM INTO, staged verified restore, exclusive install)
migrations/                    embedded versioned SQL migrations (0001_init, 0002_lifecycle_core, 0003_cognitive_state, 0004_cognitive_runtime, 0005_learning_loop)
.github/workflows/ci.yml       formatting, vet, tests, build and cross-compile CI
docs/                          specification, implementation plan, technical decisions
```

Design documents:

- [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) — specification analysis, package boundaries, SQLite and MCP strategy, milestones, testing, risks.
- [`docs/TECHNICAL_DECISIONS.md`](docs/TECHNICAL_DECISIONS.md) — verified dependency choices, licenses, configuration, storage, lifecycle and backup decisions.
- [`docs/PHASE5_DESIGN.md`](docs/PHASE5_DESIGN.md) — MCP server tool contracts, go-sdk facts and test matrix.
- [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md) — Claude Code / Codex hook adapters, redaction and capture policy, Skill and installation notes.
- [`docs/PHASE7_DESIGN.md`](docs/PHASE7_DESIGN.md) — evaluation records/proposals, Seed adoption workflow, migration `0005`, learning-loop acceptance mapping and limits.
- [`docs/PHASE8_VALIDATION_PLAN.md`](docs/PHASE8_VALIDATION_PLAN.md) — Phase 8 real-world cognitive validation (v2): H1–H4, A/B/C plus B0/C2/D diagnostics, metric definitions, failure taxonomy, Harness²-inspired protocol, and P8.1–P8.5 steps.
- [`docs/PHASE8_OPERATIONAL_READINESS.md`](docs/PHASE8_OPERATIONAL_READINESS.md) — P8.1 independent readiness check: documentation, config/governance, backup/restore, and Claude Code MCP/hooks/skill probe results and limitations.
- [`docs/PHASE8_USAGE_GUIDE.md`](docs/PHASE8_USAGE_GUIDE.md) — minimal Phase 8 usage guide: isolated ALAYA home, Claude Code MCP/hooks/skill setup, backup/restore, and known limitations.
- [`docs/PHASE8_EVALUATION_PROTOCOL.md`](docs/PHASE8_EVALUATION_PROTOCOL.md) — frozen Phase 8 evaluation protocol: run matrix, budget, rubric, error taxonomy, scorer roles, Prediction Ledger, L3 human script, and isolation rules.
- [`docs/PHASE8_PILOT_SETUP_VALIDATION.md`](docs/PHASE8_PILOT_SETUP_VALIDATION.md) — P8.2 six-arm environment, tool isolation, and real Claude Code probe validation results.
- [`docs/PHASE8_TASK_CATALOG.md`](docs/PHASE8_TASK_CATALOG.md) — frozen Phase 8 task catalog: 25 active tasks (20 accumulation + 5 evaluation), deferred candidates, baseline and split decisions.
- [`docs/design/seed_dynamics.md`](docs/design/seed_dynamics.md) — consolidated Seed Dynamics theory: ontology, formation, strength/scope, interaction, temporality, identity, epistemology, governance, and Phase 8 validation interface.
