# Phase 6 Design — Agent Integrations (Claude Code, Codex, Agent Skill)

**Status:** Implemented (2026-12-20); verified external facts recorded below.

**Governance revision note (D29, 2026-12-21):** `skills/alaya/SKILL.md` was
updated to match Runtime L0–L3 policy: ordinary L0–L2 proposals may be applied
automatically by the shared service, while L3 or deferred proposals stay
pending for human review and high-impact Seeds still require human adoption.
The hook/adapter interfaces, capture policy and redaction behavior are unchanged.

## 1. Scope

Phase 6 integrates ALAYA with the first two Agents through the three mechanisms of
spec §13.1:

- **MCP** (capability interface): already delivered in Phase 5 (`alaya serve`); Phase 6
  documents how to register it in Claude Code and Codex.
- **Hooks / lifecycle adapters** (automatic event capture): new adapters in
  `internal/integration/claude` and `internal/integration/codex` normalize each
  provider's hook JSON into the unified `LifecycleEvent` protocol, and a hook CLI entry
  (`alaya hook claude` / `alaya hook codex`) ingests them through the shared
  `EventIngestionService`.
- **Agent Skill** (workflow guidance): `skills/alaya/SKILL.md`.

Explicitly out of scope (Phase 7): experience evaluation, Seed adoption workflow,
contribution/evaluation records, beliefs, Task A → Task B learning loop.

## 2. Verified provider facts (2026-12-20)

Sources: `code.claude.com/docs/en/hooks`, `code.claude.com/docs/en/hooks-guide`,
`code.claude.com/docs/en/mcp`, `developers.openai.com/codex/hooks`,
`developers.openai.com/codex/mcp`.

### 2.1 Claude Code

- Hook config lives in JSON settings files (`~/.claude/settings.json` user scope,
  `.claude/settings.json` project scope, `.claude/settings.local.json` local scope),
  structured as `hooks → <EventName> → [ { matcher?, hooks: [ { type: "command",
  command: "..." } ] } ]`.
- Every hook command receives one JSON object on stdin with common fields
  `session_id`, `transcript_path`, `cwd`, `permission_mode`, `hook_event_name`,
  `prompt_id` (once user input exists), optional `agent_id`/`agent_type` (when fired
  inside a subagent); `SessionStart` may include `model`.
- Event-specific fields used here: `SessionStart.source` (`startup`/`resume`/`clear`/
  `compact`/`fork`); `SessionEnd.reason`; `UserPromptSubmit.prompt`;
  `PreToolUse.tool_name/tool_input/tool_use_id`; `PostToolUse.tool_name/tool_input/
  tool_response/tool_use_id`; `PostToolUseFailure.tool_name/tool_input/tool_use_id/
  error/is_interrupt`; `Stop.stop_hook_active/last_assistant_message`;
  `SubagentStart.agent_id/agent_type`; `SubagentStop.agent_id/agent_type/
  stop_hook_active/last_assistant_message`; `PreCompact`/`PostCompact.trigger`
  (`manual`/`auto`); `TaskCreated`/`TaskCompleted` task-list fields.
- Exit code 0 with an empty stdout is success and lets the operation continue; plain
  stdout on exit 0 is injected as context for some events (`SessionStart`,
  `UserPromptSubmit`, `PreCompact`, …), so a capture-only hook must print nothing to
  stdout. Non-blocking errors should exit 0 as well (non-zero exit codes other than 2
  are reported as hook errors; exit 2 blocks).
- `SessionEnd` hooks share a 1.5-second budget; other command hooks default to 600s.
- MCP registration: `claude mcp add --transport stdio alaya -- alaya serve --provider claude-code`
  (scopes: `local` default, `project` → `.mcp.json`, `user`), verified with
  `claude mcp list` or `/mcp`.

### 2.2 Codex

- Hook config lives in `~/.codex/hooks.json` (`$CODEX_HOME/hooks.json`) or a trusted
  project's `.codex/hooks.json`, or inline under `[hooks]` in `config.toml`; top-level
  `description` is optional metadata. Non-managed hooks must be reviewed and trusted
  via `/hooks` before they run.
- Every command hook receives one JSON object on stdin with common fields `session_id`,
  `transcript_path`, `cwd`, `hook_event_name`, `model`, and (on turn-scoped hooks)
  `turn_id`; several events include `permission_mode`. `SessionStart.source` uses the
  same `startup`/`resume`/`clear`/`compact`/`fork` vocabulary.
