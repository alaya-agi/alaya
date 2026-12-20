# ALAYA — Implementation Plan

**Source of truth:** [mvp-design.md](mvp-design.md) (Technical Architecture & Implementation Specification v0.1)
**Status:** Phase 1 (Project Foundation) — **Done**. Phase 2 (Core Domain & Lifecycle Event Protocol) — **Done**, including the Phase 1 review amendments and the Phase 2 acceptance/reliability fixes (deterministic out-of-order session lifecycle projection, exclusive no-replace restore installation, canonical JSON idempotency) verified. Phase 3 (Cognitive State) — **Done** (see §11). Phase 4 (Cognitive Runtime) — **Done** (see §12, including the concurrent-init readonly-connection reliability fix). Phase 5 (MCP Server) — **Done** (see §13). **Next milestone:** Phase 6 — Agent Integrations (not started).
**Last updated:** 2026-12-20

## 1. Specification Analysis

### 1.1 Core requirements

- A local-first, single-binary **Go modular monolith** that acts as a cognitive layer for existing AI Agents (initially Claude Code and OpenAI Codex).
- Agent-independent, LLM-independent core. Integration happens through **MCP** (capability interface), **Agent Skills** (workflow guidance) and **lifecycle adapters/hooks** (event capture).
- Persistent, cross-session cognitive state in **SQLite** using `database/sql` and versioned SQL migrations.
- Strict separation of **Event, Experience, Memory, Knowledge, Belief, Seed**, with provenance for every important state change.
- **Governed evolution:** proposals (including LLM-generated ones) never become authoritative state on their own; Seed activation is recorded separately from any claimed causal contribution.
- Traceable state transitions, explicit errors, graceful shutdown, privacy-conscious local storage.

### 1.2 MVP boundary

Required in the MVP (spec §2.2): local runtime, SQLite persistence, unified lifecycle event protocol, session/task tracking, event and experience management, memory and knowledge management, basic Seed lifecycle, context retrieval/projection, MCP server, CLI, Agent Skills, Claude Code adapter, Codex adapter, provenance/audit, basic evaluation and recovery.

Explicitly deferred (not built): multi-agent collective intelligence, distributed sync, autonomous task execution or goal generation, full causal discovery/inference, vector database, web console, multi-user collaboration, self-modifying governance policies, independent orchestration runtime, microservices/daemons/HTTP APIs.

**Phase 1 scope:** project foundation only (config, logging, SQLite connection, migration framework, CLI entry point, `version`/`init`/`status`/`doctor`/`config show`, tests, docs).

**Phase 2 scope (implemented):** Agent, Session, Task and Event domain models; provider-independent `LifecycleEvent` protocol; idempotent `EventIngestionService`; task correlation priority; migration `0002` (agents, sessions, tasks, events + indexes); SQLite persistence and event querying; SQLite-safe backup/restore; CLI inspection commands (`agent list`, `session list`, `task list`, `event list`) and `backup create/restore`. **Phase 2 acceptance/reliability fixes (implemented):** deterministic out-of-order session lifecycle projection recomputed transactionally from immutable event history (earliest session event wins `StartedAt`, earliest `session.ended` wins `EndedAt`, equal timestamps and repeated events defined, contradictory occurrence orders rejected explicitly), atomic exclusive no-replace restore installation with no rename fallback and sidecars removed only after successful installation (plus maintenance requirements for open databases and failure preservation of target files/sidecars), and deterministic canonical-JSON idempotency hashing with the stored payload left unchanged. Explicitly not in Phase 2: Experience, Memory, Knowledge, Belief, Seed, Cognitive Runtime, MCP server, Claude Code/Codex adapters, Agent Skills. Phase 3 now implements the cognitive state layer (see §11); cognitive runtime, MCP server, adapters and skills remain later phases.

### 1.3 Domain boundaries that must never collapse

- Event ≠ Experience ≠ Memory ≠ Knowledge ≠ Belief ≠ Seed.
- Seed ≠ Memory / Knowledge / Skill / Policy / preference / activation counter.
- Strength, Confidence and Maturity are separate Seed dimensions.
- Proposal ≠ Authorization ≠ Execution ≠ Successful Completion.
- Activation ≠ Causal confirmation; explanation is not evidence.
- Goal ≠ Intention ≠ Plan ≠ Action.

Phase 1 creates none of these entities; it only fixes the foundation they will be built on.

### 1.4 Ambiguous requirements and chosen resolutions

| # | Ambiguity | Resolution | Where |
|---|---|---|---|
| 1 | Spec default data dir is `~/.alaya/`, but on Windows it asks for the user application data directory | Windows: `%AppData%\alaya` (`os.UserConfigDir()`); macOS/Linux: `~/.alaya`. Overridable via `--home` / `ALAYA_HOME` / `data.directory`. `~` is expanded on all platforms | `internal/config` |
| 2 | Config precedence between flags, environment and file | Data dir: `--home` > `ALAYA_HOME` > `data.directory` > OS default. Config file: `--config` > `ALAYA_CONFIG` > `<data dir>/config.yaml`. All other keys: file > defaults | `internal/config` |
| 3 | How relative paths are interpreted | `data.directory` relative to the config file's directory; `storage.path` relative to the data directory; `storage.path: alaya.db` is the default | `internal/config` |
| 4 | Behaviour on unknown config keys / versions | Strict YAML decoding rejects unknown keys; only `version: 1` is accepted; every problem is reported in one validation error naming the config file | `internal/config` |
| 5 | §10.2 lists initial tables, but §18 assigns their entities to Phases 2–3 and defines no fields for `seed_activations`, `cognitive_transitions`, `audit_logs` | `0001_init.sql` creates only `alaya_meta` (instance id + init time). Each domain table is added by the migration of the phase that introduces its service and field semantics | `migrations/` |
| 6 | Which migration library to use | Small in-repo embedded SQL runner with transaction per migration, SHA-256 checksums and a newer-database guard. No external migration module (see TECHNICAL_DECISIONS D8) | `internal/storage/sqlite/migrate.go` |
| 7 | Original sample config had `raw_payloads: true`, while principles say "no secret capture by default" | **Review amendment:** default `capture.raw_payloads` is `false` and the sample config/docs were updated to match, honoring the "no secret capture by default" principle. `EventIngestionService` enforces the policy (raw provider events are only persisted when `raw_payloads: true`); adapters (Phase 6) must still apply redaction/secret filtering before supplying raw payloads | config defaults; `internal/application/lifecycle`; Phase 6 |
| 8 | CLI list includes `alaya serve` | Not implemented or stubbed in Phase 1; delivered in Phase 5 as the stdio MCP server | `internal/cli/serve.go`, `internal/integration/mcp` |
| 9 | Exit code / error surface | Any command error: non-zero exit with a single `alaya: <error>` line on stderr (no usage dump). `doctor` exits 1 if any check fails. `status` exits 0 when uninitialized and prints an explicit hint | `cmd/alaya/main.go`, `internal/cli` |
| 10 | Where logs go | Structured `slog` logs go to **stderr**; stdout is reserved for command output so `config show`/`status` stay pipeable. Level/format come from config | `internal/logging`, `internal/cli` |
| 11 | Strict YAML decoding versus multi-document files | **Review amendment:** any second YAML document with content is rejected (`multiple YAML documents are not supported`); a trailing empty document (final `---` and/or comments) is tolerated | `internal/config` |
| 12 | Concurrent `init` and default config creation | Default config is written to a temp file and published atomically without clobbering (`os.Link` exclusive hard link, `O_EXCL` fallback); exactly one concurrent `init` reports `created`, the others `existing, unchanged`. Automatic concurrent-init tests cover config creation and shared instance/schema state | `internal/config.CreateNew`, `internal/cli`, `internal/cli` tests |
| 13 | Continuous integration | GitHub Actions workflow `.github/workflows/ci.yml`: `gofmt -l .` gate, `go vet ./...`, `go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`, plus CGO-free cross-compile for windows/amd64, darwin/arm64, linux/amd64, linux/arm64 | `.github/workflows/ci.yml` |
| 14 | Late `session.started` reopening an ended session; behavior for repeated lifecycle events, equal timestamps and conflicting occurrence orders | Immutable events are never dropped. Session projection is deterministic and independent of arrival order for any consistent event set: inside the ingestion transaction, all accepted occurrences for the session plus the current event are recomputed with `session.Session.ApplyProjection` (projection update and event insert share one transaction, including when task correlation resolves the session ID). `StartedAt` is the earliest occurrence among all accepted session events (including non-lifecycle events); `EndedAt` is the earliest occurrence among accepted `session.ended` events (earliest end wins); `Status` is `ended` once any `session.ended` is accepted. A stale or repeated `session.started` never reopens an ended session; repeated lifecycle events with distinct identities remain in history and only tighten the earliest boundaries (exact redeliveries still deduplicate by idempotency key); equal timestamps are allowed (`StartedAt == EndedAt` for a zero-duration session). Contradictory occurrence orders (`max(started) > min(ended)`) return `lifecycle.ErrSessionLifecycleConflict` wrapping `session.ErrLifecycleConflict`, roll back the transaction and persist nothing | `internal/domain/session`, `internal/application/lifecycle`, `internal/storage/sqlite` |
| 15 | Semantically equivalent JSON payloads (whitespace, object key order, number form) producing different idempotency keys | `event.CanonicalJSON` (stdlib only) produces compact deterministic JSON: sorted object keys, preserved array order, decoded/re-encoded strings and normalized decimal numbers `<sign><digits>e<exponent>` without float conversion. `ComputeIdempotencyKey` hashes the canonical form; the stored normalized payload is never rewritten, raw provider policy is unchanged, invalid JSON is still rejected by `Validate` | `internal/domain/event` |
| 16 | No-overwrite restore using `os.Link` with a `Stat`+`Rename` fallback (TOCTOU overwrite race); sidecars removed before exclusive install; behavior with other processes holding the target open | Replace and no-replace installation are separate branches. No-replace restore (including `--replace` when the target did not exist at start) uses one atomic exclusive `os.Link` and never falls back to `Rename` or any overwrite-capable operation; an existing target or concurrent winner yields `backup.ErrTargetExists`, filesystems without hard links fail explicitly with `backup.ErrExclusiveInstallUnsupported`. Only `--replace` with an existing target uses atomic `os.Rename`. Target `-wal`/`-shm`/`-journal` sidecars are removed only after successful installation and failures before installation leave target files and sidecars untouched; orphaned sidecars without a target file are refused. Restore is a maintenance operation: stop all ALAYA processes holding the target open (on Windows replace fails with access denied and preserves the old database; on Unix rename may succeed while the old process keeps the old file, hence the requirement) | `internal/storage/sqlite/backup.go`, `internal/application/backup`, `internal/cli/backup.go` |

