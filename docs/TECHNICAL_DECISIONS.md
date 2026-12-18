# ALAYA — Technical Decisions

**Verification date:** 2026-12-18 (Phase 1 foundation, Phase 2 addendum and Phase 2 acceptance/reliability fixes; see D16–D22)
**How verified:** module versions listed with `go list -m -versions <module>`; licenses and `go` directives read from the downloaded module cache (`go mod download -json` → `LICENSE`, `go.mod`); driver behavior read from the installed `modernc.org/sqlite` source and proven by integration tests. "Latest" means latest version available from the configured module proxy at verification time.

**Maintenance indicators:** latest publish times observed via `go list -m -json <module>@<version>` on 2026-12-18: modernc.org/sqlite v1.64.0 → 2026-12-01; modelcontextprotocol/go-sdk v1.9.1 → 2026-12-07; goose v3.30.2 → 2026-11-25; golang-migrate v4.20.1 → 2026-09-09; cobra v1.10.2 → 2025-12-03; google/uuid v1.6.0 → 2024-01-23; gopkg.in/yaml.v3 v3.0.1 → 2022-05-27 (no newer v3 release; stable, still the canonical v3 YAML module).

**Platform verification:** `go build ./...` succeeds with `CGO_ENABLED=0` for windows/amd64 (host), darwin/arm64, linux/amd64 and linux/arm64. CLI runtime behavior and tests were verified on Windows only; macOS/Linux runtime was not exercised (cross-compilation only).

**Phase status:** Phase 1 (Project Foundation) — Done; Phase 2 (Core Domain & Lifecycle Event Protocol) — Done, including the acceptance/reliability fixes (D17, D18, D20, D22); Phase 3 (Cognitive State) is the next milestone and has not started.

## Current dependency set (direct)

| Module | Version | License (from module cache) | Platform / Go | Why chosen |
|---|---|---|---|---|
| `github.com/spf13/cobra` | `v1.10.2` | Apache-2.0 | pure Go (`go 1.15` directive) | Standard Go CLI framework; subcommands, persistent flags, testable command tree; required by spec |
| `gopkg.in/yaml.v3` | `v3.0.1` | MIT + Apache-2.0 (dual) | pure Go | YAML config parsing/encoding with strict unknown-field detection |
| `modernc.org/sqlite` | `v1.64.0` | BSD-3-Clause | pure Go, requires `go >= 1.26.0` | CGO-free, cross-platform SQLite driver for `database/sql`; single executable, no C compiler |
| `github.com/google/uuid` | `v1.6.0` | BSD-3-Clause | pure Go | RFC 4122 UUIDv4 for stable IDs |

Indirect (transitive, kept automatically by `go mod tidy`): `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory`, `github.com/dustin/go-humanize`, `github.com/ncruces/go-strftime`, `github.com/remyoudompheng/bigfft`, `golang.org/x/sys` (modernc sqlite); `github.com/spf13/pflag`, `github.com/inconshreveable/mousetrap`, `github.com/mattn/go-isatty` (cobra).

Standard library used instead of dependencies: `log/slog` (logging), `database/sql` (database access), `encoding/json`, `net/url` (DSN), `crypto/sha256`, `embed`.

## Decision log

### D1 — Go version: 1.26

- Installed toolchain at start: `go1.25.0`. `modernc.org/sqlite@v1.64.0` declares `go 1.26.0`; `go get` auto-switched to the Go 1.26 toolchain (auto-download) and set `go 1.26.0` in `go.mod`.
- Observed build toolchain: `go1.26.0 windows/amd64` (`GOTOOLCHAIN=auto`). Spec §4.2 asks for the latest stable Go at implementation time.
- Consequence: project requires Go 1.26+ (documented in README). If a pinned older Go toolchain is required, downgrade `modernc.org/sqlite` to a release compatible with it instead of lowering the language version.

### D2 — Module path: `github.com/alaya-agi/alaya`

Taken from the repository's existing git remote (`git@github.com:alaya-agi/alaya.git`) rather than invented.

### D3 — SQLite driver: `modernc.org/sqlite` v1.64.0

- Pure Go translation of SQLite → no CGO, no C compiler, simple cross-compilation for Windows/macOS/Linux, single executable (spec §4.2).
- Registered `database/sql` driver name: `sqlite`.
- Verified in integration tests: multi-statement `Exec` inside transactions works; `_pragma` DSN parameters apply to connections; `file:` URI with escaped path (spaces, `#`) works; `_txlock=immediate` accepted; SQLite reports 3.54.1 at runtime.
- Rejected: `github.com/mattn/go-sqlite3` (latest listed `v1.14.55`) — requires CGO and a C toolchain per target, conflicting with frictionless single-binary Windows/macOS/Linux builds. Trade-off accepted: larger binary and different performance profile than CGO SQLite; revisit only with measurements.