- Event-specific fields used here: `SessionStart.source`; `SessionEnd.reason`;
  `UserPromptSubmit.prompt`; `PreToolUse.tool_name/tool_input/tool_use_id/turn_id`;
  `PostToolUse.tool_name/tool_input/tool_response/tool_use_id/turn_id`;
  `Stop.stop_hook_active/last_assistant_message/turn_id`;
  `SubagentStart.agent_id/agent_type/turn_id`;
  `SubagentStop.agent_id/agent_type/stop_hook_active/last_assistant_message/turn_id`;
  `PreCompact`/`PostCompact.trigger`; `Interrupt.turn_id/permission_mode`.
- Exit 0 with no output is success. `SessionEnd` and `Interrupt` default to a 1-second
  timeout (maximum 3 seconds); other command hooks default to 600 seconds.
- MCP registration: `codex mcp add alaya -- alaya serve --provider codex` or in `~/.codex/config.toml`:

  ```toml
  [mcp_servers.alaya]
  command = "alaya"
args = ["serve", "--provider", "codex"]
  ```

### 2.3 Shared shape, differing coverage

Both providers send one JSON object on stdin with `session_id`, `cwd`,
`hook_event_name`, and `hook_event_name`-specific fields; both accept a three-level
`hooks → event → matcher group → command handler` configuration. Coverage differs:
Claude Code has `PostToolUseFailure`, `StopFailure`, `TaskCreated`/`TaskCompleted`,
`SubagentStart/Stop`, `PreCompact/PostCompact`; Codex has `Interrupt`,
`PermissionRequest`, `PreModelRequest`/`PostModelRequest`, `SubagentStart/Stop`,
`PreCompact/PostCompact`. Codex additionally requires hook trust review. Adapters are
therefore separate packages with provider-specific mappings rather than one shared
"agent hook" assumption.

## 3. Architecture

```text
alaya hook claude ─► claude.Normalize ─┐
                                       ├─► hooks helpers (parse / redact / payload / idempotency)
alaya hook codex  ─► codex.Normalize  ─┘
        │
        └─► app.Runtime.EventIngestion() ─► lifecycle.IngestionService.Ingest ─► SQLite
```

- `internal/integration/hooks`: provider-neutral helpers — strict JSON object parsing
  (`UseNumber`, trailing data rejected), field extraction, redaction, normalized
  payload encoding, idempotency-key construction, shared extension event-type
  constants. Standard library + `internal/domain/event` only.
- `internal/integration/claude` / `internal/integration/codex`: pure functions
  `Normalize(raw []byte, opts hooks.Options) (event.LifecycleEvent, error)`. They
  never touch SQLite, config, CLI or logging; they return a validated
  `LifecycleEvent` with source, adapter, agent, session, normalized payload, metadata
  and redacted raw event.
- `internal/cli` (`hook.go`): `alaya hook claude` / `alaya hook codex` read stdin,
  load config, honor capture flags, call the adapter and the shared ingestion service,
  and are fail-open by default.
- No migration is added: normalized events use the existing `events` table.

## 4. Normalization contract

### 4.1 Identity and envelope

| Field | Value |
|---|---|
| `source.provider` | `claude-code` or `codex` |
| `source.adapter` | `claude-hooks` or `codex-hooks` |
| `agent_id` | fixed provider agent identity: `claude-code` or `codex` (hook payload `agent_id` is a subagent id and is stored as `provider_agent_id` instead) |
| `session_id` | provider `session_id` (required; missing → explicit adapter error) |
| `task_id` | explicit when supplied by `--task-id`, `ALAYA_TASK_ID`, `alaya_task_id`, or a provider schema without its own `task_id`; otherwise left empty and ingestion correlation attaches events to the session's active inferred task. Only task-initiating events (`prompt.submitted`, `task.started`) create one when no active task exists; other events stay unassigned |
| `occurred_at` / `observed_at` | hook input has no timestamp → both set to the ingestion time (UTC; injectable `Now` for tests) |
| `reliability` | always `observed` for hook events; never upgraded |
| `metadata` | `provider_event`: original provider hook event name; `alaya.task.id_source`: `hook_option` or `hook_input` when an explicit Task ID was supplied |
| `raw_event` | redacted copy of the provider's original JSON object, with tool-detail fields removed when `capture.tool_details` is false; `EventIngestionService` drops it unless `capture.raw_payloads` is true |
| `payload` | normalized, redacted JSON object built from the provider event (below) |

### 4.2 Event type mapping

