# ALAYA — Technical Decisions

**Verification date:** 2026-12-18
**How verified:** module versions listed with `go list -m -versions <module>`; licenses and `go` directives read from the downloaded module cache (`go mod download -json` → `LICENSE`, `go.mod`); driver behavior read from the installed `modernc.org/sqlite` source and proven by integration tests. "Latest" means latest version available from the configured module proxy at verification time.

**Maintenance indicators:** latest publish times observed via `go list -m -json <module>@<version>` on 2026-12-18: modernc.org/sqlite v1.64.0 → 2026-12-01; modelcontextprotocol/go-sdk v1.9.1 → 2026-12-07; goose v3.30.2 → 2026-11-25; golang-migrate v4.20.1 → 2026-09-09; cobra v1.10.2 → 2025-12-03; google/uuid v1.6.0 → 2024-01-23; gopkg.in/yaml.v3 v3.0.1 → 2022-05-27 (no newer v3 release; stable, still the canonical v3 YAML module).

**Platform verification:** `go build ./...` succeeds with `CGO_ENABLED=0` for windows/amd64 (host), linux/amd64 and darwin/arm64; CLI runtime behavior was verified on Windows only (macOS/Linux runtime not exercised).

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
- Unknown YAML keys are rejected (strict decode). Empty config file = defaults.
- `alaya init` writes a config only when none exists (atomic temp+rename, mode 0600); existing config is never overwritten. On Windows the data directory is written as an absolute path; on Unix-like systems a path under the home directory is abbreviated with `~`.

### D11 — Local data layout

- OS default: Windows `%AppData%\alaya` via `os.UserConfigDir()`; macOS/Linux `~/.alaya` (spec §10.5). `--home`/`ALAYA_HOME` relocate everything, including where the default config file is looked up.
- `init` creates `<data dir>/`, `logs/`, `backups/`, `skills/` with mode 0700 and `alaya.db` inside it.
- No sensitive conversation payloads are captured in Phase 1.

### D12 — SQLite connection and transaction policy

- DSN built via `net/url` as `file:///...` with query parameters: repeated `_pragma=busy_timeout(<ms>)`, `foreign_keys(1)`, `journal_mode(WAL)`, `synchronous(NORMAL)`, `_txlock=immediate`, `mode=rwc` (init only) or `mode=rw`.
- `BusyTimeout` comes from `storage.busy_timeout` (milliseconds, default 5000, 0 disables waiting).
- `SetMaxOpenConns(1)`, `SetMaxIdleConns(1)`, `SetConnMaxLifetime(0)`: one connection per process removes intra-process lock contention; inter-process contention is handled by WAL + busy timeout + immediate transactions (spec §3.3: multiple agent processes may open the same local DB).
- Existing-database opens refuse to create a missing file (`ErrNotExist`); only `init` creates.

### D13 — IDs and timestamps

- IDs: UUIDv4 strings (`google/uuid`), stored as `TEXT`.
- Timestamps: UTC, formatted `time.RFC3339Nano` (`TEXT`); status displays UTC seconds.

### D14 — Errors and exit behavior

- Explicit, wrapped errors with path/context; `doctor` prints `[ OK ]` / `[WARN]` / `[FAIL]` with actionable hints and exits non-zero on any failure.
- `status` on an uninitialized directory reports "not initialized" with the next command to run and exits 0 (it is a report, not a failure).
- Ctrl+C / SIGTERM cancels the command context (signal-aware `main`); in-flight SQL operations receive the cancelled context; tests cover cancelled-context abort of `init`.

### D15 — Build version metadata

- `internal/buildinfo` values overridable with `-ldflags "-X github.com/alaya-agi/alaya/internal/buildinfo.Version=..."`; defaults `dev`/`none`/`unknown`, filled from Go's embedded VCS build info (commit, time, dirty suffix) when available.

## Open items to re-verify when their phase starts

- **Phase 4:** FTS5 availability and query behavior in the bundled modernc SQLite build (SQLite 3.54.1 reported at runtime; FTS5 not exercised yet).
- **Phase 5:** go-sdk v1.x API for tool registration/structured output/stdio transport; decide whether to pin exactly.
- **Phase 6:** actual Claude Code and Codex hook/event capabilities and their schemas at that time; adapter redaction rules for payload capture.
- **Phase 2:** SQLite backup approach (`VACUUM INTO` or online backup API) and restore verification.
