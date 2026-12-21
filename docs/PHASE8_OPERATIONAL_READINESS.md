# Phase 8 — Operational Readiness Report

**Date:** 2026-12-21
**Scope:** P8.1 Operational Readiness (P8.1-01 … P8.1-05)
**Baseline:** commit `7ebaedd` + P8.1 documentation and Skill updates (no Go code changes)
**Result:** **PASS with noted limitations** — P8.1 checks are complete; P8.2 setup may start once its remaining decisions are frozen.

## 1. Environment

| 项目 | 值 |
| --- | --- |
| OS | Windows x64 |
| Go | 1.26.0 |
| ALAYA | local build from the current working tree (`v0.0.0-20261221070140-7ebaedd9f4cc+dirty`) |
| SQLite | 3.54.1 (WAL, foreign keys on) |
| Claude Code | 2.1.353 |
| Probe model | `zhipu/glm-5.4` via the local Claude Code model proxy |
| Test suite | `go test ./... -count=1` — all packages passed |

Probe artifacts are under `build/phase8/` (gitignored, not part of the repository).

## 2. Summary

| Item | Result | Evidence |
| --- | --- | --- |
| P8.1-01 Documentation contradictions | PASS | README already aligned with D29; historical banners added to `GOVERNANCE_IMPLEMENTATION_AUDIT.md` and `mvp-design.md` |
| P8.1-02 Config, governance and implementation | PASS | `alaya config show` defaults verified; policy `governance-revision-v1`; config/cognitive/CLI tests pass |
| P8.1-03 Backup / restore | PASS | Isolated `--home` smoke: init, status, doctor, config show, backup create, backup restore, seed list |
| P8.1-04 Claude Code MCP / Hooks / Skills | PASS with findings | Real Claude Code session connected to ALAYA MCP, loaded the Skill, captured hooks, submitted an accepted Experience |
| P8.1-05 Report and usage guide | PASS | This report and [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md) |

## 3. Detailed checks

### 3.1 Documentation alignment (P8.1-01)

README statements already match the L0–L3 governance revision:

- `README.md:5` — overall status including the governance model revision;
- `README.md:189`–`:190` — L0–L3 policy and automatic application;
- `README.md:327` — Seed adoption workflow;
- `README.md:367`/`:380` — configuration defaults and both `require_seed_approval` values.

Historical documents were annotated without rewriting their original audit facts:

- `docs/GOVERNANCE_IMPLEMENTATION_AUDIT.md` — top banner marks it as a pre-D29 historical audit and points to the current D29 documents;
- `docs/mvp-design.md` — top D29 governance note plus an in-place superseded note at §6.9 for the old "candidate must not automatically become active" rule;
- `docs/TECHNICAL_DECISIONS.md` D28 was already marked superseded; no change needed.

### 3.2 Config, governance and implementation (P8.1-02)

`alaya config show --home <temp-home>` returned the default configuration:

- `runtime.max_context_items: 20`
- `runtime.max_context_tokens: 8000`
- `capture.events: true`, `capture.tool_details: false`, `capture.raw_payloads: false`, `capture.retention_days: 0`
- `governance.require_seed_approval: false`
- `governance.require_knowledge_review: false`
- `logging.level: info`, `logging.format: text`

Implementation checks:

- `internal/application/cognitive/governance.go` defines policy version `governance-revision-v1` and L0–L3 classification;
- high-impact/weak-provenance or explicitly gated Seeds remain L3; low-risk L2 Seeds require database-verified provenance;
- `go test ./internal/config ./internal/application/cognitive ./internal/cli -count=1` passed;
- the full suite `go test ./... -count=1` also passed.

### 3.3 Backup and restore smoke (P8.1-03)

Run with isolated temporary homes (`build/p81-smoke-20261221-205633` and `build/p81-restore-20261221-205633`):