| Provider hook event | Normalized `event_type` | Notes |
|---|---|---|
| `SessionStart` | `session.started` | payload `source`, `model` |
| `SessionEnd` | `session.ended` | payload `reason` |
| `UserPromptSubmit` | `prompt.submitted` | payload `prompt`; correlation starts/continues the session task |
| `PreToolUse` | `tool.started` | `tool_name`, `tool_use_id`; tool details gated |
| `PostToolUse` | `tool.completed` | `tool_name`, `tool_use_id`; tool details gated |
| `PostToolUseFailure` (Claude) | `tool.failed` | `tool_name`, `tool_use_id`, `is_interrupt`; error details gated |
| `Stop` | `task.completed` | `task.updated` instead when `stop_hook_active` is true (turn continues); payload `stop_hook_active`, `last_assistant_message` |
| `StopFailure` (Claude) | `task.failed` | payload `error_type`, `stop_hook_active`; `error` (redacted) only when `capture.tool_details` is enabled |
| `Interrupt` (Codex) | `task.aborted` | payload `turn_id`, `permission_mode` |
| `SubagentStart` | `subagent.started` | extension event type; `provider_agent_id`, `agent_type` |
| `SubagentStop` | `subagent.completed` | extension event type; adds `stop_hook_active`, `last_assistant_message` |
| `PreCompact` | `context.compacting` | extension event type; payload `trigger`, `custom_instructions` (Claude) |
| `PostCompact` | `context.compacted` | payload `trigger` |
| `TaskCreated` / `TaskCompleted` (Claude) | `agent.task.created` / `agent.task.completed` | extension event types; provider task-list ids stay in `provider_task_id`, not ALAYA `task_id` |
| anything else | `<provider>.hook.<snake_case_name>` (e.g. `claude.hook.notification`, `codex.hook.permission_request`) | tolerated future events; payload is the redacted input minus `transcript_path` (and tool details when disabled) |

Common payload fields (included when present and non-null): `hook_event_name`,
`cwd`, `model`, `permission_mode`, `prompt_id`, `turn_id`, `provider_agent_id`,
`agent_type`. `transcript_path` is never copied into the normalized payload; it
remains in `raw_event` only when raw capture is enabled. Missing optional fields are
ignored (tolerant parsing); wrong-typed optional fields are ignored; invalid JSON,
non-object input, missing `session_id` or missing `hook_event_name` are explicit
errors.

### 4.3 Idempotency keys

Hooks can be retried or registered by more than one layer, so adapter-generated keys
deduplicate when the provider supplies a stable identifier:

- tool events: `tool_use_id` (Claude and Codex; events without `tool_use_id` keep the
  key empty rather than collapsing distinct calls to the same tool within one turn);
- prompt events: Claude `prompt_id`, Codex `turn_id`;
- `Stop`/`StopFailure`: Claude `prompt_id`, Codex `turn_id`;
- `Interrupt`: Codex `turn_id`;
- `SubagentStart`/`SubagentStop`: provider `agent_id` (plus `turn_id` on Codex);
- `TaskCreated`/`TaskCompleted`: `task_id`.

Key format: `<provider>:<event_type>:<session_id>:<values...>`; keys longer than 200
characters are replaced by `sha256:<hex>`. Events without a stable identifier
(`SessionStart`, `SessionEnd`, compaction events, fallback events) leave the key empty
so ingestion derives one from the event content and occurrence time.

### 4.4 Capture policy and redaction

The hook CLI honors `capture` from the config:

- `capture.events: false` — no events are ingested; the hook still exits 0 silently.
- `capture.tool_details: false` (default) — tool events omit `tool_input`,
  `tool_response`, `error`, `error_details` from both the normalized payload and
  `raw_event`; only `tool_name`, `tool_use_id`, `is_interrupt` remain. For
  `StopFailure` the same switch omits `error` from payload and raw event while
  `error_type` and `stop_hook_active` stay captured.
- `capture.raw_payloads: false` (default) — `raw_event` is dropped by
  `EventIngestionService`; the redacted normalized payload is still stored.
- `capture.raw_payloads: true` — the redacted raw provider object is persisted.
- `last_assistant_message`, prompts, `cwd`, model etc. are captured as part of the
  normalized payload (subject to redaction).

Adapters redact before anything is returned to the caller (requirement: adapters redact
before persisting payloads):

1. **Sensitive keys** — values are replaced with `"[REDACTED]"` when the key
   (normalized to snake_case, so `camelCase`, `PascalCase`, kebab-case and
   `-`/`_` variants are equivalent) equals or ends with `_<suffix>` for:
   `authorization`, `cookie`, `password`, `passwd`, `secret`, `token`, `api_key`,
   `apikey`, `access_key`, `private_key`, `credential`, `credentials`; names
   starting with `authorization_` (for example `authorization_header`) are also
   treated as credential-bearing. Nested objects and arrays are traversed;
   numbers decoded with `UseNumber` stay exact.