### 1.5 Technical decisions verified before coding

| Need | Verified options (2026-12-18) | Decision |
|---|---|---|
| Go MCP SDK | Official `github.com/modelcontextprotocol/go-sdk` **v1.9.1** (Apache-2.0 with MIT transition notice; `go 1.25.0` directive) | **Adopted in Phase 5** (pinned `v1.9.1`; see D25) |
| SQLite driver | `modernc.org/sqlite` latest **v1.64.0** (BSD-3-Clause; pure Go; requires Go ≥ 1.26.0) vs `mattn/go-sqlite3` v1.14.55 (CGO) | **modernc.org/sqlite** |
| Migration library | `pressly/goose/v3` **v3.30.2** (MIT; go 1.26.0), `golang-migrate/migrate/v4` **v4.20.1** (MIT; go 1.25.11) | In-repo runner for Phase 1; see D8 |
| CLI | `spf13/cobra` **v1.10.2** (Apache-2.0) | Adopted |
| YAML | `gopkg.in/yaml.v3` **v3.0.1** (MIT + Apache-2.0) | Adopted |
| UUID | `google/uuid` **v1.6.0** (BSD-3-Clause) | Adopted |
| Go version | Local go1.25.0; modernc v1.64.0 requires `go >= 1.26.0` (toolchain auto-switch) | `go 1.26.0` in go.mod |

Full rationale, licenses and rejected alternatives: [TECHNICAL_DECISIONS.md](TECHNICAL_DECISIONS.md).

## 2. Package Structure

Actual tree after Phase 5:

```text
alaya/
├── cmd/
│   └── alaya/
│       └── main.go              entry point: signal context, error/exit handling
├── internal/
│   ├── app/                     composition root; Runtime owns DB + lifecycle/cognitive/backup wiring
│   ├── buildinfo/               version/commit/date (ldflags + VCS build info)
│   ├── cli/                     Cobra commands: version, init, status, doctor, config show,
│   │                            agent/session/task/event list, proposal list/approve/reject,
│   │                            seed list/inspect, memory/knowledge search, context build,
│   │                            activation list, serve (MCP stdio), backup create/restore
│   ├── config/                  config schema, precedence, path resolution, validation, template, CreateNew
│   ├── logging/                 slog logger factory (text/json, level)
│   ├── domain/
│   │   ├── agent/               Agent entity + validation (stdlib only)
│   │   ├── session/             Session entity, deterministic projection (stdlib only)
│   │   ├── task/                Task entity, active/terminal statuses, Finish (stdlib only)
│   │   ├── event/               LifecycleEvent protocol, reliability, CanonicalJSON, idempotency key (stdlib only)
│   │   ├── experience/          Experience entity + provenance-backed validation (stdlib only)
│   │   ├── memory/              Memory entity, episodic/semantic/procedural (stdlib only)
│   │   ├── knowledge/           Knowledge entity, candidate/supported/validated/rejected/deprecated (stdlib only)
│   │   ├── seed/                Seed entity, strength/confidence/maturity, guarded lifecycle transitions (stdlib only)
│   │   ├── governance/          CognitiveProposal, CognitiveTransition, AuditLog, review rules (stdlib only)
│   │   ├── activation/          Persisted Seed activation record (stdlib only)
│   │   └── cogcontext/          CognitiveContext projection, references, SeedActivation (stdlib only)
│   ├── application/
│   │   ├── lifecycle/           ports.go, ingestion.go, correlation.go, query.go
│   │   ├── cognitive/           ports.go, payload.go, service.go (proposals/review/Seed inspection),
│   │   │                        retrieval.go (search, ranking, queryUnits), context.go (projection, activations)
│   │   └── backup/              backup.go: Store port + Service (Create/Restore)
│   ├── integration/
│   │   └── mcp/                 stdio MCP server: seven tools over application services,
│   │                            inferred schemas, structured output, explicit tool errors
│   └── storage/
│       └── sqlite/              connection/DSN, migrations, lifecycle_store.go, cognitive_store.go,
│                                backup.go (VACUUM INTO, staged verified restore, exclusive install)
├── migrations/
│   ├── embed.go                 //go:embed *.sql
│   ├── 0001_init.sql            alaya_meta table (immutable)
│   ├── 0002_lifecycle_core.sql  agents, sessions, tasks, events + indexes (immutable)
│   ├── 0003_cognitive_state.sql experiences, memories, knowledge, seeds, proposals, transitions,
│   │                            audit_logs + provenance join tables and indexes (immutable)
│   └── 0004_cognitive_runtime.sql seed_activations + FTS5 trigram tables/triggers/backfill
├── .github/workflows/ci.yml     gofmt, vet, test, race, build, cross-compile
├── docs/
│   ├── mvp-design.md            specification
│   ├── IMPLEMENTATION_PLAN.md   this document
│   ├── TECHNICAL_DECISIONS.md   decisions and verified dependency facts
│   ├── PHASE3_DESIGN.md         Phase 3 schema, workflow and test matrix
│   ├── PHASE4_DESIGN.md         Phase 4 retrieval, context projection and activation design
│   └── PHASE5_DESIGN.md         Phase 5 MCP tool contracts, go-sdk facts and test matrix
├── go.mod
├── go.sum
└── README.md
```