### D4 — CLI framework: Cobra v1.10.2

- Apache-2.0; de facto standard; subcommand tree + persistent flags (`--home`, `--config`) + easy test injection of writers.
- Errors are printed by `main` only (`SilenceUsage`/`SilenceErrors`) so failures stay one actionable line.

### D5 — YAML: gopkg.in/yaml.v3 v3.0.1

Dual MIT/Apache-2.0. `yaml.Decoder.KnownFields(true)` rejects unknown keys — a typo in `config.yaml` fails loudly instead of being silently ignored. Struct tags keep the YAML schema equal to the spec example.

**Phase 1 review amendment:** strict decoding also rejects multiple YAML documents. After decoding the first document, `yaml.Decoder.Decode` is called again; EOF is accepted, a trailing empty document (e.g. a final `---` or comments, decoded as a `DocumentNode` containing an empty `!!null` scalar) is tolerated, and any document with content fails with `parse yaml: multiple YAML documents are not supported`.

### D6 — UUID: google/uuid v1.6.0

BSD-3-Clause. Used for instance IDs now, domain entity IDs from Phase 2.

### D7 — Logging: standard library `log/slog`

Spec lists slog. No third-party logging dependency. Text/JSON handler chosen by `logging.format`; level by `logging.level`. Output goes to stderr; logs never include payload contents. Startup/shutdown, database open, configuration created/kept and migration application are logged (`internal/app`, `internal/cli`, migration runner).

### D8 — Migrations: in-repo embedded SQL runner (no migration library)

Candidates verified:

| Candidate | Version | License | `go` directive | Assessment |
|---|---|---|---|---|
| `github.com/pressly/goose/v3` | `v3.30.2` | MIT | `go 1.26.0` | Mature, embedded SQL support; rejected for now because it brings a broad dependency module graph (multiple database drivers) for a SQLite-only local app |
| `github.com/golang-migrate/migrate/v4` | `v4.20.1` | MIT | `go 1.25.11` | Mature; rejected for the same dependency-surface reason plus driver/dialect wiring |
| In-repo runner | — | project code | — | **Chosen** |

Implemented requirements (all covered by tests in `internal/storage/sqlite/migrate_test.go`):

- Files named `NNNN_name.sql`, embedded with `//go:embed *.sql` (`migrations/`), loaded in version order; bad names, zero versions, duplicates and empty files rejected.
- `schema_migrations(version INTEGER PRIMARY KEY, name, checksum SHA-256, applied_at)`.
- One transaction per migration; failure rolls back everything in that file; earlier migrations stay applied; re-running resumes from the failed one.
- Concurrent safety: each migration transaction (`_txlock=immediate`) re-reads the version row after acquiring the write lock and skips if another process already applied it (verifying the checksum).
- Released migrations are immutable: checksum mismatch errors in both `Status` and `Apply`.
- Database newer than the binary is rejected with an upgrade message.
- `Status` is read-only: it never creates `schema_migrations` or touches the schema.
- No down migrations: recovery = fix-forward migration or restore backup. Revisit if operational needs grow.
- Concurrent `init` verified empirically: three simultaneous `alaya init` processes against one fresh data directory all exited 0 — one applied the migration, two reported the schema up to date — and a follow-up `doctor` passed all checks.

### D9 — MCP SDK: official `github.com/modelcontextprotocol/go-sdk` (Phase 5)

- Verified latest: `v1.9.1`. `go.mod` directive: `go 1.25.0`. License file: project is transitioning from MIT to Apache-2.0 (new contributions Apache-2.0; existing MIT contributions remain MIT until relicensed).
- **Not added to `go.mod` in Phase 1** because nothing imports it; the spec asks to avoid unnecessary dependencies. Decision: use this official SDK for the stdio MCP server in Phase 5; re-verify API and version before adding.

### D10 — Configuration model, precedence, validation