2. **Secret-like substrings** in any string value: `Bearer <16+ chars>`,
   `Authorization: Basic …`, `sk-…` (16+), `ghp_/gho_/ghu_/ghs_/ghr_…` (20+),
   `github_pat_…`, `AKIA…` (16 chars), `xox[baprs]-…`, `key=value` style
   assignments for `api_key`/`access_token`/`refresh_token`/`auth_token`/`token`/
   `client_secret`/`password`/`passwd`/`secret`/`secret_access_key` (any value
   length, including quoted values containing spaces), and credentials inside
   URLs (`scheme://user:password@host`).

Limitations: free-form text that does not match these patterns (for example a
customer name or an unrecognized credential format) is stored as part of prompt/tool
text when the corresponding capture flag is enabled; use `capture.events: false` or
`capture.tool_details: false` for stricter privacy.

## 5. Hook CLI contract

`alaya hook claude [--strict] [--task-id ID]` and `alaya hook codex [--strict] [--task-id ID]`

1. Load config (same `--home`/`--config`/`ALAYA_HOME` resolution as other commands).
2. If `capture.events` is false, drain stdin and exit 0 without touching the database.
3. Read at most 16 MiB from stdin (empty input → error).
4. Resolve an explicit Task ID from `--task-id`, then `ALAYA_TASK_ID`; normalize with
   `IncludeToolDetails = capture.tool_details`, `TaskID = resolved`, `Now = time.Now`.
5. Open the existing runtime (same uninitialized and pending-migration errors as other
   commands) and call `EventIngestionService.Ingest`.
6. **Fail-open by default:** any error (config, input, normalization, database state,
   ingestion conflict) is written to stderr and the command exits 0, so an agent hook
   never disrupts the agent. **Never writes to stdout** (Claude Code injects stdout
   from some hook events as model context). Successful runs produce no stdout or
   stderr output (runtime logs are restricted to warn/error for hooks; payloads are
   never logged). `--strict` returns the error (non-zero exit) for manual testing and
   automation; it is not recommended in agent hook configuration.

## 6. Agent Skill (`skills/alaya/SKILL.md`)

Portable Skill with YAML frontmatter (`name: alaya`, description) instructing agents
to: call `alaya_get_context` before substantial tasks; keep Task, Session, Event,
Experience and Proposal IDs distinct; use relevant memories and Seeds while working;
obtain an Event ID from `alaya_submit_event` and submit a concise Experience with
explicit `source_event_ids` through `alaya_submit_experience` after meaningful work;
call `alaya_propose_learning` only with concrete accepted provenance; check
returned status and `alaya_list_seeds` rather than assuming adoption (Runtime policy
may auto-apply L0–L2; L3/deferred stay pending for human review); never claim causal
contribution from activation or adoption; distinguish observed facts from assumptions;
avoid submitting secrets or unnecessary sensitive information. Events are captured
automatically through hooks, so the Skill does not ask the agent to call
`alaya_submit_event` for routine activity. The system keeps working through MCP alone
when the Skill is not invoked.

`SOUL.md` lives in the same Skill directory and is referenced from `SKILL.md` with the
relative path. It defines ALAYA's default identity, values, reasoning style,
communication style and cognitive/governance boundaries. It is not a Memory, Knowledge,
Seed or Governance Policy, is frozen for Phase 9, and is behavioral guidance rather than
a security boundary. Copying `skills/alaya/` therefore installs the Skill and persona
together; no provider-specific persona definition or runtime loading mechanism exists.

## 7. Installation documentation

README gains an **Agent Integrations (Phase 6)** section covering:

- **Claude Code:** `claude mcp add --transport stdio alaya -- alaya serve --provider claude-code`;
  `~/.claude/settings.json` hooks snippet registering `SessionStart`, `SessionEnd`,
  `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `Stop`,
  `SubagentStart`, `SubagentStop`, `PreCompact`, `PostCompact` with
  `"command": "alaya hook claude"`; copying `skills/alaya/` into the agent's skill
  directory (`.claude/skills/alaya/` or `~/.claude/skills/alaya/`).
- **Codex:** `codex mcp add alaya -- alaya serve --provider codex` (or `[mcp_servers.alaya]`
  in `~/.codex/config.toml`); `~/.codex/hooks.json` snippet registering the Codex events
  (`SessionStart`, `SessionEnd`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`,
  `Stop`, `SubagentStart`, `SubagentStop`, `PreCompact`, `PostCompact`, `Interrupt`)
  with `"command": "alaya hook codex"`, `timeout: 3` for `SessionEnd` and `Interrupt`;
  note that Codex requires reviewing/trusting hooks via `/hooks`.
