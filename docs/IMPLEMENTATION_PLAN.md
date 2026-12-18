# ALAYA — Implementation Plan

**Source of truth:** [mvp-design.md](mvp-design.md) (Technical Architecture & Implementation Specification v0.1)
**Status:** Phase 1 implemented and verified. Phase 2 is **not** started (per the workflow, Phase 1 results are presented for review first).
**Last updated:** 2026-12-18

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

**Phase 1 scope is narrower still:** project foundation only (config, logging, SQLite connection, migration framework, CLI entry point, `version`/`init`/`status`/`doctor`/`config show`, tests, docs). No domain entities, MCP server, adapters or skills yet.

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
| 7 | Sample config has `raw_payloads: true`, while principles say "no secret capture by default" | Defaults follow the sample. Payload capture is implemented by adapters in Phase 6 and must apply redaction/secret filtering before persisting; Phase 1 persists no external payloads. Revisit in Phase 6 | config defaults; Phase 6 |
| 8 | CLI list includes `alaya serve` | Not implemented or stubbed in Phase 1; arrives with the MCP server in Phase 5 | — |
| 9 | Exit code / error surface | Any command error: non-zero exit with a single `alaya: <error>` line on stderr (no usage dump). `doctor` exits 1 if any check fails. `status` exits 0 when uninitialized and prints an explicit hint | `cmd/alaya/main.go`, `internal/cli` |
| 10 | Where logs go | Structured `slog` logs go to **stderr**; stdout is reserved for command output so `config show`/`status` stay pipeable. Level/format come from config | `internal/logging`, `internal/cli` |

### 1.5 Technical decisions verified before coding

| Need | Verified options (2026-12-18) | Decision |
|---|---|---|
| Go MCP SDK | Official `github.com/modelcontextprotocol/go-sdk` latest **v1.9.1** (Apache-2.0 with MIT transition notice; `go 1.25.0` directive) | Planned for Phase 5; not added now |
| SQLite driver | `modernc.org/sqlite` latest **v1.64.0** (BSD-3-Clause; pure Go; requires Go ≥ 1.26.0) vs `mattn/go-sqlite3` v1.14.55 (CGO) | **modernc.org/sqlite** |
| Migration library | `pressly/goose/v3` **v3.30.2** (MIT; go 1.26.0), `golang-migrate/migrate/v4` **v4.20.1** (MIT; go 1.25.11) | In-repo runner for Phase 1; see D8 |
| CLI | `spf13/cobra` **v1.10.2** (Apache-2.0) | Adopted |
| YAML | `gopkg.in/yaml.v3` **v3.0.1** (MIT + Apache-2.0) | Adopted |
| UUID | `google/uuid` **v1.6.0** (BSD-3-Clause) | Adopted |
| Go version | Local go1.25.0; modernc v1.64.0 requires `go >= 1.26.0` (toolchain auto-switch) | `go 1.26.0` in go.mod |

Full rationale, licenses and rejected alternatives: [TECHNICAL_DECISIONS.md](TECHNICAL_DECISIONS.md).

## 2. Package Structure

Actual Phase 1 tree:

```text
alaya/
├── cmd/
│   └── alaya/
│       └── main.go              entry point: signal context, error/exit handling
├── internal/
│   ├── app/                     composition root; owns Runtime lifecycle (open DB, close)
│   ├── buildinfo/               version/commit/date (ldflags + VCS build info)
│   ├── cli/                     Cobra commands: version, init, status, doctor, config show
│   ├── config/                  config schema, precedence, path resolution, validation, template
│   ├── logging/                 slog logger factory (text/json, level)
│   └── storage/
│       └── sqlite/              connection/DSN, migrations runner, instance meta, health probes
├── migrations/
│   ├── embed.go                 //go:embed *.sql
│   └── 0001_init.sql            alaya_meta table
├── docs/
│   ├── mvp-design.md            specification
│   ├── IMPLEMENTATION_PLAN.md   this document
│   └── TECHNICAL_DECISIONS.md   decisions and verified dependency facts
├── go.mod
├── go.sum
└── README.md
```

Planned packages, created only when their phase gives them concrete code (spec §5):