Planned packages, created only when their phase gives them concrete code (spec §5):

| Package | Phase | Responsibility |
|---|---|---|
| `internal/domain/{experience,memory,knowledge,belief,seed,goal,governance}` | 3 (belief/goal only if a workflow needs them) | Pure domain models, validation, state transitions, governance rules |
| `internal/application/{task,context,experience,memory,knowledge,seed,evaluation}` | 3–4, 7 | Application services coordinating domain + repositories; shared by CLI and MCP |
| `internal/runtime/{cognitive,evolution,lifecycle}` | 3–4, 7 | Context construction/projection orchestration, learning workflow orchestration |
| `internal/integration/{mcp,claude,codex}` | 5–6 | MCP stdio server; provider adapters normalizing events to `LifecycleEvent` |
| `skills/alaya/SKILL.md` | 6 | Portable Agent Skill workflow guidance |

## 3. Domain Boundaries and Dependency Direction

Phase 1 dependency graph:

```text
cmd/alaya ─► internal/cli ─► internal/app ─► internal/config
                    │             └─────────► internal/logging
                    │             └─────────► internal/storage/sqlite ─► migrations (embedded FS)
                    ├─► internal/config, internal/logging, internal/buildinfo
internal/storage/sqlite ─► modernc.org/sqlite (driver)
```

Dependency rules (mandatory from Phase 2 onward; Phase 2 packages follow them):

```text
Integration (MCP, Claude, Codex) ─┐
CLI ──────────────────────────────┼─► Application ─► Domain (pure; stdlib only)
                                  │        │
                                  │        ▼
                                  │   Repository interfaces (declared where consumed)
                                  │        ▲
                                  │        │ implemented by
                                  └──► Storage adapter (internal/storage/sqlite)
```

- `internal/domain/*` imports only the standard library (plus pure-value helpers). Never SQLite, MCP, adapters, config or logging.
- `internal/application/*` coordinates domain logic and persistence via repository interfaces it declares/owns; it never imports the SQLite adapter, MCP, or provider packages.
- `internal/storage/sqlite` implements those interfaces and returns domain types; SQL stays here.
- `internal/integration/{mcp,claude,codex}` depends on `internal/application` only. Provider payload parsing and task-id conventions live in adapters; the core stays provider-independent. Adapters preserve raw provider payloads and mark event reliability (`authoritative`/`observed`/`inferred`) without silently upgrading inferred events.
- CLI and MCP are peers that call the same application services; handlers contain no business logic.
- Governance transitions and audit records are written by application services inside the same database transaction as the state change, so every entry point enforces them.
- Do not introduce generic repositories or interfaces per struct; interfaces only at these seams. `internal/domain/*` imports only the standard library; `internal/application/*` defines the store ports (`lifecycle.Store`/`lifecycle.Tx`, `backup.Store`) and never imports SQLite or CLI.
- Phase 2 dependency flow: `cli ─► app ─► application/{lifecycle,backup} ─► domain`; `cli/app ─► storage/sqlite ─► application/{lifecycle,backup}` (SQLite implements the ports and returns domain types). CLI handlers stay thin and call the same application services that MCP tools also use.
- Phase 3 dependency flow: `cli ─► app ─► application/cognitive ─► domain/{experience,memory,knowledge,seed,governance}`; `app ─► storage/sqlite.CognitiveStore ─► application/cognitive`. The cognitive package declares `Store`/`Tx`; SQLite returns domain types and records transitions/audit logs inside the same transaction as the state change.
- Phase 4 dependency flow: retrieval, context projection and activations stay in `application/cognitive` (`retrieval.go`, `context.go`) and `sqlite.CognitiveStore` (`FindMemories`/`FindKnowledge`/`RecordActivation`/`ListActivations`); domain types `activation` and `cogcontext` are standard-library only. FTS5 trigram tables are storage-internal derived data; application scoring and projection rules stay provider-independent and shared by CLI and MCP tools.
- Phase 5 dependency flow: `cli.serve ─► app.Runtime ─► application/{cognitive,lifecycle}` and `cli.serve ─► integration/mcp ─► application/{cognitive,lifecycle} + domain`. `internal/integration/mcp` imports the go-sdk and application services but never `storage/sqlite`, `cli` or `app`. `cognitive.Service.CreateProposals` and `SeedFilter.Query`/`Units` are the only application additions; CLI and MCP share them.

## 4. SQLite Strategy