- Schema mirrors spec §12.1: `version`, `data.directory`, `storage.{driver,path,busy_timeout}`, `runtime.{max_context_items,max_context_tokens}`, `capture.{events,tool_details,raw_payloads,retention_days}`, `governance.{require_seed_approval,require_knowledge_review}`, `logging.{level,format}`.
- Data directory precedence (highest first): `--home` flag > `ALAYA_HOME` env > config `data.directory` > OS default. Config file: `--config` flag > `ALAYA_CONFIG` env > `<data dir>/config.yaml`. Other keys: config file > built-in defaults.
- Paths: `~` expands to the user home; `data.directory` relative paths resolve against the config file's directory; `storage.path` relative paths resolve against the data directory (empty → `alaya.db`). `config show` and `init` outputs show resolved absolute paths.
- Validation: `version == 1`; `storage.driver == "sqlite"`; non-negative `busy_timeout`, context limits and `retention_days`; `logging.level` ∈ {debug,info,warn,error}; `logging.format` ∈ {text,json}; non-empty data dir/storage path. All problems are returned together with the config file path.
- Unknown YAML keys are rejected (strict decode), as are multiple YAML documents (D5). Empty config file = defaults.
- **Phase 1 review amendment:** default `capture.raw_payloads` is `false` (no secret capture by default); tests and generated config template reflect this.
- `alaya init` writes a config only when none exists. **Phase 1 review amendment:** `config.CreateNew` writes the full YAML to a temporary file in the config directory and publishes it with an exclusive hard link (`os.Link` fails if the destination exists), falling back to `O_EXCL` creation where hard links are unavailable; temporary files are always removed. Concurrent `init` runs therefore never observe a partial file, never overwrite an existing config, and exactly one caller gets `created=true` (logged as `configuration created`); others log `configuration kept` and report `existing, unchanged`. On Windows the data directory is written as an absolute path; on Unix-like systems a path under the home directory is abbreviated with `~`.

### D11 — Local data layout

- OS default: Windows `%AppData%\alaya` via `os.UserConfigDir()`; macOS/Linux `~/.alaya` (spec §10.5). `--home`/`ALAYA_HOME` relocate everything, including where the default config file is looked up.
- `init` creates `<data dir>/`, `logs/`, `backups/`, `skills/` with mode 0700 and `alaya.db` inside it.
- No sensitive conversation payloads are captured in Phase 1.

### D12 — SQLite connection and transaction policy

