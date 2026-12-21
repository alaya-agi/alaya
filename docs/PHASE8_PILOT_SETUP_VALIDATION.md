# Phase 8 — Pilot Setup Validation Report

**Date:** 2026-12-21
**Scope:** P8.2 Pilot Setup & Baseline
**Code baseline:** `d866222`
**Status:** **PASS** — six-arm environment, ALAYA state persistence, C2 fork, tool/permission isolation, and real Claude Code probes verified; P8.3 may start under [`PHASE8_EVALUATION_PROTOCOL.md`](PHASE8_EVALUATION_PROTOCOL.md).

## 1. Environment

| 项目 | 值 |
| --- | --- |
| OS | Windows x64 |
| Go | 1.26.0 |
| ALAYA | local build from `d866222` |
| Claude Code | 2.1.353 |
| Model | `opencode-go/deepseek-v4.1-flash` |
| Trial repository | ALAYA (`D:\Codes\qiulin\alaya`) |
| Validation artifact | `build/phase8/isolation-20261221-215154/` (gitignored) |

## 2. Environment layout

[`scripts/phase8/Setup-PilotRun.ps1`](../scripts/phase8/Setup-PilotRun.ps1) provisions:

```text
<phase-root>/
  arms/<Arm>/alaya-home/            # persistent ALAYA state across tasks for the arm
  arms/<Arm>/arm.json
  runs/<TaskId>/<Arm>/
    repo/                           # clean clone at the frozen base commit
    run.json
    mcp.json
    hooks-settings.json             # kept outside repo; passed via --settings
    prompt.md                       # exact prompt used by Run-PilotTask
    artifacts/                      # stream, init, tool calls, diff, context snapshots
    state/pre/ and state/post/      # CLI snapshots + consistent DB backups
    result.json
```

Key isolation properties verified:

- every task/arm clone is detached at `d866222`; `origin`, branches/tags/remotes and unreachable later commits are removed;
- ALAYA home/DB is **persistent per arm** across tasks (canonical-base replay affects code only);
- hook settings, MCP config, prompts, and evidence stay outside the task repo;
- hook and MCP configs are isolated per arm, and credentials from user `.claude/settings.json` are injected into the child process environment only, never persisted in artifacts;
- `WebFetch` / `WebSearch` are denied in every arm.

Arm configuration:

| Arm | Persistent home | `require_seed_approval` | `require_knowledge_review` | MCP tools |
| --- | --- | --- | --- | --- |
| A | none | — | — | none |
| B0 | fork from B at M=20 | `true` | `true` | get_context, submit_event, submit_experience, search_memory, propose_learning |
| B | accumulates | `true` | `false` | six tools; no `alaya_list_seeds` |
| C1 | accumulates | `false` | `false` | all seven tools |
| C2 | fork from C1 at M=20 | `true` | `false` | six tools; no `alaya_list_seeds` |
| D | fork from B at M=20 | `true` | `false` | same as B + static principles prompt block |

## 3. Validation results

Command:

```powershell
.\scripts\phase8\Invoke-PilotIsolationCheck.ps1 -BaseCommit d866222 -ProbeBudgetUsd 0.35
```

Result: **all checks passed** (`isolation-report.json`).

### 3.1 Service/fixture checks (MCP)

Real MCP calls created Events → Experiences → Memories → Knowledge → Seed proposals in each arm:

| Check | Result |
| --- | --- |
| C1 low-risk Seed | accepted and active (`active=1`) |
| B / B0 / D Seed proposal | pending; `active=0` |
| B context | memories `2`, knowledge `2`, seeds `0` |
| B0 context | memories `2`, knowledge `0`, seeds `0` |
| C1 context | memories `2`, knowledge `2`, seeds `1` |
| D context | memories `2`, knowledge `2`, seeds `0` |
| C2 fork from C1 | inherited active Seed `1`; new Seed proposal pending; active remains `1`; context projects `1` |

The MCP fixture also re-verified the `d866222` ID-continuity fix: the ID returned by `alaya_submit_experience` was accepted as `source_experience_ids` for Memory, and accepted Memory/Knowledge IDs were accepted as provenance for the Seed chain.

### 3.2 Real Claude Code probes

| Arm | Result | Cost | Observed |
| --- | --- | --- | --- |
| A | `is_error=false`, exit 0 | `$0.079064` | no MCP server/tools, no ALAYA skill; `hook_task_id=null` |
| B0 | `is_error=false`, exit 0 | `$0.1329425` | five MCP tools; `alaya_list_seeds` and `alaya_search_knowledge` absent; context `memories=2, knowledge=0, seeds=0` |
| B | `is_error=false`, exit 0 | `$0.13638` | six MCP tools; `alaya_search_knowledge` present, `alaya_list_seeds` absent; context `memories=2, knowledge=2, seeds=0` |
| C1 | `is_error=false`, exit 0 | `$0.155681` | all seven MCP tools; called `alaya_get_context` and `alaya_list_seeds`; context `memories=2, knowledge=2, seeds=1` |

All non-A probes captured distinct `session_id` and hook-inferred `hook_task_id`; manifest `task_id` is passed explicitly to MCP calls. All probes reported zero isolation violations.

## 4. P8.2 blocker fixed

Before this validation, accepted proposal IDs differed from created entity IDs, so an MCP caller could not chain Experience → Memory → Knowledge → Seed without database access. Fix `d866222` reuses the proposal ID as the created entity ID for auto-applied and human-approved proposals, with regression coverage in [`internal/integration/mcp/id_chain_test.go`](../internal/integration/mcp/id_chain_test.go). Full `go test ./... -count=1` passed.

## 5. Known limitations

- `alaya_get_context` always projects active Seeds. B/B0/D maintain zero active Seeds through `require_seed_approval: true` and operator discipline; if a Seed is manually adopted in those arms, isolation is violated and the runner's active-Seed check flags it.
- B0 and D fork from B, and C2 forks from C1: inherited Memory/Knowledge history carries the influence of the source arm's earlier behavior (declared confounding).
- D's static principles are injected as a prompt block; presentation cannot be identical to `alaya_get_context` Seed projections.
- Windows only in this round; Linux/macOS runtime remains P8.5.
- `Bash` / `PowerShell` are not OS-level network-sandboxed; WebFetch/WebSearch are disabled, and contamination must be checked from trajectories.
- Only one repository is used; P8.4 conclusions are a single-repo case study.