- **Driver:** `modernc.org/sqlite` (pure Go, no CGO). Driver name: `sqlite`. Keeps one executable per platform (Windows/macOS/Linux) without a C toolchain.
- **Connection setup** (`internal/storage/sqlite/sqlite.go`): DSN is built with `net/url` (paths with spaces/# are escaped) and sets per-connection pragmas: `busy_timeout(<ms from config>)`, `foreign_keys(1)`, `journal_mode(WAL)`, `synchronous(NORMAL)`, plus `_txlock=immediate` so transactions take the write lock at `BEGIN` and respect `busy_timeout` across processes. Opening retries `SQLITE_BUSY`/`SQLITE_LOCKED` during connection setup with bounded backoff up to `busy_timeout` (context-aware, fresh connection per attempt), because concurrent first-time WAL initialization can return busy without invoking the busy handler.
- **Pool:** one open connection per process (`SetMaxOpenConns(1)`). Each CLI invocation / MCP stdio process owns its handle; cross-process contention (e.g. CLI while an agent's MCP process runs) is handled by WAL + `busy_timeout` + immediate transactions.
- Concurrent first-time initialization reliability (Phase 4 verification): establishing a fresh database while several processes open it at once can leave an individual connection reporting `SQLITE_READONLY` mid-migration. `Open(create=true)` now verifies writability with an immediate-transaction probe and retries connection setup; `init` retries open + migrate + instance metadata with a fresh connection on transient initialization errors (`SQLITE_BUSY`/`SQLITE_LOCKED`/`SQLITE_READONLY`) within `busy_timeout`. Verified by repeated stress runs of the concurrent `init` CLI test.
- **No accidental creation:** opening an existing database uses URI `mode=rw` and returns `ErrNotExist` if the file is missing; only `alaya init` uses `mode=rwc`. `status`/`doctor` never create a database.
- **Migrations:** SQL files in `migrations/NNNN_name.sql`, embedded in the binary. Runner records `schema_migrations(version, name, checksum, applied_at)`.
  - Each migration runs in its own transaction; failure rolls back that migration completely and earlier migrations remain applied.
  - After acquiring the write lock, the runner re-checks the version row, so concurrent `init` invocations are safe (second one skips or verifies checksum).
  - Released migrations are immutable: checksum mismatch is a hard error. A database newer than the binary is rejected with an upgrade hint.
  - No down migrations in Phase 1: recovery is fix-forward with a new migration or restore from backup. A multi-statement file is executed in one transaction.
- **Schema conventions:** UUIDv4 `TEXT` primary keys (explicit provider task IDs are stored verbatim); UTC `TEXT` timestamps. Lifecycle timestamps use a fixed-width layout (`2006-01-02T15:04:05.000000000Z`) so SQLite string ordering matches chronological ordering; `alaya_meta`/migration timestamps keep `RFC3339Nano`. Relational columns for core fields; JSON in `TEXT` columns for payloads/raw events/metadata. **Phase 2 revision:** foreign keys are enforced for `events.agent_id/session_id/task_id`, `sessions.agent_id` and `tasks.agent_id/session_id` (nullable where partial lifecycle info has no session/task) because `EventIngestionService` materializes the agent, session and task in the same transaction before inserting the event.
- **Migration roadmap:** `0001_init.sql` → `alaya_meta` (unchanged, checksum-verified). `0002_lifecycle_core.sql` → `agents`, `sessions`, `tasks`, `events` with CHECK constraints on status/reliability, `events.idempotency_key UNIQUE`, and indexes (immutable). `0003_cognitive_state.sql` → `experiences`, `memories`, `knowledge`, `seeds`, `proposals`, `cognitive_transitions`, `audit_logs` plus relational provenance join tables with FK/positions, CHECK constraints on all statuses and `[0,1]` scores, and lookup indexes. Phase 4 (`0004_cognitive_runtime.sql`) adds `seed_activations` plus FTS5 trigram tables/triggers/backfill for `memories` and `knowledge`; `beliefs` remains deferred until a concrete workflow needs it. FTS5 indexes are treated as rebuildable derived data.
- **Backup/recovery:** implemented in Phase 2 (see §10 and TECHNICAL_DECISIONS D20). `alaya backup create` writes a `VACUUM INTO` snapshot into `<data directory>/backups/` and verifies it read-only (integrity, foreign keys, migration status). `alaya backup restore <file>` validates the source read-only, refuses silent overwrite (`--replace` required when the target exists), copies the backup to a staged file next to the target, applies pending migrations there, folds WAL back to a single-file delete-journal database, and verifies the staged copy. Installation is a single atomic operation: with `--replace` and an existing target, `os.Rename` replaces the file; otherwise (no `--replace`, or target absent at start) an atomic exclusive `os.Link` fails with `backup.ErrTargetExists` if the target already exists. There is no `Stat`+`Rename` fallback, and if the filesystem cannot create hard links restore fails explicitly with `backup.ErrExclusiveInstallUnsupported`. Replace and no-replace installation are separate branches; stale target `-wal`/`-shm`/`-journal` sidecars are removed only after successful installation, and failures before installation (including failed no-replace installs) leave existing target files and sidecars untouched. Restoring to a missing target next to orphaned sidecars is refused. The restored database is verified again before success is reported. Restore is a maintenance operation: stop every ALAYA process (and any other process) that has the target open; restore does not coordinate with them (on Windows replace fails with access denied while the old database remains intact; on Unix rename may succeed while the old process keeps the old file and may write stale sidecars).

## 5. MCP Integration Strategy

- **MCP server (Phase 5, delivered):** `internal/integration/mcp` using the official `github.com/modelcontextprotocol/go-sdk` v1.9.1 (pinned); stdio transport exposed by `alaya serve`, started through `internal/app` like every other command. Typed inputs/outputs let the SDK infer JSON Schemas and validate arguments; structured content is returned automatically; handler errors become `isError` tool results.
- **Tools = the seven application interfaces in §11.1:** `alaya_get_context`, `alaya_submit_event`, `alaya_submit_experience`, `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`, `alaya_propose_learning`.
- Thin adapters: validate inputs, call `internal/application` services shared with the CLI, return structured JSON with provenance references. Explicit errors. No raw database or unrestricted mutation tools. `alaya_propose_learning` only creates pending proposals — never adopts.
- Multiple agents may each launch their own stdio ALAYA process against the same local database; relies on the SQLite concurrency settings in §4. No daemon/HTTP API unless real contention or requirements justify it.
- **Phase 6 adapters:** Claude Code and Codex integration via MCP registration + `skills/alaya/SKILL.md` + supported lifecycle hooks. Normalization into the unified `LifecycleEvent` happens in `internal/integration/{claude,codex}`; raw payloads and source reliability are preserved; capability differences are documented rather than faked.

## 6. Development Milestones

| Phase | Scope | Acceptance gate | Status |
|---|---|---|---|
| **1 — Project Foundation** | Go module, config, logging, CLI, SQLite connection, migration framework, `version`/`init`/`status`/`doctor`/`config show`, tests, docs | `init` works & is repeatable; `status` reports DB state; migrations apply; clean startup/shutdown; required toolchain commands pass | **Done** |
| **2 — Core Domain & Lifecycle Protocol** | `domain/{agent,event,session,task}`; `LifecycleEvent` protocol types; `EventIngestionService`; idempotency via DB uniqueness and canonical JSON; correlation rules §7.5; migration `0002`; repositories; backup/restore + integrity checks; CLI `agent/session/task/event list` + `backup create/restore` | Simulated events from two providers normalize; duplicates are safely rejected; raw payloads captured only when `capture.raw_payloads` is enabled (default false); session/task links traceable; deterministic session projection and exclusive restore tested | **Done** (verified, including acceptance/reliability fixes) |
| **3 — Cognitive State** | Experience, Memory, Knowledge, Seed, Proposal domain + persistence; provenance links; `cognitive_transitions`/`audit_logs`; CLI `proposal list/approve/reject`, `seed list/inspect` | Experiences reference source events; memories reference experiences; knowledge references evidence; Seed candidates reviewable; proposal ≠ adoption | **Done** (verified 2026-12-20) |
| **4 — Cognitive Runtime** | Retrieval (exact id/tag, FTS5, metadata filters, applicability filters), relevance ranking, context projection, limits, Seed activation recording | Relevant context retrieved with provenance; irrelevant records excluded; activation recorded independently from Memory retrieval; context limits enforced | **Done** (verified 2026-12-20) |
| **5 — MCP Server** | go-sdk stdio server, seven tools, structured inputs/outputs, error handling, integration tests | External MCP client retrieves context, submits events/experiences/proposals, searches memory/knowledge/seeds | **Done** (verified 2026-12-20) |
| **6 — Agent Integrations** | Claude Code adapter, Codex adapter, Agent Skill, supported hooks, installation docs | Both agents connect, retrieve context and submit events with distinct payloads normalized to the protocol; limitations documented | Planned |
| **7 — Cognitive Learning Loop** | Experience evaluation, memory/knowledge/seed proposals, adoption, activation, contribution/evaluation records, Task A → Task B E2E test | Task A → learning → Task B works; transitions traceable; governance enforced; observable difference between context conditions with conservative causal claims | Planned |

Every phase must leave the repository buildable and testable.

## 7. Testing Strategy

- **Unit tests:** config defaults/precedence/path resolution/validation/template round-trip/multi-document rejection/concurrent exclusive creation; logging level/format behavior; migration file parsing and checksum calculation; domain validation/normalization/state transitions for agent, session, task and lifecycle event (including unknown event types, reliability levels and idempotency-key derivation; session deterministic projection (earliest-occurrence tie-breaking, equal timestamps, repeated lifecycle events, order-independent results, conflict invariant, ObserveStarted/ObserveEnded helpers); `CanonicalJSON` equivalence/distinctness/invalid-JSON rejection and canonical-key equivalence). Later: proposal adoption rules, Seed lifecycle, context ranking, governance constraints.
- **SQLite integration tests (real SQLite on `t.TempDir()` files, no mocks):** DSN pragmas (WAL, foreign_keys, busy_timeout, synchronous), real FK enforcement, special characters in database path, missing-file non-creation, migration apply/idempotency/status-without-mutation/checksum immutability/newer-DB rejection/rollback on bad multi-statement migration, instance meta idempotency, Inspect and integrity_check; Phase 2 adds migration upgrade 0001 → 0002 preserving data/checksum, schema CHECK/UNIQUE constraints, lifecycle store round trips, idempotent event ingestion, duplicate/conflict handling, correlation priority (explicit task → correlation ID → active session task → new task), inferred marking, session-scoped events, rollback on task/session/agent conflicts and ambiguous correlation, concurrent ingestion on one and multiple connections, query filters/limits, backup create/restore (including explicit replace refusal, migration upgrade during restore, invalid/foreign/newer/corrupt source rejection without touching the target, exclusive-install failure preserving target files and sidecars, replace-mode sidecar cleanup, and verified restored data).
- **Phase 2 acceptance/reliability regression tests:** `TestSessionOutOfOrderEvents`, `TestSessionStartedAfterEnded`, `TestSessionEndedBeforeStarted`, `TestSessionDuplicateLifecycleEvents` (immutable history, no reopen, correct StartedAt/EndedAt, conflict rollback); session projection unit tests `TestSessionObserveEndedEarliestWins`, `TestSessionApplyProjectionOrderIndependent`, `TestSessionApplyProjectionEdgeCases`, `TestSessionApplyProjectionConflictLeavesSessionUnchanged`; integration tests `TestSessionDeterministicProjectionRepeatedEvents`, `TestSessionDeterministicProjectionAcrossIngestionOrders` (all 24 ingest orders of an identical event set), `TestSessionLateStartBeforeEndDoesNotReopen`, `TestTaskEventResolvedSessionUpdatesProjection`; `TestTaskTerminalStateMatchesSessionSemantics`; `TestCanonicalJSONIdempotencyAcrossRepresentations` and `internal/domain/event` canonical JSON/key tests; `TestRestoreNoReplaceExistingTarget`, `TestRestoreConcurrentNoReplace`, `TestRestoreFailurePreservesExistingDatabase`; SQLite white-box tests `TestInstallExclusiveWithLinkErrors`, `TestRestoreFileUnsupportedExclusiveInstall`, `TestRestoreFileRejectsOrphanSidecar`, `TestRestoreReplaceWhileTargetOpen`, `TestRestoreFileNoReplacePreservesTargetAndSidecars`, `TestRestoreFileReplaceInstallsAndRemovesStaleSidecars`, `TestRestoreFileReplaceAbsentTargetUsesExclusiveInstall`. `go test -race ./... -count=1` is run across the whole module.
- **Phase 3 cognitive state tests:** domain unit tests for Experience/Memory/Knowledge/Seed validation and normalization, Seed transition matrix (candidate → active forbidden), CognitiveProposal approve/reject/supersede guards, CognitiveTransition/AuditLog validation; migration upgrade test 0002 → 0003 preserving lifecycle rows/checksums and enforcing CHECK/FK constraints; application integration tests on real SQLite for proposal creation not touching cognitive tables, approve experience/memory/knowledge/seed with provenance, missing-reference rollback, payload strictness (unknown fields, invalid values, trailing data), reject history, Seed lineage validation, list filters/limits, Seed inspection history and concurrent approval (exactly one winner); CLI tests for `proposal list/approve/reject` and `seed list/inspect` (text/JSON, filters, errors, pending-schema guard).
- **Phase 4 cognitive runtime tests:** query-unit and applicability-term unit tests, relevance formula tests, context-request normalization tests; domain tests for `activation.Activation` and `cogcontext.CognitiveContext`; SQLite migration 0003 → 0004 upgrade test (backfill, FTS insert/update/delete triggers, `seed_activations` CHECK/FK constraints, checksum preservation); application integration tests on real SQLite covering Memory/Knowledge retrieval (exact ID/tag/metadata/status filters, English FTS5 + Chinese bigram `LIKE` matching, AND semantics, ranking/tie-breaks, limits), context projection (relevance threshold, seed applicability/activation formulas, provenance, uncertainties, character/section budgets, recorded activations and untouched Seeds), activation listing/filters and isolation from search; CLI test for `memory search`, `knowledge search`, `context build`, `activation list` (text/JSON, validation, uninitialized/pending-schema guards).
- **Phase 5 MCP tests:** SDK-client integration tests over `NewInMemoryTransports` against real SQLite (`internal/integration/mcp`): tool list/schema/annotation checks, all seven tools including validation and not-found errors, pending-proposal isolation, batch atomicity via `CreateProposals`, Seed query/status filters; plus `alaya serve` end-to-end over injected stdin/stdout pipes (SDK client `ListTools` + tool call, clean shutdown on disconnect, stdout protocol-only), uninitialized/pending-migration guards and help output. Application tests for `SeedFilter.Query` (AND units across five searchable fields, Chinese bigrams, limit after filtering) and `CreateProposals` atomic rollback.
- **CLI integration tests:** build the real command tree with injected writers, environment lookup and home/config hooks; every test runs in a `t.TempDir()` sandbox with `--home` or `ALAYA_HOME` so the real user profile is never touched. Covers full init → status → doctor → config show lifecycle, repeated init preserving config, concurrent init creating config exactly once, invalid config errors, env/flag precedence, pending-migration detection, cancelled context; Phase 2 adds `agent/session/task/event list` (filters, JSON, empty results, uninitialized/pending-schema errors) and `backup create` / `backup restore` (no-replace refusal, replace, fresh location, invalid backup); Phase 3 adds `proposal list/approve/reject` and `seed list/inspect`.
- **Phase 5–7 additions:** MCP tool tests via the official SDK client over an in-memory/stdio transport; adapter fixture tests for provider payload normalization; end-to-end Task A → learning → Task B acceptance test using a temp data dir; architecture test asserting `internal/domain` imports only allowed packages.
- **Per-phase gate:** `go fmt ./...`, `go vet ./...`, `go test ./...`, `go build ./...` all clean.

## 8. Key Technical Risks and Mitigations

1. **Uneven provider lifecycle signals.** Agents differ in what they expose. Mitigation: reliability levels (`authoritative`/`observed`/`inferred`), conservative correlation, adapters that degrade gracefully, documented limits.
2. **Task correlation across agents.** Ambiguous boundaries could merge unrelated work. Mitigation: fixed priority order (provider task id → correlation id → active session task → new task → mark inferred); never merge silently.
3. **Schema evolution under immutable migrations.** SQLite has limited `ALTER`; changes require new migration files (table-rebuild pattern) and checksums forbid editing released files. Mitigation: backup/restore before data matters; test every migration upward from each previous version.
4. **Multi-process SQLite contention.** CLI + one MCP process per agent share one file. Mitigation: WAL, configurable busy timeout, immediate transactions, single connection per process. Only if real contention appears, reconsider architecture with evidence (no premature daemon).
5. **Pure-Go SQLite trade-offs.** Larger binary / different performance profile than CGO builds. Accepted for portability and no C toolchain; revisit with measurements when FTS data grows.
6. **Causal overclaiming.** Task success after activation does not prove contribution. Mitigation: record activation separately from contribution, store evidence and whether a comparison exists, keep wording conservative.
7. **Privacy.** Local-only storage, no auto-upload, capture flags, no secret capture defaults, adapters must redact before persisting payloads; logs/status never print payload contents.
8. **Default directory collisions on Unix.** `~/.alaya` is the spec default; on this workstation a pre-existing `~/.alaya` belongs to an unrelated application (Windows default `%AppData%\alaya` avoids it). Documented; `--home`/`ALAYA_HOME` relocate everything.
9. **Backup/restore operational constraints.** Implemented in Phase 2 with verification, staged migrations and exclusive installation (see §4, D20). No-replace restores use a single atomic `os.Link` with no `Rename` fallback, so a concurrent target creation cannot be overwritten; failed no-replace installs leave target files and sidecars untouched; filesystems without hard links fail explicitly (`ErrExclusiveInstallUnsupported`) and require `--replace` or another target path. Remaining limits: restore is not coordinated with other running ALAYA processes holding the database open — stop all ALAYA processes before restoring (Windows refuses replace with access denied and preserves the old database; Unix rename may succeed while the old process keeps the old file and may write stale sidecars); there is no point-in-time WAL archiving or automatic retention/rotation yet; backups are local files on the same disk.
10. **Go 1.26 requirement.** modernc v1.64.0 requires Go ≥ 1.26.0; documented in README, toolchain auto-download works.
11. **Platform verification coverage.** Runtime tests and CLI verification were executed on Windows/amd64 only. darwin/arm64, linux/amd64 and linux/arm64 are verified by CGO-free cross-compilation (`go build ./...`), not runtime execution; Unix-specific restore-while-open behavior is documented from platform semantics and covered by a test that accepts either safe outcome.

## 9. Phase 1 Scope and Verification

Delivered:

- `go.mod` / `go.sum` (module `github.com/alaya-agi/alaya`, Go 1.26).
- `internal/config`: versioned YAML schema, defaults, strict validation, precedence, path resolution, template + atomic write.
- `internal/logging`: `slog` text/JSON logger by config.
- `internal/storage/sqlite`: DSN/pragmas, single-connection pool, embedded versioned migrations with checksums and rollback, instance metadata, probes/integrity checks.
- `internal/app`: composition root and lifecycle (open/close, structured startup/shutdown logs).
- `internal/cli` + `cmd/alaya`: `version`, `init`, `status`, `doctor`, `config show`; signal-aware context; explicit errors and exit codes.
- `migrations/embed.go`, `migrations/0001_init.sql`.
- Unit, SQLite integration and CLI integration tests; README with build/install/usage.

Verification actually run on 2026-12-18: `gofmt -l .` clean, `go vet ./...`, `go test ./...` (42 passing test cases), `go build ./...`, cross-compile builds for linux/amd64 and darwin/arm64 (`CGO_ENABLED=0`); manual CLI runs in temp directories covering `version`, `init` (twice), `status`, `doctor` (initialized, uninitialized, pending migration), `config show`, default `%AppData%` resolution with redirected `APPDATA`, and three concurrent `init` processes. macOS/Linux runtime behavior was not exercised.

Explicitly not in Phase 1: domain entities, event protocol, context runtime, MCP server/`serve`, skills, Claude/Codex adapters, proposals, backup/restore, vector search, web UI, daemon.

## 10. Phase 2 Scope and Verification

Delivered:

- **Review amendments (Part A):** strict YAML rejects any second document with content while tolerating a trailing empty document; default `capture.raw_payloads` is `false`; `config.CreateNew` publishes the default config atomically without clobbering and `init` reports exactly one `created` under concurrency; GitHub Actions CI added.
- **Domain (`internal/domain/*`, stdlib only):** `agent.Agent`, `session.Session` (active/ended, `Start`/`End`, deterministic `ApplyProjection` with earliest-occurrence tie-breaking and conflict invariant, monotonic `ObserveStarted`/`ObserveEnded` helpers, `ErrLifecycleConflict`), `task.Task` (active/completed/failed/aborted, `Finish` preserving the first terminal state), `event.LifecycleEvent` (ID, protocol version `1`, provider, adapter, agent/session/task IDs, event type, occurred/observed timestamps, payload, raw event, correlation ID, idempotency key, reliability authoritative/observed/inferred; unknown event types accepted and preserved; `Normalize` to UTC and `{}` payload; `CanonicalJSON`; `ComputeIdempotencyKey`; `SessionScoped`).
- **Application (`internal/application/lifecycle`):** persistence ports `Store`/`Tx`; `IngestionService` (validation, defaults, normalization, raw-payload capture policy from `capture.raw_payloads`, derived or supplied idempotency key, transactional persistence, duplicate-as-result, explicit conflict errors, correlation); `QueryService` (agents/sessions/tasks/events with filters, limits 50 default/1000 max, empty slices).
- **Correlation:** priority explicit task ID → correlation ID → active task in same session → new task; rules 3/4 mark inferred; session-scoped events without explicit task/correlation stay unassigned; event metadata records `alaya.correlation.basis` and `alaya.association.reliability`; source reliability is never upgraded or downgraded; existing tasks are never merged across agents/sessions; ambiguous correlation IDs error. Session lifecycle projection is recomputed transactionally from immutable event history (`Tx.SessionProjectionInputs` + `session.Session.ApplyProjection`): every accepted event is preserved, `StartedAt` is the earliest accepted occurrence for the session, `EndedAt` is the earliest accepted `session.ended` occurrence, `Status` is `ended` iff any `session.ended` was accepted, so a late/stale or repeated `session.started` never reopens an ended session and equal timestamps are allowed; repeated events with distinct identities remain in history and only tighten the earliest boundaries, and contradictory occurrence orders (`max(started) > min(ended)`) return `lifecycle.ErrSessionLifecycleConflict` wrapping `session.ErrLifecycleConflict` and roll back the transaction. Projection is order-independent for any consistent event set, including when task correlation resolves the event's session ID. Task terminal-state behavior is consistent (first recorded terminal state and timestamp win; stale non-terminal or later terminal events never regress it).
- **Storage (`internal/storage/sqlite`):** migration `0002_lifecycle_core.sql` (`0001_init.sql` unchanged); `LifecycleStore` implementing `lifecycle.Store`/`Tx` (including `SessionProjectionInputs` for transaction-scoped session projection) with fixed-width UTC timestamps, JSON metadata, nullable session/task/raw event, SQLite unique-constraint mapping to lifecycle sentinel errors; `BackupEngine` implementing `backup.Store` (`VACUUM INTO`, read-only `mode=ro` verification, staged restore with pending migrations and `journal_mode=DELETE`, separate replace/no-replace install branches (atomic exclusive `os.Link` with no rename fallback; `--replace` on an existing target uses atomic rename), sidecar removal only after successful installation (never before a failed install), orphan-sidecar refusal).
- **Application backup (`internal/application/backup`):** `Service.Create` (snapshot naming, verification, cleanup on failure) and `Service.Restore` (explicit replace, target path handling); sentinel errors `ErrTargetExists` and `ErrExclusiveInstallUnsupported`.
- **CLI:** thin `agent list`, `session list`, `task list`, `event list` (filters, `--json`), `backup create`, `backup restore <file> [--replace]`; commands fail explicitly when ALAYA is uninitialized or migrations are pending; restore help documents that it is a maintenance operation (stop every ALAYA process holding the target open) and the command prints hints for `ErrTargetExists` and `ErrExclusiveInstallUnsupported`.
- **Tests:** domain unit tests; lifecycle integration tests on real SQLite covering validation, normalization, unknown event types, reliability, idempotency/duplicates/conflicts, correlation priority, inferred marking, rollback, ambiguous correlation, concurrent ingestion (shared and separate connections), queries/filters; migration upgrade and schema constraint tests; backup/restore integration tests (incl. old-schema upgrade during restore and invalid/foreign/newer/corrupt sources); CLI tests incl. concurrent init and backup/restore flows. **Acceptance/reliability-fix tests (Part B):** canonical JSON equivalence/distinctness/invalid-JSON tests and canonical idempotency-key tests; session projection unit tests (`TestSessionObserveEndedEarliestWins`, `TestSessionApplyProjectionOrderIndependent`, `TestSessionApplyProjectionEdgeCases`, `TestSessionApplyProjectionConflictLeavesSessionUnchanged`); `TestSessionOutOfOrderEvents`, `TestSessionStartedAfterEnded`, `TestSessionEndedBeforeStarted`, `TestSessionDuplicateLifecycleEvents`, `TestSessionDeterministicProjectionRepeatedEvents`, `TestSessionDeterministicProjectionAcrossIngestionOrders`, `TestSessionLateStartBeforeEndDoesNotReopen`, `TestTaskEventResolvedSessionUpdatesProjection`, `TestTaskTerminalStateMatchesSessionSemantics`, `TestCanonicalJSONIdempotencyAcrossRepresentations`; `TestRestoreNoReplaceExistingTarget`, `TestRestoreConcurrentNoReplace`, `TestRestoreFailurePreservesExistingDatabase`, `TestInstallExclusiveWithLinkErrors`, `TestRestoreFileUnsupportedExclusiveInstall`, `TestRestoreFileRejectsOrphanSidecar`, `TestRestoreReplaceWhileTargetOpen`, `TestRestoreFileNoReplacePreservesTargetAndSidecars`, `TestRestoreFileReplaceInstallsAndRemovesStaleSidecars`, `TestRestoreFileReplaceAbsentTargetUsesExclusiveInstall`.

Verification actually run on 2026-12-18 (after the Phase 2 acceptance/reliability fixes): `gofmt -l .` clean (no output), `go vet ./...` pass, `go build ./...` pass; `go test ./... -count=1` = 116 top-level tests passing, 0 failing, 0 skipped across 11 packages with tests; `go test -race ./... -count=1` passes for every package (same 11 test packages; 3 packages without test files); CGO-free cross-compilation succeeds for windows/amd64 (host), darwin/arm64, linux/amd64 and linux/arm64. Runtime behavior was exercised on Windows/amd64 only; macOS/Linux runtime tests were not executed (cross-compilation only). On Windows, `TestRestoreReplaceWhileTargetOpen` observed the replace failing with an access-denied rename error while a second SQLite connection (an OS-level handle equivalent to another ALAYA process) had the target open, leaving the existing database intact and usable.

Remaining limitations: restore is a maintenance operation and does not coordinate with other ALAYA processes — stop all processes holding the target database open first (Windows fails the replace atomically with the old database intact — verified with a second SQLite connection holding the same kind of OS file handle as another process; Unix-like platforms may replace the open file while the old process keeps the old inode and can write stale sidecars); no-replace restore requires hard-link support and fails explicitly with `backup.ErrExclusiveInstallUnsupported` on filesystems without hard links; backup retention/rotation and point-in-time WAL archiving are not implemented; derived idempotency keys of rows written before canonicalization are not rekeyed; runtime tests ran on Windows only (macOS/Linux cross-compiled only); `capture.raw_payloads` defaults to false and ingestion enforces it, but raw provider event redaction/secret filtering is not implemented yet (Phase 6 adapters must redact before supplying raw payloads); contradictory session lifecycle occurrence orders are rejected and rolled back rather than persisted, so callers must resolve occurrence-time contradictions upstream. Deferred: no `alaya event ingest` CLI or MCP server in Phase 2 (ingestion is exposed through `internal/application/lifecycle` and `app.Runtime.EventIngestion` for adapters/MCP in later phases); all later-phase entities and integrations (Experience, Memory, Knowledge, Belief, Seed, Cognitive Runtime, MCP, adapters, skills) remain out of scope, and Phase 3 was implemented separately (see §11).

## 11. Phase 3 Scope and Verification

Delivered (2026-12-20):

- **Design blueprint:** `docs/PHASE3_DESIGN.md` defines domain invariants, proposal payload schemas, approval semantics, schema, and test matrix.
- **Domain (`internal/domain/*`, stdlib only):** `experience.Experience` (required source Events, `[0,1]` confidence), `memory.Memory` (episodic/semantic/procedural, requires source Experiences, active/superseded/archived), `knowledge.Knowledge` (requires evidence refs, candidate/supported/validated/rejected/deprecated), `seed.Seed` (separate strength/confidence/maturity `[0,1]`, requires provenance source, guarded transitions candidate → validated → active with candidate → active rejected), `governance.CognitiveProposal` (pending/accepted/rejected/superseded; only pending can transition), `CognitiveTransition`, and `AuditLog`.
- **Migration `0003_cognitive_state.sql`:** `experiences`, `memories`, `knowledge`, `seeds`, `proposals`, `cognitive_transitions`, `audit_logs`; relational provenance join tables `experience_source_events`, `memory_source_experiences`, `memory_source_events`, `knowledge_source_memories`, `seed_source_experiences`, `seed_source_knowledge` with FKs and stable positions; CHECK constraints for every enum and score; lookup indexes. `0001`/`0002` remain immutable.
- **Application (`internal/application/cognitive`):** `Store`/`Tx` ports; `CreateProposal` validates strict typed payloads, checks an explicit `source_task_id` exists (`cognitive.ErrNotFound` otherwise) and writes only a pending proposal plus its creation transition/audit (never authoritative entities); `ApproveProposal` runs in one transaction (pending check, payload parse/validation, provenance existence checks including task/events/experiences/memories/knowledge/lineage Seeds, entity creation, proposal acceptance, proposal+entity transitions and audit logs); `RejectProposal` records rejection without creating entities; `ListProposals`, `GetProposal`, `GetExperience/Memory/Knowledge`, `ListSeeds`, `InspectSeed`. Seed proposals cannot carry a `status` field and always create `candidate` Seeds.
- **Storage (`internal/storage/sqlite`):** `CognitiveStore` implementing `cognitive.Store`/`Tx`; reads reconstruct provenance in stored order; write failures roll back; sentinel `cognitive.ErrNotFound`.
- **App/CLI:** `app.Runtime.Cognitive()`; `proposal list/approve/reject` and `seed list/inspect` with filters, JSON, `--actor`/`--note` review attribution, and existing uninitialized/pending-migration guards.
- **Tests:** domain tests for Experience/Memory/Knowledge/Seed/Governance; SQLite migration test 0002 → 0003 (data/checksum preservation, tables/indexes, CHECK/FK constraints); application integration tests covering no-side-effects on proposal creation, approve chain with provenance, missing-reference rollback, payload strictness, reject history, Seed lineage, filters/limits, Seed inspection and concurrent approval; CLI tests for proposal/seed flows and error paths. Existing schema-version assertions were updated from 2 to 3.

Verification run on 2026-12-20 (Windows/amd64, Go 1.27.3): `go vet ./...`, `go build ./...`, `go test ./... -count=1` pass; CGO-free cross-compilation passes for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64. Local caveats: the working tree is checked out with CRLF (`core.autocrlf=true`) so `gofmt -l .` flags every file locally while repository blobs are LF-formatted; `go test -race ./...` could not be started locally because CGO was disabled and no C compiler was installed (CI workflow includes the race step). Runtime verification was Windows-only; macOS/Linux are cross-compiled only.

Known Phase 3 limits (Phase 3 snapshot; Phase 4 delivered retrieval, context projection and `seed_activations` — see §12): no CLI/MCP command to create proposals yet (application service is the shared entry point); no Seed adoption workflow yet (candidate Seeds and guarded domain transitions only); `beliefs` remains deferred; `governance.require_seed_approval`/`require_knowledge_review` remain reserved for later automatic-review policy and never bypass explicit review in Phase 3; procedure/implementation details and test matrix are in `docs/PHASE3_DESIGN.md`.

## 12. Phase 4 Scope and Verification

Delivered (2026-12-20):

- **Design blueprint:** `docs/PHASE4_DESIGN.md` defines verified FTS5 facts, retrieval matching/ranking rules, context projection and Seed activation formulas, limits, schema and test matrix.
- **FTS5 verification:** bundled SQLite 3.54.1 reports `ENABLE_FTS5`; the `trigram` tokenizer matches English and CJK substrings of 3+ runes and accelerates `LIKE`; 1–2 rune queries fall back to `LIKE` (probe results recorded in the design doc).
- **Domain (`internal/domain/*`, stdlib only):** `activation.Activation` (required id/seed_id/task_id/created_at, relevance/activation in `[0,1]`); `cogcontext.CognitiveContext`, `MemoryReference`, `KnowledgeReference`, `SeedActivation` (projection validation: unique IDs per section, provenance requirements, score bounds, normalization).
- **Migration `0004_cognitive_runtime.sql`:** `seed_activations` with CHECK scores and FK to `seeds`; `memory_fts` / `knowledge_fts` FTS5 trigram tables with insert/update/delete sync triggers and backfill of existing rows. `0001`–`0003` remain immutable.
- **Retrieval (`internal/application/cognitive/retrieval.go`):** `queryUnits` (lowercase letter/digit runs plus overlapping 2-rune Han bigrams); `SearchMemories`/`SearchKnowledge` with exact IDs, tag/metadata/status filters, default statuses (memory `active`; knowledge `supported`/`validated`), rule-based relevance (`0.8 × coverage + 0.2` phrase bonus; exact ID `1.0`; tag-only `0.8`), deterministic ordering and limits (default 10, max 100); provenance loaded for every hit. SQLite `FindMemories`/`FindKnowledge` select candidates with FTS5 `MATCH` for units of 3+ runes and `LIKE ... ESCAPE` for shorter units.
- **Context projection & activation (`internal/application/cognitive/context.go`):** `BuildContext` retrieves active memories/knowledge (`OR` units, minimum relevance `0.25`), loads every `active` Seed without a list limit (`Store.ListActiveSeeds`), filters by applicability terms, computes `relevance = 0.6 × applicabilityFit + 0.4 × textOverlap` and `activation = relevance × (0.4·strength + 0.3·confidence + 0.3·maturity)`, orders Seeds by activation/relevance, enforces per-section limits (defaults 5/5/3, max 50) and a projected-text budget (default 4000 runes, max 100000), validates the projection before recording selected activations in one transaction and attaching `activation_id`; returns deterministic uncertainties and empty constraints; never modifies Seed rows.
- **App/CLI:** `ListActivations` with seed/task filters; `app.Runtime.Cognitive()` now serves the whole cognitive runtime; CLI adds `memory search`, `knowledge search`, `context build`, `activation list` (filters, `--json`, existing uninitialized/pending-migration guards).
- **Concurrent initialization reliability fix:** `sqlite.Open(create=true)` probes writability with an immediate transaction and retries setup; `init` retries open + migrate + instance metadata on transient `SQLITE_BUSY`/`SQLITE_LOCKED`/`SQLITE_READONLY` errors within `busy_timeout`; `sqlite.IsTransientInitError` exposes the classification. Found during Phase 4 verification when repeated concurrent-init runs exposed a latent readonly-connection race.
- **Tests:** 20 new top-level tests (domain activation/cogcontext, 0003 → 0004 migration/triggers/constraints, query-unit and formula units, retrieval/context/activation integration, Phase 4 CLI flow, plus the review-follow-up tests below), bringing the suite to 164 top-level tests.
- **Phase 4 review follow-up (2026-12-20):** context projection loads all active Seeds through `Store.ListActiveSeeds` (no 1000-row cap), builds and validates the projection before opening the activation transaction, and `activation.Normalize` copies metadata into a fresh map as documented. Tests added: `TestActivationNormalizeCopiesMetadata`, `TestRetrievalTieBreaksByID`, `TestListActiveSeedsHasNoLimit`.

Verification run on 2026-12-20 (Windows/amd64, Go 1.27.3): `go vet ./...`, `go build ./...`, `go test ./... -count=1` pass (164 top-level tests across 19 packages with tests; 22 packages total, 3 without test files); CGO-free cross-compilation passes for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64; the concurrent `init` CLI test passed 15/15 repeated runs after the reliability fix. Local caveats: CRLF checkout makes local `gofmt -l .` flag files (repository blobs are LF); `go test -race` could not start locally because CGO is disabled and no C compiler is present (CI includes it). Runtime verification remains Windows-only; macOS/Linux are cross-compiled only.

Known Phase 4 limits (Phase 4 snapshot; Phase 5 delivered the MCP server — see §13): MCP tools (`alaya_get_context`, `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`) were delivered in Phase 5; `constraints` stays empty until an authoritative constraint source exists; FTS5 trigram indexing is used for 3+ rune units while 1–2 rune units use `LIKE` (linear fallback); no stemming/stopword suppression or vector retrieval; every `BuildContext` appends activation rows (no deduplication); Seed adoption workflow, contribution/evaluation records, beliefs and the Task A → Task B learning loop remain in later phases.

## 13. Phase 5 Scope and Verification

Delivered (2026-12-20):

- **Design blueprint:** `docs/PHASE5_DESIGN.md` records the verified go-sdk facts, the seven tool contracts, service mappings and test matrix.
- **MCP server (`internal/integration/mcp`):** go-sdk `v1.9.1` stdio server built with `mcp.NewServer`; typed inputs/outputs (`mcp.AddTool` infers JSON schemas, validates arguments and emits `structuredContent`); handler errors surface as `isError` tool results. Seven tools: `alaya_get_context` (→ `Cognitive.BuildContext`), `alaya_submit_event` (→ `Ingestion.Ingest`, source `mcp`/`alaya-mcp`, reliability `observed`), `alaya_submit_experience` (pending Experience proposal; `evidence_refs` default to `source_event_ids`, `confidence` defaults to `0.5`), `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`, `alaya_propose_learning` (atomic batch of pending Memory/Knowledge/Seed proposals). No approval/adoption tool and no raw database tools; read-only tools carry `readOnlyHint`.
- **Application additions:** `cognitive.Service.CreateProposals` validates every input first, then inserts all proposals with their creation transitions and audit logs in one transaction (`CreateProposal` delegates to it); `SeedFilter.Query`/`Units` derive query units and match every unit (case-insensitive `LIKE ... ESCAPE`) across name, description, disposition, applicability and expected effect before status/origin filters and limit.
- **CLI:** `alaya serve` opens the existing runtime (same uninitialized/pending-migration guards), wires `Runtime.Cognitive()` and `Runtime.EventIngestion()` into the MCP server and runs `mcp.Server.Run` over an `IOTransport` wrapping injected stdin/stdout (`Options.In` added for tests; stdout carries only MCP protocol messages, logs stay on stderr). Cancellation or client disconnect stops the server cleanly and closes the runtime.
- **Tests:** 15 new top-level tests (2 application, 11 MCP integration, 2 CLI; includes two review follow-up tests), bringing the suite to 179 top-level tests across 20 packages with tests (23 packages total, 3 without test files).
- **Review follow-up (2026-12-20):** event and proposal payloads decode numbers with `UseNumber` via the `jsonObject` input type so large integers keep exact digits (`TestSubmitEventPreservesLargeIntegers`); `alaya_submit_experience` passes `EvidenceRefs` to the proposal input; read-only tool annotations also set `DestructiveHint=false`; `ListSeeds` checks `ctx.Err()`; `alaya serve` logs `mcp server starting`; `TestGetContextToolEmpty` and schema-rejection checks for non-object payloads added; README/`PHASE5_DESIGN.md`/historical limitation notes corrected.

Verification run on 2026-12-20 (Windows/amd64, Go 1.27.3): `go vet ./...`, `go build ./...`, `go test ./... -count=1` pass (179 top-level tests; 20 packages with tests of 23); CGO-free cross-compilation passes for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64. Local caveats: CRLF checkout makes local `gofmt -l .` flag files (repository blobs are LF); `go test -race` could not start locally because CGO is disabled and no C compiler is present (CI includes it). Runtime verification remains Windows-only.

Known Phase 5 limits: Claude Code / Codex adapters, hooks and Agent Skill arrive in Phase 6; stdio transport only (no HTTP/SSE, daemon mode or authentication); no MCP resources/prompts/sampling; no approval/rejection tool over MCP (review stays in the CLI); events submitted through the generic tool carry source `mcp` (provider-specific tagging belongs to the adapters); unlike `alaya_submit_event`, proposal-creating tools have no idempotency key; Seed adoption workflow, contribution/evaluation records and the Task A → Task B learning loop remain in Phase 7.

