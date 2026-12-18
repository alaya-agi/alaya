# ALAYA

**The cognitive layer for AI Agents.** ALAYA is a local-first cognitive architecture that helps existing AI Agents accumulate experiences, organize knowledge, form governed cognitive dispositions (Seeds), and carry useful context across sessions and tasks.

> Status: **Phase 1 — Project Foundation** is implemented (local initialization, configuration, structured logging, SQLite persistence, versioned migrations, CLI health/diagnostics). Domain model, lifecycle event protocol, cognitive runtime, MCP server and agent adapters follow the phased roadmap in [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md).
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
alaya version      # build information
alaya init         # create data directory, config.yaml, SQLite DB and apply migrations
alaya status       # runtime, config and database status
alaya doctor       # environment, file, SQLite and migration health checks
alaya config show  # effective configuration after defaults and overrides
```

Example (Windows, abbreviated):

```text
> alaya init
ALAYA initialized
  data directory: C:\Users\me\AppData\Roaming\alaya
  config file:    C:\Users\me\AppData\Roaming\alaya\config.yaml (created)
  database:       C:\Users\me\AppData\Roaming\alaya\alaya.db
  schema:         version 1 (applied 1)
  instance id:    5c2c2a7e-...
  initialized at: 2026-12-18T08:30:37Z

> alaya status
ALAYA status
  version:        0.1.0
  data directory: C:\Users\me\AppData\Roaming\alaya (default)
  config file:    C:\Users\me\AppData\Roaming\alaya\config.yaml (default, loaded)
  database:       C:\Users\me\AppData\Roaming\alaya\alaya.db (ok, 16.0 KiB)
  sqlite:         3.54.1 (journal: wal, foreign keys: on)
  schema:         version 1 (up to date)
  instance:       5c2c2a7e-... (initialized 2026-12-18T08:30:37Z)

> alaya doctor
[ OK ] config: loaded C:\Users\me\AppData\Roaming\alaya\config.yaml
[ OK ] runtime: windows/amd64, go1.26.0
[ OK ] data directory: C:\Users\me\AppData\Roaming\alaya is writable
[ OK ] database: connected to C:\Users\me\AppData\Roaming\alaya\alaya.db (SQLite 3.54.1, 16.0 KiB)
[ OK ] foreign keys: enforced on this connection
[ OK ] journal mode: wal
[ OK ] referential integrity: no foreign key violations
[ OK ] integrity: ok
[ OK ] migrations: schema version 1, up to date

doctor: 9 ok, 0 warning(s), 0 failed
```

Structured logs (slog, `level=INFO ...`) are written to **stderr**; command results go to **stdout**, so output can be piped safely.

## Commands (Phase 1)

| Command | Purpose |
|---|---|
| `alaya version` | Print version, commit, build date and Go version |
| `alaya init` | Create data layout (`logs/`, `backups/`, `skills/`), write `config.yaml` if absent, create the SQLite database and apply pending migrations. Safe to repeat: existing config and data are kept |
| `alaya status` | Show config source, database state, SQLite settings and schema version. On an uninitialized data directory prints a hint and exits 0 |
| `alaya doctor` | Run checks: config, runtime, data directory writability, DB connection, foreign keys, journal mode, FK violations, `PRAGMA integrity_check`, migration state. Exits non-zero if any check fails |
| `alaya config show` | Print the effective configuration (defaults + file + overrides resolved to absolute paths) as YAML with source comments |

Global flags (before the subcommand):

```bash
alaya --home /path/to/data init     # override the data directory
alaya --config /path/to/config.yaml status
```

`alaya serve` (MCP server) and domain commands (`event list`, `memory search`, `seed list`, `proposal ...`, `backup ...`) arrive with later phases.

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
  max_context_items: 20
  max_context_tokens: 8000
capture:
  events: true
  tool_details: false
  raw_payloads: true
  retention_days: 0            # 0 = no automatic deletion
governance:
  require_seed_approval: true
  require_knowledge_review: false
logging:
  level: info                  # debug | info | warn | error
  format: text                 # text | json
```

Resolution rules:

- **Data directory:** `--home` > `ALAYA_HOME` > `data.directory` > OS default.
- **Config file:** `--config` > `ALAYA_CONFIG` > `<data directory>/config.yaml`.
- **Everything else:** config file > built-in defaults.
- `~` expands to your home directory. Relative `data.directory` resolves against the config file's directory; relative `storage.path` resolves against the data directory.
- Unknown keys, unsupported versions or invalid values are rejected with an explicit error naming the config file and every problem found.
- `alaya init` never overwrites an existing config file.

Data directory layout:

```text
<data directory>/
├── config.yaml
├── alaya.db          (+ SQLite -wal / -shm files while open)
├── logs/
├── backups/
└── skills/
```

## Development

```bash
go fmt ./...
go vet ./...
go test ./...
go build ./...
```

Tests never touch your real profile: config/CLI tests inject temp home/config directories and every CLI test passes `--home` (or `ALAYA_HOME`) pointing into `t.TempDir()`. SQLite tests run against real database files in temp directories (no mocks).

Repository layout:

```text
cmd/alaya/                 CLI entry point (signal context, exit handling)
internal/app/              composition root and runtime lifecycle
internal/buildinfo/        version metadata
internal/cli/              Cobra commands
internal/config/           configuration schema, precedence, validation, template
internal/logging/          slog setup
internal/storage/sqlite/   SQLite connection, migrations, metadata, health
migrations/                embedded versioned SQL migrations
docs/                      specification, implementation plan, technical decisions
```

Design documents:

- [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) — specification analysis, package boundaries, SQLite and MCP strategy, milestones, testing, risks.
- [`docs/TECHNICAL_DECISIONS.md`](docs/TECHNICAL_DECISIONS.md) — verified dependency choices, licenses, configuration and storage decisions.