- Non-default `ALAYA_HOME`: pass `--home <dir>` in the hook command or set the
  environment; use an absolute `alaya` path if the agent's PATH does not include it.
- Capture flags and privacy notes (`capture.events`, `capture.tool_details`,
  `capture.raw_payloads`, redaction limitations).

## 8. Testing plan

- **Adapter unit tests (pure, fixture-based):**
  - Claude fixtures: `SessionStart` (source/model), `SessionEnd` (reason),
    `UserPromptSubmit` (prompt + `prompt_id` key), `PreToolUse`/`PostToolUse`/
    `PostToolUseFailure` (tool fields; details on/off; redaction of `api_key`,
    nested token, Bearer in command), `Stop` (`stop_hook_active` false → completed,
    true → updated), `StopFailure`, `SubagentStart/Stop`, `PreCompact/PostCompact`,
    `TaskCreated/TaskCompleted`, unknown future event (`claude.hook.future_event`).
  - Codex fixtures: `SessionStart`, `SessionEnd`, `UserPromptSubmit` (`turn_id`),
    `PreToolUse`/`PostToolUse`, `Stop`, `SubagentStart/Stop`, `PreCompact/PostCompact`,
    `Interrupt` → `task.aborted`, unknown event (`codex.hook.permission_request`),
    `model`/`permission_mode`/`turn_id` common fields preserved.
  - Errors: missing `session_id`, missing `hook_event_name`, non-object JSON, malformed
    JSON, trailing data, empty input; optional wrong-typed fields ignored.
  - Invariants: source/provider/adapter/agent, reliability `observed`, `Validate()`
    passes, `transcript_path` absent from normalized payload, big integers in payload
    preserved, idempotency keys deterministic and hashed when long.
- **CLI integration tests (`internal/cli`, real SQLite in `t.TempDir()`):**
  - `alaya hook claude` sequence over injected stdin: SessionStart → UserPromptSubmit
    → PreToolUse → PostToolUse → Stop; stdout is empty; events listed via
    `alaya event list --json` with provider `claude-code`, adapter `claude-hooks`,
    observed reliability, inferred task correlation, task completed; default payload
    has no `tool_input`.
  - Config flags: `capture.events: false` stores nothing; `tool_details: true` +
    `raw_payloads: true` stores redacted `tool_input` in payload and redacted raw
    event (`raw_event` present, secrets redacted).
  - `alaya hook codex` sequence: SessionStart → UserPromptSubmit (turn_id) →
    PreToolUse → Interrupt → Stop; provider `codex`, event types normalized.
  - Fail-open: uninitialized home, malformed stdin, pending migration (`0005_pending.sql`)
    → exit 0, stdout empty, message on stderr, no rows; `--strict` → non-nil error.
  - Help: root help lists `hook`; `alaya hook claude --help` documents `--strict` and
    stdin; `skills/alaya/SKILL.md` exists with required guidance and tool names.

## 9. Deferred / limitations

- No automated installer writes agent config files; installation is documented
  snippets. `alaya hook` is the only new CLI surface.
- Real-environment status is recorded in `docs/FINAL_ACCEPTANCE_REPORT.md`.
  Claude Code 2.1.346 is **real-environment verified** against a local
  Windows build through MCP, hooks, governed Seed adoption and Task B context
  activation. Codex 0.179.0-alpha.5.1 has **registration/discovery
  verification only**: isolated `codex exec` could not authenticate, so real
  Codex task execution, lifecycle capture and learning-loop behavior are not
  claimed. This authentication issue is tracked as an independent integration
  verification item; it requires no ALAYA Core or adapter redesign.
- Hook payload schemas are verified against provider documentation at implementation
  time; adapters tolerate unknown events/fields but provider schema changes may still
  require mapping updates. `transcript_path` transcripts are not parsed.
- `SessionStart`/`SessionEnd`/compaction/fallback events have no provider-stable
  event id, so duplicate hook invocations for those events are stored as separate
  observations.
- Hook payloads have no provider task ID by default; ALAYA task boundaries are inferred
  from prompt/Stop events and the session's active task unless the hook command is
  given an explicit `--task-id`, `ALAYA_TASK_ID`, or reserved `alaya_task_id` input.
- Codex hooks require trust review and may be disabled by policy; Codex has no
  `PostToolUseFailure`/`StopFailure`, which the adapter simply never receives.
- Redaction covers common credential keys and token patterns only (see §4.4).
- Claude Code/Codex runtime verification is documentation- and fixture-based only; the
  real agents are not executed in CI. macOS/Linux runtime remains cross-compiled only
  and `go test -race` remains CI-only on this machine.
