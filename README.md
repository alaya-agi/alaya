# ALAYA

**The cognitive layer for AI agents.**

[![CI](https://github.com/alaya-agi/alaya/actions/workflows/ci.yml/badge.svg)](https://github.com/alaya-agi/alaya/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![SQLite](https://img.shields.io/badge/SQLite-embedded-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org)

English | [简体中文](README_ZH.md)

---

ALAYA is a local-first cognitive architecture that helps AI agents accumulate
experiences, organize knowledge, form governed cognitive dispositions
(**Seeds**), and carry useful context across sessions and tasks.

ALAYA does not replace your agent. It observes lifecycle events, distills them
into a governed cognitive state, and projects task-relevant context back to
the agent when a new task starts — so lessons learned in one session can
surface in the next.

## How It Works

```mermaid
flowchart LR
    A["AI agents<br/>Claude Code · Codex · MCP clients"] -->|lifecycle events| B["Event ingestion<br/>idempotent · correlated"]
    B --> C["Experiences"]
    C --> D["Memories · Knowledge · Seeds · Evaluations"]
    D --> E["Task context projection"]
    E -->|reusable context| A
    D -.->|"Runtime governance (L0–L3) + audit"| D
```

| Concept | Role |
|---|---|
| **Lifecycle event** | An immutable, idempotently stored observation of what an agent did (prompt, tool call, session start, task end, …) |
| **Experience** | An evidence-backed summary of a completed task, always citing the events it came from |
| **Memory / Knowledge** | Reusable, searchable cognitive state distilled from experiences; Knowledge goes through Runtime validation |
| **Seed** | A governed disposition (preference, strategy, caution) that is projected into context only when active and applicable |
| **Evaluation** | An immutable, evidence-backed record of how an experience or a Seed activation behaved; conclusions never claim causality |

Every cognitive change is classified by Runtime governance (L0–L3), applied or
deferred accordingly, and recorded in transitions and audit logs.

## Features

- **Local-first** — a single Go binary with an embedded SQLite database; no
  CGO, no server to run, all data stays on your machine.
- **Agent capture** — lifecycle hooks for Claude Code and Codex with
  fail-open behavior, capture-policy switches and credential redaction before
  persistence.
- **MCP server** — `alaya serve` exposes seven tools over stdio, wired to the
  same application services the CLI uses.
- **Governed cognition** — L0–L3 policy levels, proposal review, Seed
  adoption/rejection/retirement, and a full transition + audit history.
- **Retrieval & projection** — ranked Memory/Knowledge search (including
  Chinese bigram matching via FTS5), context budgets, and recorded Seed
  activations.
- **Learning loop** — evaluation records and Seed governance close the loop
  from Task A to Task B without ever claiming causal contribution.
- **Safety net** — verified SQLite snapshots (`VACUUM INTO`) and atomic,
  exclusively-installed restores.
- **Scriptable** — results on stdout, structured logs appended to
  `<data dir>/logs/alaya.log`, `--json` on every inspection command.

## Status

Phases 1–7 are complete — project foundation, lifecycle event protocol,
cognitive state, cognitive runtime, MCP server, agent integrations and the
cognitive learning loop — together with the L0–L3 governance model revision.
Phase 8 real-world validation finished its recovery cycle (P8-R) and Phase 9
longitudinal observation is underway.

| Area | Verification status |
|---|---|
| Claude Code | Verified end to end with Claude Code 2.1.346 on Windows (MCP tools, hooks, Skill, Seed adoption, Task B context activation, fail-open behavior) |
| Codex | Codex 0.179.0-alpha.5.1: MCP registration/discovery verified; real task execution and hook capture still pending trust review |
| Platforms | Runtime tests run on Windows; CI cross-compiles windows/amd64, darwin/arm64, linux/amd64 and linux/arm64 |

See [Documentation](#documentation) for phase designs, governance reports and
validation evidence.

## Requirements

- **Go 1.26 or newer** (with the default `GOTOOLCHAIN=auto`, the Go command
  downloads the right toolchain automatically).
- No C compiler and no CGO — ALAYA builds as a single executable on Windows,
  macOS and Linux.

## Installation

From source:

```bash
git clone https://github.com/alaya-agi/alaya.git
cd alaya
go install ./cmd/alaya
```

Or build locally with release metadata:

```bash
go build -trimpath \
  -ldflags "-X github.com/alaya-agi/alaya/internal/buildinfo.Version=0.1.0" \
  -o bin/alaya ./cmd/alaya
```

Make sure `$(go env GOPATH)/bin` is on your `PATH` (on Windows:
`%USERPROFILE%\go\bin`).

## Quick Start

```bash
alaya init        # data directory, config.yaml, SQLite DB, migrations
alaya status      # runtime, config and database status
alaya doctor      # environment, file, SQLite and migration health checks

# inspect the observed world
alaya agent list
alaya session list
alaya task list
alaya event list

# review governed cognition
alaya proposal list
alaya seed list
alaya evaluation list

# search and project context
alaya memory search --query "parser"
alaya knowledge search --query "parser"
alaya context build --description "Fix parser bug"

# stay safe
alaya backup create
```

Command results are written to **stdout** (pipe-friendly) and structured logs
are appended to `<data dir>/logs/alaya.log`. Stderr stays quiet except for
command errors and hook fail-open diagnostics.

## Commands

### Lifecycle

| Command | Purpose |
|---|---|
| `alaya init` | Create data layout, `config.yaml`, the SQLite database and apply migrations; safe to repeat and concurrent-safe |
| `alaya status` | Show config source, database state, SQLite settings and schema version |
| `alaya doctor` | Run config, runtime, data directory, database, integrity and migration checks |
| `alaya config show` | Print the effective configuration with source comments |
| `alaya agent list` / `session list` / `task list` / `event list` | Inspect agents, sessions, correlated tasks and lifecycle events (`--json` supported) |

### Cognition

| Command | Purpose |
|---|---|
| `alaya proposal list` | List cognitive state proposals (newest first) |
| `alaya proposal approve <id>` | Human review: apply a pending L3/deferred proposal in one transaction |
| `alaya proposal reject <id>` | Human review: reject a pending proposal without creating anything |
| `alaya seed list` / `seed inspect <id>` | List Seeds and inspect provenance, transitions and audit history |
| `alaya seed adopt <id>` | Explicit human adoption: `candidate -> validated -> active` |
| `alaya seed reject <id>` | Reject a candidate Seed (`candidate -> deprecated`) |
| `alaya seed retire <id>` | Withdraw a Seed to the terminal `retired` state |
| `alaya evaluation list` / `evaluation inspect <id>` | Inspect immutable, evidence-backed evaluation records |

### Retrieval and Context

| Command | Purpose |
|---|---|
| `alaya memory search` | Ranked Memory search with provenance (default status `active`) |
| `alaya knowledge search` | Ranked Knowledge search (default statuses `supported`/`validated`) |
| `alaya context build` | Build a context projection and record applicable active Seed activations |
| `alaya activation list` | List recorded Seed activations (independent from Seed state) |

### Integration and Operations

| Command | Purpose |
|---|---|
| `alaya serve [--provider PROVIDER]` | Run the MCP server over stdio (default provider `mcp`) |
| `alaya hook claude` / `hook codex` | Ingest a Claude Code / Codex hook payload from stdin (fail-open) |
| `alaya install <codex\|claude>` | Globally install MCP registration, hooks and the Agent Skill for one agent |
| `alaya backup create` | Write a verified snapshot to `<data directory>/backups/` |
| `alaya backup restore <file>` | Verify, stage and atomically install a backup (see [Backup and Restore](#backup-and-restore)) |

Global flags (before the subcommand): `alaya --home <dir>` overrides the data
directory and `alaya --config <file>` overrides the config file. `ALAYA_HOME`
and `ALAYA_CONFIG` are also honored.

## MCP Server

`alaya serve` runs the ALAYA MCP server over stdin/stdout using the official
Go SDK. Register it in any MCP client:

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

Use `--provider claude-code` or `--provider codex` when pairing MCP with that
provider's hooks so both paths share the same agent identity. The default is
`mcp`.

| Tool | Purpose |
|---|---|
| `alaya_get_context` | Build the task context projection (Memories, Knowledge, applicable active Seeds, uncertainties) and record Seed activations |
| `alaya_submit_event` | Submit a lifecycle event through idempotent ingestion |
| `alaya_submit_experience` | Submit an Experience proposal citing real Event IDs |
| `alaya_search_memory` | Ranked Memory search with provenance |
| `alaya_search_knowledge` | Ranked Knowledge search with provenance |
| `alaya_list_seeds` | List Seeds with query/status/limit filters |
| `alaya_propose_learning` | Submit Memory/Knowledge/Seed/Evaluation proposals in one transaction under Runtime policy |

Notes:

- Protocol messages use stdout only; structured logs go to `<data dir>/logs/alaya.log`.
- No MCP tool approves, rejects, adopts or retires proposals or Seeds, and
  there is no raw database access tool. Explicit human review stays in the
  CLI (`alaya proposal approve/reject`, `alaya seed adopt/reject/retire`).
- L0–L2 proposals may be auto-applied by Runtime policy; L3 or deferred
  proposals remain `pending` for human review, and the response reports
  `accepted`, `pending` or `mixed`.
- Task IDs are correlation identifiers: call `alaya_get_context` without
  `task_id` for a new task, save the returned UUID, and reuse it for the whole
  task. Events, Experiences, Memories, Knowledge and Proposals have distinct
  IDs — never substitute one for another.

## Agent Integration

ALAYA integrates with Claude Code and Codex through three complementary
mechanisms: **MCP** (`alaya serve`), **lifecycle hooks** (automatic event
capture) and the portable **Agent Skill** (`skills/alaya/SKILL.md`).

### One-Command Installation

After `alaya init`:

```bash
alaya install codex
alaya install claude
```

The installer uses the current ALAYA executable's absolute path and merges —
never replaces — your existing agent configuration. For Codex it merges
`~/.codex/config.toml` and `~/.codex/hooks.json`, copies the embedded Skill to
`~/.codex/skills/alaya`, and adds a managed cognitive-loop block to
`~/.codex/AGENTS.md`. For Claude it merges `~/.claude.json` and
`~/.claude/settings.json`, copies the Skill to `~/.claude/skills/alaya`, and
adds the managed block to `~/.claude/CLAUDE.md`.

Options: `--agent-home <parent-home>`, `--command <alaya-path>`,
`--dry-run` and `--force`. Codex still requires reviewing and trusting
non-managed hooks in `/hooks`.

### Manual Registration

Claude Code:

```bash
claude mcp add --transport stdio alaya -- alaya serve --provider claude-code
mkdir -p ~/.claude/skills && cp -r skills/alaya ~/.claude/skills/
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.alaya]
command = "alaya"
args = ["serve", "--provider", "codex"]
```

The full hook JSON for both agents is written by `alaya install`; the manual
equivalents and event mapping tables are in
[`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md).

### Hooks and Privacy

- `alaya hook claude` / `alaya hook codex` read one JSON payload from stdin
  and ingest it as an observed lifecycle event through the same idempotent
  ingestion service used by MCP and the CLI.
- Pass `--task-id <id>` (or set `ALAYA_TASK_ID`, or include the reserved
  `alaya_task_id` input field) to join hook events with the same task ID used
  by the MCP tools.
- Hooks are **fail-open** by default: errors go to stderr and the exit code is
  0, so a hook never disrupts the agent. Use `--strict` for testing.
- `capture.events: false` disables hook ingestion; `capture.tool_details:
  false` (default) omits tool input/response/error details; `capture.
  raw_payloads: false` (default) discards the redacted raw event.
- Sensitive keys and common token formats are redacted **before persistence**;
  the gate is heuristic, not full PII detection — disable event capture or
  tool details for stricter privacy.

## Governance and the Learning Loop

Runtime policy (`governance-revision-v1`) classifies every cognitive change:

| Level | Meaning | Typical examples |
|---|---|---|
| **L0** | Automatic | Experiences, Evaluations, ordinary Memories |
| **L1** | Validated | Knowledge (capped at `supported` unless a human validates it) |
| **L2** | Supervised automatic evolution | Local low-risk Seeds with database-verified provenance |
| **L3** | Explicit human authorization | High-impact Seeds, protected-policy payloads, unknown types |

Every decision — including deferral, rejection and retirement — is recorded in
cognitive transitions and audit logs. Reserved governance metadata is stamped
only by Runtime; callers cannot forge it.

### Seed Lifecycle

```text
proposal ──▶ candidate ──▶ validated ──▶ active     (adopt)
                │
                └────────▶ deprecated                (reject)
any non-retired ─────────▶ retired                   (terminal)
```

Only `active` Seeds are projected and activated. Adoption never changes
strength, confidence or maturity; activation is contextual evidence, never
proof of causal contribution.

### Learning Loop

Task A events → Experience proposal → evaluation record → Memory/Knowledge/Seed
proposals → candidate Seed (L2 auto-adopted or L3 human-adopted) → Task B
context projection and Seed activation → new Experience and
`seed_contribution` evaluation with comparison evidence.

Evaluation conclusions are deliberately conservative:
`causal_status: not_established` is always the case, and comparison-based
conclusions require a real comparison. Evaluations never modify Seed scores,
status or activation rows.

## Backup and Restore

- `alaya backup create` uses SQLite's `VACUUM INTO` to produce a consistent
  single-file snapshot even while the database is open, then verifies it
  read-only (integrity, foreign keys, migration state).
- `alaya backup restore <file>` verifies the backup read-only, applies pending
  migrations to a staged copy, verifies the staged copy, installs it
  atomically, and verifies the restored database again. Any failure before
  installation leaves the existing database untouched.
- Without `--replace`, the install is an exclusive atomic hard-link: exactly
  one concurrent restore can succeed, and filesystems without hard links fail
  explicitly instead of falling back to a racy rename. With `--replace`, the
  file is atomically renamed and stale WAL/SHM/journal sidecars are removed.
- **Restore is a maintenance operation:** stop every ALAYA process that has
  the target database open before running it.
- Backups are local files with no automatic retention, rotation or
  point-in-time WAL archiving.

## Configuration

Default `config.yaml` location:

- **Windows:** `%AppData%\alaya\config.yaml`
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
  max_context_items: 20        # total projected items; 0 = no extra total cap
  max_context_tokens: 8000     # projected text budget; 0 = 4000 fallback
capture:
  events: true
  tool_details: false
  raw_payloads: false
  retention_days: 0            # clear raw_event older than N days; 0 = off
governance:
  require_seed_approval: false       # true = force every Seed to L3 review
  require_knowledge_review: false    # true = default Knowledge search uses validated only
logging:
  level: info                  # debug | info | warn | error
  format: text                 # text | json
```

Resolution rules:

- **Data directory:** `--home` > `ALAYA_HOME` > `data.directory` > OS default.
- **Config file:** `--config` > `ALAYA_CONFIG` > `<data directory>/config.yaml`.
- **Everything else:** config file > built-in defaults.
- Unknown keys, unsupported versions, invalid values and multiple YAML
  documents are rejected with an explicit error. `alaya init` never overwrites
  an existing config file, even under concurrent `init` runs.

Data directory layout:

```text
<data directory>/
├── config.yaml
├── alaya.db          (+ SQLite -wal / -shm files while open)
├── backups/          alaya-<timestamp>-<id>.db snapshots
├── logs/             alaya.log (structured logs, append-only)
└── skills/
```

## Development

```bash
go fmt ./...
go vet ./...
go test ./...
go build ./...
```

CI runs on pushes and pull requests: `gofmt -l .` gate, `go vet ./...`,
`go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`,
and CGO-free cross-compilation for windows/amd64, darwin/arm64, linux/amd64
and linux/arm64.

Tests never touch your real profile: CLI tests inject temp home/config
directories, and SQLite tests run against real database files in temp
directories (no mocks), including migration upgrades, concurrent ingestion,
governance classification, MCP behavior, hook normalization and
backup/restore races. Final delivery evidence and the acceptance matrix are in
[`docs/FINAL_ACCEPTANCE_REPORT.md`](docs/FINAL_ACCEPTANCE_REPORT.md).

## Project Layout

```text
cmd/alaya/                  CLI entry point
internal/app/               composition root and runtime lifecycle
internal/cli/               Cobra commands
internal/config/            configuration schema, precedence, validation
internal/domain/            pure domain models (lifecycle, cognition, evaluation, governance)
internal/application/       lifecycle, cognitive and backup services + ports
internal/integration/       MCP server, Claude/Codex hook adapters, shared hook helpers
internal/storage/sqlite/    SQLite stores, migrations, health, backup engine
internal/privacy/           credential detection and redaction
migrations/                 embedded versioned SQL migrations (0001–0005)
skills/alaya/               portable Agent Skill and persona
docs/                       specification, phase designs, reports
```

## Documentation

**Specification and decisions**

- [`docs/mvp-design.md`](docs/mvp-design.md) — full product and technical specification
- [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md) — package boundaries, storage and MCP strategy, milestones, testing
- [`docs/TECHNICAL_DECISIONS.md`](docs/TECHNICAL_DECISIONS.md) — verified dependency, configuration, storage and backup decisions
- [`docs/design/seed_dynamics.md`](docs/design/seed_dynamics.md) — Seed Dynamics theory and validation interface

**Phase designs**

- [`docs/PHASE3_DESIGN.md`](docs/PHASE3_DESIGN.md) — cognitive state, provenance, proposals, governance
- [`docs/PHASE4_DESIGN.md`](docs/PHASE4_DESIGN.md) — retrieval, context projection, Seed activations
- [`docs/PHASE5_DESIGN.md`](docs/PHASE5_DESIGN.md) — MCP server tool contracts and test matrix
- [`docs/PHASE6_DESIGN.md`](docs/PHASE6_DESIGN.md) — Claude Code / Codex adapters, redaction, Skill, installation
- [`docs/PHASE7_DESIGN.md`](docs/PHASE7_DESIGN.md) — evaluation records, Seed adoption, learning-loop acceptance

**Governance and delivery evidence**

- [`docs/GOVERNANCE_REVISION_REPORT.md`](docs/GOVERNANCE_REVISION_REPORT.md) — L0–L3 governance model revision
- [`docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md`](docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md) — governance implementation audit
- [`docs/FINAL_ACCEPTANCE_REPORT.md`](docs/FINAL_ACCEPTANCE_REPORT.md) — final delivery evidence and acceptance matrix

**Phase 8 / Phase 9 validation**

- [`docs/PHASE8_VALIDATION_PLAN.md`](docs/PHASE8_VALIDATION_PLAN.md) — real-world cognitive validation protocol
- [`docs/PHASE8_EVALUATION_PROTOCOL.md`](docs/PHASE8_EVALUATION_PROTOCOL.md) — frozen run matrix, rubric and error taxonomy
- [`docs/PHASE8_TASK_CATALOG.md`](docs/PHASE8_TASK_CATALOG.md) — frozen task catalog
- [`docs/PHASE8_USAGE_GUIDE.md`](docs/PHASE8_USAGE_GUIDE.md) — minimal Phase 8 usage guide
- [`docs/PHASE8_OPERATIONAL_READINESS.md`](docs/PHASE8_OPERATIONAL_READINESS.md) — P8.1 readiness probe results
- [`docs/PHASE8_PILOT_SETUP_VALIDATION.md`](docs/PHASE8_PILOT_SETUP_VALIDATION.md) — six-arm environment validation
- [`docs/P8_RECOVERY_REPORT.md`](docs/P8_RECOVERY_REPORT.md) — Phase 8 recovery report
- [`docs/PHASE9_PLAN.md`](docs/PHASE9_PLAN.md) — Phase 9 longitudinal validation plan
- [`docs/PHASE9_OBSERVATIONS.md`](docs/PHASE9_OBSERVATIONS.md) — Phase 9 observations