- DSN built via `net/url` as `file:///...` with query parameters: repeated `_pragma=busy_timeout(<ms>)`, `foreign_keys(1)`, `journal_mode(WAL)`, `synchronous(NORMAL)`, `_txlock=immediate`, `mode=rwc` (init only) or `mode=rw`.
- `BusyTimeout` comes from `storage.busy_timeout` (milliseconds, default 5000, 0 disables waiting).
- `SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, `SetConnMaxLifetime(0)`: one connection per process removes intra-process lock contention; inter-process contention is handled by WAL + busy timeout + immediate transactions (spec §3.3: multiple agent processes may open the same local DB).
- Existing-database opens refuse to create a missing file (`ErrNotExist`); only `init` creates.
- **Concurrent-open hardening (Phase 2 verification):** switching a freshly created database to WAL inside connection pragmas requires a brief exclusive lock that SQLite may report as `SQLITE_BUSY` (code 5/6) without consulting the busy handler when several processes initialize the same file at once. `sqlite.Open` therefore retries connection setup with bounded backoff (10 ms → 200 ms) up to the configured `busy_timeout`, honoring context cancellation; each failed attempt closes its pool and starts from a fresh connection so pragmas are applied cleanly. Verified with 20 consecutive runs of the 6-worker concurrent `init` test and 3 full-suite runs.

### D13 — IDs and timestamps

- IDs: UUIDv4 strings (`google/uuid`), stored as `TEXT`.
- Timestamps: UTC, formatted `time.RFC3339Nano` (`TEXT`) for `alaya_meta` and `schema_migrations`; status displays UTC seconds. Lifecycle tables (D19) store UTC timestamps in a fixed-width layout (`2006-01-02T15:04:05.000000000Z`) so SQLite lexicographic `ORDER BY` / range comparisons match chronological order; reads parse with `time.RFC3339Nano`.

### D14 — Errors and exit behavior

- Explicit, wrapped errors with path/context; `doctor` prints `[ OK ]` / `[WARN]` / `[FAIL]` with actionable hints and exits non-zero on any failure.
- `status` on an uninitialized directory reports "not initialized" with the next command to run and exits 0 (it is a report, not a failure).
- Ctrl+C / SIGTERM cancels the command context (signal-aware `main`); in-flight SQL operations receive the cancelled context; tests cover cancelled-context abort of `init`.

### D15 — Build version metadata

- `internal/buildinfo` values overridable with `-ldflags "-X github.com/alaya-agi/alaya/internal/buildinfo.Version=..."`; defaults `dev`/`none`/`unknown`, filled from Go's embedded VCS build info (commit, time, dirty suffix) when available.

### D16 — Phase 1 review amendments (CI, config defaults, YAML boundaries)

- **Strict YAML multi-document rejection:** D5 amendment above; tested in `internal/config/config_test.go` (`TestValidationErrors`, `TestYAMLDocumentBoundary`). A trailing empty document is tolerated; any second document with content is rejected.
- **`capture.raw_payloads: false` default:** aligns with the "no secret capture by default" principle; `TestDefault` asserts false and `TestLoadFromFileResolvesPaths` covers explicit opt-in.
- **Exclusive atomic config creation:** `config.CreateNew` (temp file + `os.Link` / `O_EXCL` fallback); tested by `TestCreateNewIsExclusiveAndAtomic`, `TestCreateNewConcurrent` and the CLI test `TestConcurrentInitCreatesConfigOnce` (all workers succeed, exactly one `created`, one shared instance ID, valid unchanged config, no temp files left).
- **GitHub Actions CI:** `.github/workflows/ci.yml` on `ubuntu-latest` with `actions/setup-go@v5` (`go-version-file: go.mod`, module cache): `gofmt -l .` gate, `go vet ./...`, `go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`, and `CGO_ENABLED=0` cross-compiles for windows/amd64, darwin/arm64, linux/amd64 and linux/arm64.

### D17 — Lifecycle event protocol and idempotency key

- `internal/domain/event.LifecycleEvent` is provider-independent and stdlib-only. Fields: ID, protocol version (`"1"` default), source (provider, adapter, provider version), agent ID, session ID (optional), task ID (optional), event type, occurred-at, observed-at, normalized JSON payload, raw provider event (optional), correlation ID (optional), idempotency key, reliability (`authoritative`/`observed`/`inferred`), metadata.
- Known event types: `session.started|ended`, `task.started|updated|completed|failed|aborted`, `prompt.submitted`, `tool.started|completed|failed`, `context.compacted`, `experience.submitted`. Unknown types are valid, accepted and stored verbatim.
- `Normalize` converts timestamps to UTC and replaces an empty payload with `{}`. `Validate` checks required fields, reliability, valid JSON payload/raw event, and idempotency key length ≤ 512.
- **Raw payload capture policy:** `IngestionOptions.PreserveRawPayloads` mirrors `capture.raw_payloads` (default `false`, safe by default). `app.Runtime.EventIngestion` passes the loaded config value. When disabled, `RawEvent` is dropped before validation/persistence (the normalized `Payload` is still stored); when enabled, the supplied raw provider event is preserved verbatim. Idempotency keys ignore raw events, so redelivery with an altered raw event still deduplicates.
- **Idempotency key:** caller-supplied keys are preserved. Otherwise `event.ComputeIdempotencyKey` derives `sha256:<hex>` from length-prefixed fields: provider, adapter, agent ID, session ID, task ID, event type, occurred-at (UTC RFC3339Nano), correlation ID and **canonical JSON payload** (see below). Event ID, observed-at, reliability, metadata and raw event are deliberately excluded so redelivery/re-normalization of the same occurrence deduplicates. SQLite enforces uniqueness on `events.idempotency_key`; ingestion returns the existing event with `Duplicate=true` (logging `duplicate event rejected` without payload contents). Reusing an event ID with different logical content returns `ErrEventIDConflict`; agent/session/task ownership mismatches return `ErrAgentConflict`/`ErrSessionConflict`/`ErrTaskConflict` and roll back the whole transaction.
- **Canonical JSON (Phase 2 acceptance fix):** `event.CanonicalJSON` is a stdlib-only deterministic encoder. Empty payload = `{}`; insignificant whitespace removed; object keys sorted lexicographically (UTF-8 byte order); array order preserved; strings decoded and re-encoded so escape spellings (`\u0061` vs `a`, surrogate pairs) match; numbers normalized lexically to `<sign><significant digits>e<decimal exponent>` with no leading/trailing zeros (equivalent forms `1`, `1.0`, `1e0`, `100e-2` coincide; `-0` becomes `0`; distinct values and integers beyond float64 precision remain distinct because numbers are never converted to float64). Invalid JSON (including trailing data after the first value) is rejected with an error. `ComputeIdempotencyKey` hashes the canonical form, but `LifecycleEvent.Payload` is never rewritten: ingestion stores and returns the original normalized payload; the raw provider event policy (`PreserveRawPayloads`, default false) is unchanged; invalid JSON payloads are still rejected by `Validate` (the key function deterministically falls back to raw bytes so validation remains the single rejection point).
- **Compatibility note (derived keys):** canonicalization changes derived keys for payloads whose raw bytes were not already canonical. Rows written by earlier Phase 2 builds with raw-payload-derived keys still load and query normally, but redelivering such an event with differently formatted JSON may derive a canonical key that does not match the old row and be stored as a new event. Fresh databases/events use canonical keys; no online rekey migration is provided (Phase 2 is not yet released).

### D18 — Session/task correlation and inferred associations

- Priority order (spec §7.5): (1) explicit provider task ID → (2) correlation ID → (3) existing active task in the same session → (4) create a new task. Rule 1 keeps the provider task ID as the task ID; rule 2 reuses the task that earlier events with the same correlation ID were associated with (a correlation ID mapping to more than one task returns `ErrAmbiguousCorrelation`), otherwise creates a task with a generated UUID and records `correlation_id` in task metadata; rule 4 creates a UUID task.
- **Inferred marking:** every ingested event records `metadata["alaya.correlation.basis"]` (`explicit_task_id`, `correlation_id`, `active_session_task`, `new_task`, `unassigned`) and, when a task is associated, `metadata["alaya.association.reliability"]` (`explicit` for rules 1–2, `inferred` for rules 3–4); `IngestResult.Correlation` exposes the same. Source `reliability` is preserved as supplied and never upgraded or downgraded.
- **Session-scoped events:** `session.started`/`session.ended` without explicit task/correlation IDs are stored with no task (`basis=unassigned`); they create/materialize the session and update its deterministic projection inside the same transaction; sessions and agents are materialized from events inside the same transaction.
- **No silent merges:** assigning an existing task requires matching agent and (when both present) session; otherwise a conflict error rolls back the transaction. A terminal task is never reused as an active session task; the first terminal state wins (`Task.Finish`), so late/out-of-order terminal events do not overwrite it. Task title/description/goal are lifted from payload fields `title`/`description`/`goal` with fallbacks (`"Untitled task"` or the first description line truncated to 80 runes).
- **Session lifecycle projection (Phase 2 reliability fix, out-of-order events):** immutable lifecycle events are never discarded. Ingestion recomputes the derived state inside the ingestion transaction from the complete occurrence history for the session (`lifecycle.Tx.SessionProjectionInputs` plus the current event) with `session.Session.ApplyProjection`; `Start`/`End` remain direct state transitions for callers that own the lifecycle, and `ObserveStarted`/`ObserveEnded` remain monotonic single-event helpers for direct callers (`ObserveEnded` also keeps the earliest end). Projection rules: `StartedAt` is the earliest occurrence time among all accepted events for the session (including non-lifecycle events; if no inputs exist the previous `StartedAt` is kept); `EndedAt` is the earliest occurrence time among accepted `session.ended` events; `Status` is `ended` iff at least one `session.ended` is accepted (`active` otherwise). Tie-breaking is by occurrence time, so for any consistent event set the final projection is identical for every ingestion order. A stale or repeated `session.started` therefore never reopens an ended session; repeated distinct `session.started`/`session.ended` events remain in history and only tighten the earliest boundaries (exact redeliveries deduplicate by idempotency key). Equal timestamps are allowed: a zero-duration session has `StartedAt == EndedAt`, and repeated lifecycle events at the same timestamp are accepted if their event identity differs. Consistency invariant: every accepted start must occur at or before every accepted end (`max(started) <= min(ended)`). An input violating it returns `session.ErrLifecycleConflict`; ingestion wraps it as `lifecycle.ErrSessionLifecycleConflict` and rolls back so the conflicting event is not persisted (never silently discarded). A session materialized first by a non-lifecycle event uses the earliest accepted occurrence for `StartedAt`, so a later `session.ended` occurring before a previously seen non-lifecycle event yields `StartedAt == EndedAt` at the earliest occurrence rather than conflicting. When task correlation resolves the event's session ID from an existing task, ingestion also updates that session projection in the same transaction. Task terminal behavior stays consistent: `Task.Finish` preserves the first recorded terminal status/timestamp and `applyTaskEvent` never reverts a terminal task on stale events.

### D19 — Migration 0002 and SQLite persistence

- `migrations/0002_lifecycle_core.sql` adds `agents`, `sessions`, `tasks`, `events` (minimum necessary columns), CHECK constraints (`sessions.status`, `tasks.status`, `events.reliability`), `events.idempotency_key UNIQUE`, and indexes: `idx_sessions_agent_started`, `idx_sessions_status`, `idx_tasks_session_status_started`, `idx_tasks_agent_started`, `idx_tasks_status`, `idx_events_task_occurred`, `idx_events_session_occurred`, `idx_events_agent_occurred`, `idx_events_type_occurred`, `idx_events_correlation`, `idx_events_occurred`.
- `0001_init.sql` is untouched; upgrade tests start from a 0001-only database, verify pending status, then apply 0002 and confirm the 0001 checksum and `alaya_meta` rows are preserved.
- Foreign keys are enforced: `events.agent_id` and `sessions.agent_id` reference `agents(id)`; `tasks.agent_id` references `agents(id)`; `events.session_id`/`events.task_id` and `tasks.session_id` are nullable FKs (partial lifecycle info without a session/task is represented as NULL rather than an invented row).
- `internal/storage/sqlite.LifecycleStore` implements `lifecycle.Store`/`Tx` (including `SessionProjectionInputs`, which lists occurrence times of accepted events for a session inside the ingestion transaction); SQLite UNIQUE violations on `events.idempotency_key` / `events.id` map to `lifecycle.ErrDuplicateIdempotencyKey` / `ErrDuplicateEventID`; missing rows map to `lifecycle.ErrNotFound`. Metadata is stored as JSON object text; nil maps round-trip as empty maps.

### D20 — Backup and restore strategy

- **Create:** `VACUUM INTO ?` (parameterized) writes a consistent snapshot even while the source connection is open. The destination must not exist; `alaya backup create` uses `<data directory>/backups/alaya-<UTC yyyymmddThhmmssZ>-<8 hex>.db`, then verifies the snapshot read-only. A snapshot failing verification or retaining pending migrations is deleted and reported as an error.
- **Read-only verification:** dedicated DSN with `mode=ro`, `busy_timeout` and `foreign_keys(1)` — it never sets `journal_mode` or `synchronous` and never writes to the file. Checks: SQLite header/connectivity, `PRAGMA integrity_check` = ok, `PRAGMA foreign_key_check` = 0 violations, `schema_migrations` exists (rejects non-ALAYA SQLite files), and `Status` against the binary's migration set (rejects checksum mismatches and databases newer than the build).
- **Restore:** `alaya backup restore <file> [--replace]`. Refuses to touch an existing database without `--replace` (`backup.ErrTargetExists` with a hint). Validates the source read-only, copies it to a temporary file next to the target, opens the staged copy with the normal DSN, applies pending migrations (so older backups upgrade on restore), sets `PRAGMA journal_mode = DELETE` to fold WAL back into one self-contained file, closes it, verifies the staged file read-only (integrity, FKs, zero pending migrations), then installs:
  - **Explicit replace** (`--replace` and the target existed at start): atomic `os.Rename(staged, target)`; replace mode is never used as a fallback for a no-replace install.
  - **No-replace / fresh target** (no `--replace`, or the target did not exist at start): a single atomic exclusive `os.Link(staged, target)`. Hard-link creation fails atomically if the destination already exists, which maps to `backup.ErrTargetExists`; concurrent no-replace restores therefore allow exactly one winner. The previous `os.Stat` + `os.Rename` fallback was removed because it allowed a TOCTOU overwrite when another process created the target between stat and rename. Any other link failure (for example a filesystem without hard links) returns `backup.ErrExclusiveInstallUnsupported` explicitly and installs nothing; there is never a rename fallback for no-replace restores. A failed no-replace install leaves any concurrently created target file and its sidecars untouched.
  - Stale target `-wal`/`-shm`/`-journal` sidecars are never removed before a successful installation; they are removed only after installation succeeds (the replace branch after `os.Rename`, the exclusive branch after `os.Link`), so failures before installation—including failed no-replace installs—leave the existing database and its sidecars untouched. Restoring next to orphaned sidecars without a target database is refused before anything is touched. The restored target is verified again before success is reported; staged temp files are cleaned up on every path.
  - **Open-target behavior and maintenance requirement:** restore does not lock out or coordinate with other processes; every ALAYA process (and any other process) holding the target database open must be stopped first (maintenance operation). On Windows a rename onto a database held open by another connection/SQLite handle — the same kind of OS-level file handle another ALAYA process would hold — fails with access denied and leaves the old database byte-for-byte intact and usable (`TestRestoreReplaceWhileTargetOpen`). On Unix-like systems `rename` can succeed while another process still holds the old inode and may write stale WAL/SHM sidecars next to the restored file, so stopping all processes is mandatory.
- Verified behaviors (Windows, real SQLite): `VACUUM INTO ?` works; backup header reports rollback-journal mode (bytes 18/19 = 1/1) and has no sidecars; read-only verification works on the snapshot; restore over a live modified database rolls data back; old-schema (0001) backup upgrades to 0002 during restore preserving `alaya_meta`; garbage, non-ALAYA SQLite, newer-schema and missing sources are rejected without modifying the target. Acceptance/reliability-fix tests cover no-replace restore over an existing target (`TestRestoreNoReplaceExistingTarget`), concurrent no-replace restores with exactly one winner (`TestRestoreConcurrentNoReplace`), staged-migration failure preserving existing bytes and sidecars (`TestRestoreFailurePreservesExistingDatabase`), explicit unsupported hard-link errors (`TestRestoreFileUnsupportedExclusiveInstall`, `TestInstallExclusiveWithLinkErrors`), orphan sidecar refusal (`TestRestoreFileRejectsOrphanSidecar`), replace-with-open-target behavior (`TestRestoreReplaceWhileTargetOpen`), failed no-replace restores preserving target files and sidecars including a simulated concurrent target creation (`TestRestoreFileNoReplacePreservesTargetAndSidecars`), replace-mode stale sidecar cleanup (`TestRestoreFileReplaceInstallsAndRemovesStaleSidecars`) and replace mode with an initially absent target using exclusive installation (`TestRestoreFileReplaceAbsentTargetUsesExclusiveInstall`).
- Limitations: restore is a maintenance operation and requires all ALAYA processes to be stopped (not coordinated with running processes); no-replace restore requires hard-link support and fails explicitly on filesystems without it; no point-in-time/WAL archiving or automatic backup retention yet; runtime verification is Windows-only.

### D21 — CLI inspection and backup commands

- `agent list`, `session list`, `task list`, `event list`: thin Cobra handlers resolve config, open the existing database (never create), verify schema has no pending migrations, call `lifecycle.QueryService` through `app.Runtime.LifecycleQueries()`, and render either an aligned table or `--json`. Common flags/filters: `--agent`, `--session`, `--task`, `--type`, `--correlation`, `--status`, `--limit`. Empty results print `No <items> found.` (JSON prints `[]`).
- `backup create` / `backup restore`: handlers call `app.Runtime.Backups(fsys)`; restore does not open the target database and prints verification results. Uninitialized databases or pending migrations fail with a hint to run `alaya init` instead of silently operating on a stale schema. Restore errors add hints for `backup.ErrTargetExists` (pass `--replace`, consider `alaya backup create` first) and `backup.ErrExclusiveInstallUnsupported` (stop other ALAYA processes and pass `--replace`, or restore to a different path); restore help documents the maintenance requirement.

### D22 — Phase 2 acceptance and reliability fixes: verification summary

- **P1 session out-of-order handling:** root cause was `trackSession` calling `Session.Start()`, which cleared `EndedAt` and set `active` when a late `session.started` arrived after `session.ended`. Fixed with deterministic history-based projection in `session.Session.ApplyProjection` and transactional recomputation from `Tx.SessionProjectionInputs` (D18): the earliest accepted occurrence wins `StartedAt`, the earliest `session.ended` wins `EndedAt`, status is ended once any end is accepted, repeated/equal-timestamp events are preserved and defined, and the final projection is order-independent for any consistent event set. Truly contradictory occurrence orders return `lifecycle.ErrSessionLifecycleConflict` wrapping `session.ErrLifecycleConflict` and roll back; immutable event history is never discarded; task terminal semantics remain consistent (first recorded terminal wins).
- **P1 restore exclusive installation:** root cause was the `os.Link` failure path checking `os.Stat` and falling back to `os.Rename`, a TOCTOU window that could overwrite a concurrently created target. Fixed by removing the fallback: no-replace installs (including replace mode when the target did not exist at start) use only atomic `os.Link`, map existing targets to `backup.ErrTargetExists`, and fail explicitly with `backup.ErrExclusiveInstallUnsupported` when hard links are unavailable (D20). Replace mode is a separate branch (`os.Rename` only for `--replace` on an existing target). Sidecars are never removed before a successful installation and are removed only after installation succeeds; failed no-replace restores leave target files and sidecars untouched; staged temp files are cleaned up on all failures.
- **P2 canonical JSON idempotency:** root cause was hashing the raw payload byte string, so whitespace/key-order/number-form variants produced distinct keys. Fixed by `event.CanonicalJSON` plus hashing the canonical form while preserving the stored payload and raw-event privacy policy (D17).
- **Tests added:** `internal/domain/event`: `TestCanonicalJSONEquivalentRepresentations`, `TestCanonicalJSONRejectsInvalidJSON`, `TestComputeIdempotencyKeyCanonicalizesJSON`; `internal/domain/session`: `TestSessionObserveLifecycleMonotonic`, `TestSessionObserveEndedValidation`, `TestSessionObserveEndedEarliestWins`, `TestSessionApplyProjectionOrderIndependent`, `TestSessionApplyProjectionEdgeCases`, `TestSessionApplyProjectionConflictLeavesSessionUnchanged`; `internal/application/lifecycle`: `TestSessionOutOfOrderEvents`, `TestSessionStartedAfterEnded`, `TestSessionEndedBeforeStarted`, `TestSessionDuplicateLifecycleEvents`, `TestSessionDeterministicProjectionRepeatedEvents`, `TestSessionDeterministicProjectionAcrossIngestionOrders`, `TestSessionLateStartBeforeEndDoesNotReopen`, `TestTaskEventResolvedSessionUpdatesProjection`, `TestTaskTerminalStateMatchesSessionSemantics`, `TestCanonicalJSONIdempotencyAcrossRepresentations`; `internal/application/backup`: `TestRestoreNoReplaceExistingTarget`, `TestRestoreConcurrentNoReplace`, `TestRestoreFailurePreservesExistingDatabase`; `internal/storage/sqlite`: `TestInstallExclusiveWithLinkErrors`, `TestRestoreFileUnsupportedExclusiveInstall`, `TestRestoreFileRejectsOrphanSidecar`, `TestRestoreReplaceWhileTargetOpen`, `TestRestoreFileNoReplacePreservesTargetAndSidecars`, `TestRestoreFileReplaceInstallsAndRemovesStaleSidecars`, `TestRestoreFileReplaceAbsentTargetUsesExclusiveInstall`.
- **Verification (2026-12-18, Windows/amd64 host):** `gofmt -l .` clean (no output); `go vet ./...`, `go build ./...` pass; `go test ./... -count=1` = 116 top-level tests passing, 0 failed, 0 skipped across 11 packages with tests; `go test -race ./... -count=1` passes for every package (same 11 test packages; 3 packages without test files); CGO-free cross-compilation succeeds for windows/amd64 (host), darwin/arm64, linux/amd64 and linux/arm64. Only cross-compilation was performed for darwin/linux; no macOS/Linux runtime tests were executed.
- **Known platform limitations:** runtime verification is Windows-only (the open-target restore behavior was verified with a second in-process SQLite connection, which holds the same kind of OS file handle as another ALAYA process); darwin/linux are cross-compiled only; no-replace restore requires hard-link support (filesystems without hard links return `ErrExclusiveInstallUnsupported`); restore is a maintenance operation requiring all ALAYA processes to be stopped first; backup retention/rotation and point-in-time recovery are not implemented; derived idempotency keys of rows written before canonicalization are not rekeyed; contradictory session lifecycle occurrence orders are rejected and rolled back rather than persisted (callers must resolve occurrence-time contradictions upstream), while consistent event sets project order-independently.
- **Phase status:** Phase 1 — Done; Phase 2 — Done; Phase 3 — Cognitive State is the next milestone (not started).

## Open items to re-verify when their phase starts

- **Phase 4:** FTS5 availability and query behavior in the bundled modernc SQLite build (SQLite 3.54.1 reported at runtime; FTS5 not exercised yet).
- **Phase 5:** go-sdk v1.x API for tool registration/structured output/stdio transport; decide whether to pin exactly.
- **Phase 6:** actual Claude Code and Codex hook/event capabilities and their schemas at that time; adapter redaction rules for payload capture (including honoring `capture.raw_payloads`).
- **Resolved in Phase 2:** SQLite backup approach (`VACUUM INTO`, D20) and restore verification.
- **Outstanding Phase 2 limitations:** macOS/Linux runtime not exercised (builds cross-compile only); restore is a maintenance operation requiring other ALAYA processes to be stopped (open-target replace fails on Windows and may replace under an old handle on Unix); no-replace restore requires hard-link support and fails explicitly otherwise; no backup rotation/retention or point-in-time recovery; event ingestion is available through `internal/application/lifecycle` / `app.Runtime.EventIngestion` but has no CLI or MCP entry point yet (later phases).
- **Phase status:** Phase 1 and Phase 2 are Done; Phase 3 (Cognitive State) is the next milestone and has not started.