| Package | Phase | Responsibility |
|---|---|---|
| `internal/domain/{agent,event,experience,memory,knowledge,belief,seed,goal,governance}` | 2–3 (belief/goal only if a workflow needs them) | Pure domain models, validation, state transitions, lifecycle event types, governance rules |
| `internal/application/{task,context,experience,memory,knowledge,seed,evaluation}` | 2–4, 7 | Application services coordinating domain + repositories; shared by CLI and MCP |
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

Target dependency rules (mandatory from Phase 2 onward):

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
- Do not introduce generic repositories or interfaces per struct; interfaces only at these seams. An architecture test (Phase 2) will assert the domain import allow-list via `go list -deps`.

## 4. SQLite Strategy

- **Driver:** `modernc.org/sqlite` (pure Go, no CGO). Driver name: `sqlite`. Keeps one executable per platform (Windows/macOS/Linux) without a C toolchain.
- **Connection setup** (`internal/storage/sqlite/sqlite.go`): DSN is built with `net/url` (paths with spaces/# are escaped) and sets per-connection pragmas: `busy_timeout(<ms from config>)`, `foreign_keys(1)`, `journal_mode(WAL)`, `synchronous(NORMAL)`, plus `_txlock=immediate` so transactions take the write lock at `BEGIN` and respect `busy_timeout` across processes.
- **Pool:** one open connection per process (`SetMaxOpenConns(1)`). Each CLI invocation / MCP stdio process owns its handle; cross-process contention (e.g. CLI while an agent's MCP process runs) is handled by WAL + `busy_timeout` + immediate transactions.
- **No accidental creation:** opening an existing database uses URI `mode=rw` and returns `ErrNotExist` if the file is missing; only `alaya init` uses `mode=rwc`. `status`/`doctor` never create a database.
- **Migrations:** SQL files in `migrations/NNNN_name.sql`, embedded in the binary. Runner records `schema_migrations(version, name, checksum, applied_at)`.
  - Each migration runs in its own transaction; failure rolls back that migration completely and earlier migrations remain applied.
  - After acquiring the write lock, the runner re-checks the version row, so concurrent `init` invocations are safe (second one skips or verifies checksum).
  - Released migrations are immutable: checksum mismatch is a hard error. A database newer than the binary is rejected with an upgrade hint.
  - No down migrations in Phase 1: recovery is fix-forward with a new migration or restore from backup. A multi-statement file is executed in one transaction.
- **Schema conventions:** UUIDv4 `TEXT` primary keys; UTC RFC3339Nano `TEXT` timestamps; relational columns for core fields; JSON in `TEXT` columns for payloads/metadata/list-of-references. Foreign keys are declared where the referenced row is guaranteed to exist; `events` correlation columns (agent/session/task) are deliberately not FK-enforced because events may arrive before entities are materialized or with partial lifecycle info (§7.1) — revisit in Phase 2.
- **Migration roadmap:** `0001_init.sql` → `alaya_meta`. Phase 2 migration → `agents`, `sessions`, `tasks`, `events` (idempotency unique key). Phase 3 migrations → `experiences`, `memories`, `knowledge`, `seeds`, `seed_activations`, `proposals`, `cognitive_transitions`, `audit_logs`; `beliefs` only if a concrete workflow needs it. FTS5 indexes are added with memory/knowledge search in Phase 4 and are treated as rebuildable derived data.
- **Backup/recovery:** `alaya backup create` / `restore <file>` and integrity verification are scheduled into Phase 2 (before real cognitive data starts accumulating). Restore must be explicit and verified.

## 5. MCP Integration Strategy

- **Phase 5 server:** `internal/integration/mcp` using the official `github.com/modelcontextprotocol/go-sdk` (v1.9.1 verified; dependency added only when the server is implemented), stdio transport exposed by `alaya serve`, started through `internal/app` like every other command.
- **Tools = the seven application interfaces in §11.1:** `alaya_get_context`, `alaya_submit_event`, `alaya_submit_experience`, `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`, `alaya_propose_learning`.
- Thin adapters: validate inputs, call `internal/application` services shared with the CLI, return structured JSON with provenance references. Explicit errors. No raw database or unrestricted mutation tools. `alaya_propose_learning` only creates pending proposals — never adopts.
- Multiple agents may each launch their own stdio ALAYA process against the same local database; relies on the SQLite concurrency settings in §4. No daemon/HTTP API unless real contention or requirements justify it.
- **Phase 6 adapters:** Claude Code and Codex integration via MCP registration + `skills/alaya/SKILL.md` + supported lifecycle hooks. Normalization into the unified `LifecycleEvent` happens in `internal/integration/{claude,codex}`; raw payloads and source reliability are preserved; capability differences are documented rather than faked.

## 6. Development Milestones

| Phase | Scope | Acceptance gate | Status |
|---|---|---|---|
| **1 — Project Foundation** | Go module, config, logging, CLI, SQLite connection, migration framework, `version`/`init`/`status`/`doctor`/`config show`, tests, docs | `init` works & is repeatable; `status` reports DB state; migrations apply; clean startup/shutdown; required toolchain commands pass | **Done** |
| **2 — Core Domain & Lifecycle Protocol** | `domain/{agent,event}` + session/task; `LifecycleEvent` protocol types; `EventIngestionService`; idempotency via DB uniqueness; correlation rules §7.5; migration `0002`; repositories; backup/restore + integrity checks; CLI `event list` | Simulated events from two providers normalize; duplicates are safely rejected; raw payloads preserved; session/task links traceable; backup/restore tested | Next |
| **3 — Cognitive State** | Experience, Memory, Knowledge, Seed, Proposal domain + persistence; provenance links; `cognitive_transitions`/`audit_logs`; CLI `proposal list/approve/reject`, `seed list/inspect` | Experiences reference source events; memories reference experiences; knowledge references evidence; Seed candidates reviewable; proposal ≠ adoption | Planned |
| **4 — Cognitive Runtime** | Retrieval (exact id/tag, FTS5, metadata filters, applicability filters), relevance ranking, context projection, limits, Seed activation recording | Relevant context retrieved with provenance; irrelevant records excluded; activation recorded independently from Memory retrieval; context limits enforced | Planned |
| **5 — MCP Server** | go-sdk stdio server, seven tools, structured inputs/outputs, error handling, integration tests | External MCP client retrieves context, submits events/experiences/proposals, searches memory/knowledge/seeds | Planned |
| **6 — Agent Integrations** | Claude Code adapter, Codex adapter, Agent Skill, supported hooks, installation docs | Both agents connect, retrieve context and submit events with distinct payloads normalized to the protocol; limitations documented | Planned |
| **7 — Cognitive Learning Loop** | Experience evaluation, memory/knowledge/seed proposals, adoption, activation, contribution/evaluation records, Task A → Task B E2E test | Task A → learning → Task B works; transitions traceable; governance enforced; observable difference between context conditions with conservative causal claims | Planned |

Every phase must leave the repository buildable and testable.

## 7. Testing Strategy

- **Unit tests:** config defaults/precedence/path resolution/validation/template round-trip; logging level/format behavior; migration file parsing and checksum calculation. Later: domain validation/state transitions, proposal adoption rules, Seed lifecycle, context ranking, governance constraints.
- **SQLite integration tests (real SQLite on `t.TempDir()` files, no mocks):** DSN pragmas (WAL, foreign_keys, busy_timeout, synchronous), real FK enforcement, special characters in database path, missing-file non-creation, migration apply/idempotency/status-without-mutation/checksum immutability/newer-DB rejection/rollback on bad multi-statement migration, instance meta idempotency, Inspect and integrity_check.
- **CLI integration tests:** build the real command tree with injected writers, environment lookup and home/config hooks; every test runs in a `t.TempDir()` sandbox with `--home` or `ALAYA_HOME` so the real user profile is never touched. Covers full init → status → doctor → config show lifecycle, repeated init preserving config, invalid config errors, env/flag precedence, pending-migration detection, cancelled context.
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
9. **Backup/restore not yet available.** Must land in Phase 2 before data worth keeping is stored.
10. **Go 1.26 requirement.** modernc v1.64.0 requires Go ≥ 1.26.0; documented in README, toolchain auto-download works.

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