| Command | Result |
| --- | --- |
| `alaya init --home <temp>` | schema version 5, 5 migrations applied |
| `alaya status --home <temp>` | schema 5, SQLite 3.54.1, WAL, foreign keys on |
| `alaya doctor --home <temp>` | 9 ok, 0 warnings, 0 failed |
| `alaya config show --home <temp>` | default config loaded |
| `alaya backup create --home <temp>` | backup created and verified (integrity ok) |
| `alaya backup restore <backup> --home <second-temp> --replace` | restored, schema 5, integrity ok |
| `alaya seed list --home <temp>` | empty database: `No seeds found.` |
| `alaya memory search --home <temp>` | expected usage error: a query, id or tag is required |

The real user profile was not touched. Note that `alaya config` requires the `show` subcommand and `alaya memory search` requires a query, id or tag; the Phase 8 plan was corrected accordingly.

### 3.4 Claude Code MCP, Hooks and Skills (P8.1-04)

Isolation used:

- temporary project directory: `build/phase8/p81-claude-20261221-211213/project`;
- temporary ALAYA home: `build/phase8/p81-claude-20261221-211213/alaya-home`;
- temporary `mcp.json` registering `alaya serve --home <temp-home>`;
- project-level `.claude/settings.json` with `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, `SessionEnd` hooks;
- project-level `.claude/skills/alaya/SKILL.md`, copied from `skills/alaya/SKILL.md`;
- Claude flags: `--strict-mcp-config --mcp-config <mcp.json> --setting-sources project --permission-mode dontAsk --no-session-persistence`;
- existing Claude Code authentication environment was reused; no credential values were written to probe artifacts.

Results:

1. **MCP:** Claude reported the ALAYA server as connected and exposed all seven ALAYA tools. A real `alaya_get_context` call for task `p81-claude-probe2` succeeded and returned an empty projection (`generated_at`, `task_id`) on the fresh database.
2. **Skill:** the `alaya` skill was registered (available in `slash_commands`) and loaded through the Skill tool; the model followed its get-context / experience-submission workflow.
3. **Hooks:** the successful probe session (`a5f75a89-5bd9-4064-bff1-01f8f4585492`) persisted 14 lifecycle rows: `session.started`, `prompt.submitted`, 5 × `tool.started`, 5 × `tool.completed`, `task.completed`, `session.ended`.
4. **Cognitive workflow:** the agent called `alaya_submit_event` (event `b8bdfcf5-6f54-4c2c-ac8b-fb59407528e9`) and `alaya_submit_experience`; the Experience proposal `ae5a3729-8594-4ade-bf07-3bc1937cc797` was `accepted` (verified with `alaya proposal list`).

#### Findings from the probe

- **Skill gap found and fixed:** on the first probe, `alaya_submit_experience` failed with `evidence_refs or source_event_ids must contain at least one event id` because hooks do not expose their event IDs to the agent. `skills/alaya/SKILL.md` step 5 now instructs the agent to call `alaya_submit_event` first when no event ID is visible; the second probe then succeeded. No Go code was changed.
- **Task ID linkage needs a P8.2 rule:** the hook pipeline inferred a hook task (`36d6b6ed-f496-4cd5-acbc-5324e6481a11`) while the MCP submission used the explicit task ID `p81-claude-probe2`. Both are recorded, but they are not the same task row. P8.2 must define how manifest task IDs map to hook-inferred tasks (for example via an explicit event or a documented mapping table).
- **Model routing:** the user's default routed model `opencode-go/hy4` was rejected by the local proxy with HTTP 403 (`not one of the models ticked`), so the probe used `zhipu/glm-5.4`; Claude emitted an `unrecognized_model` warning but the run succeeded. P8.2 must pin a working model and record its exact identifier before experiments begin.
- **Permission scope:** the probe ran with an explicit tool allowlist and `dontAsk` permission mode; no files were edited.

## 4. Known limitations and open items

These are **not** P8.1 failures, but they must be resolved or explicitly scoped before P8.2/P8.4:

1. **Seed/Knowledge isolation for B/B0/C2** is still an open protocol decision: `alaya_get_context` always projects active Seeds and `alaya_list_seeds` exposes candidate/pending Seeds; the experiment must freeze a configuration/tool restriction or add a minimal explicit switch.
2. **Task catalog and M/N split** are not frozen; P8.2 needs 20–30 real tasks with base commits, acceptance criteria and held-out allocation.
3. **Evaluator, rubric, error taxonomy and Prediction Ledger** need to be frozen before P8.3/P8.4.
4. **Cost capture:** hooks do not directly expose token usage; define the transcript/other source or the fallback cost definition (wall-clock/turns/tool calls).
5. **P8.5 remains open:** real Codex authentication, Linux runtime and macOS runtime are not verified in this report; P8.5 does not block P8.2–P8.4.

## 5. Readiness decision

P8.1 Operational Readiness is **complete with documented limitations**. The Claude Code MCP/hooks/skill path is operational on Windows with the probe model, backup/restore and configuration checks pass, and documentation no longer contradicts the D29 governance model. P8.2 can begin after the open items in §4 (especially seed/knowledge isolation, model pinning, task-ID mapping and task catalog) are frozen.

## 6. P8.2 decision update（2026-12-21）

- **Model pinned:** `opencode-go/deepseek-v4.1-flash` was verified with a minimal Claude Code 2.1.353 probe (`is_error: false`, result `OK`). The `[claude-code:unrecognized_model]` warning still appears but the call succeeds; this is the Phase 8 model.
- **Isolation decided:** configuration + tool permission restrictions; no explicit Seed code switch (T17 deferred).
- **Task catalog frozen:** [`PHASE8_TASK_CATALOG.md`](PHASE8_TASK_CATALOG.md) — 25 active tasks (20 accumulation + 5 evaluation), 2 deferred.
- **Baseline replay decided:** canonical-base replay at code baseline `d866222` (after the P8.2 ID-continuity readiness fix).

## 7. P8.2 operational blocker found and fixed（2026-12-21）

During P8.2 MCP isolation validation, accepted proposals returned their **proposal** ID while the created Experience/Memory/Knowledge/Seed entity received a different generated ID. MCP agents therefore could not build the provenance chain `Experience -> Memory -> Knowledge -> Seed` or reference `experience_id` without out-of-band database access; a Memory proposal using the ID returned by `alaya_submit_experience` stayed `pending` with a missing Experience reference.

- **Fix (`d866222`):** proposal and created entity share the same ID for auto-applied and human-approved proposals (`internal/application/cognitive/service.go`); pending proposals reuse that ID when approved.
- **MCP/Skill guidance:** MCP tool descriptions and `skills/alaya/SKILL.md` now state that an accepted proposal's returned `id` is the created entity ID and can be reused in provenance fields.
- **Regression test:** `internal/integration/mcp/id_chain_test.go` exercises Event -> Experience -> Memory -> Knowledge -> active Seed through real MCP tool calls, plus the pending -> human-approved path, without database lookups for IDs.
- **Verification:** `go test ./... -count=1` passed after the fix.
- **Re-freeze:** Phase 8 code baseline advanced from `9249c9e` to `d866222`; task requirements and the 25-task split are unchanged.

## 8. P8.2 validation outcome（2026-12-21）

P8.2 environment setup and isolation validation are **complete**. The repeatable check script provisioned all six arms, created real MCP Events/Experiences/Memories/Knowledge/Seeds, verified C2 fork and frozen Seed behavior, and ran minimal Claude Code probes in A/B0/B/C1 with the pinned model. All checks passed:

- C1 produced an active Seed and projected `memories=2, knowledge=2, seeds=1`;
- B and B0 produced no active Seeds and project no Seeds; B0 additionally projects no Knowledge (`knowledge=0`);
- C2 inherited the active Seed, kept it after a new Seed proposal, and left the new proposal `pending`;
- Claude Code exposed no ALAYA MCP tools/skill in A, five tools in B0, six in B, and all seven in C1;
- all probes completed with `is_error=false` and zero isolation violations.

See [`PHASE8_PILOT_SETUP_VALIDATION.md`](PHASE8_PILOT_SETUP_VALIDATION.md) for the check matrix and costs, [`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md) for the frozen evaluation rules, and [`PHASE8_USAGE_GUIDE.md`](PHASE8_USAGE_GUIDE.md) for commands.
