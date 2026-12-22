# P8-R — Real Claude Code End-to-End Run Record

**Date:** 2026-12-22  
**Host:** Windows  
**Model:** `opencode-go/deepseek-v4.1-flash`  
**Claude Code:** `2.1.353`  
**Purpose:** Verify the repaired Event → Experience → Proposal → Governance → Context chain with a real Claude Code task, not only fixtures.

This run validates the Claude Code Host integration with a DeepSeek model. It does not
measure the cognitive performance of a Claude model.

## 1. Isolated setup

- Working root: `build/p8r/e2e` (gitignored).
- ALAYA home: `build/p8r/e2e/alaya-home` (`alaya init`, schema version 5).
- Test repository: `build/p8r/e2e/repo`, a small Go module containing a real failing
  whitespace-counting test.
- MCP server command:
  `alaya.exe serve --home build/p8r/e2e/alaya-home --provider claude-code`.
- Hook command:
  `alaya.exe hook claude --home build/p8r/e2e/alaya-home --task-id p8r-e2e-001`.
- Follow-up hook command:
  `alaya.exe hook claude --home build/p8r/e2e/alaya-home --task-id p8r-e2e-002`.
- Skill installed at `repo/.claude/skills/alaya/SKILL.md`.

The real task was to fix `CountWords` so whitespace separated by tabs, newlines or
repeated spaces is counted correctly, and to keep `go test ./...` green. Claude changed
`strings.Split(text, " ")` to `strings.Fields(text)` in `wordfreq.go`; the test run then
reported `ok example.com/wordfreq`.

## 2. Observed Claude Code tool calls

The first run recorded these ALAYA MCP calls in `first-run.stream.jsonl`:

1. `mcp__alaya__alaya_get_context` — `task_id: "p8r-e2e-001"`.
2. `mcp__alaya__alaya_submit_event` — `agent_id: "claude-code"`,
   `task_id: "p8r-e2e-001"`, `event_type: "task.completed"`.
3. `mcp__alaya__alaya_submit_experience` — explicit
   `source_event_ids: ["2a961875-b92b-4e98-a63c-0f9662ef8fbb"]`.
4. `mcp__alaya__alaya_propose_learning` — first Memory attempt omitted `memory_type`
   and was rejected without creating a row; Claude corrected the payload and retried.
5. `mcp__alaya__alaya_propose_learning` — accepted Memory proposal.
6. `mcp__alaya__alaya_propose_learning` — accepted Knowledge proposal.

The failed Memory attempt did not create a proposal or entity; the persisted proposal
table contains exactly the accepted Experience, Memory and Knowledge proposals below.

## 3. Persisted objects and provenance

| Object | ID | Status / decision | Provenance |
| --- | --- | --- | --- |
| Task | `p8r-e2e-001` | `completed`; `alaya.task.origin=explicit`, `alaya.task.id_source=hook_option` | All hook events for the run carry this explicit Task ID |
| Event | `2a961875-b92b-4e98-a63c-0f9662ef8fbb` | `task.completed`; provider `claude-code`, adapter `alaya-mcp` | Submitted by `alaya_submit_event`; this is the Event ID used as `source_event_ids` |
| Experience | `591b915d-9abc-472e-8d8a-9dd22774f26d` | Proposal `accepted`; `decision_status=auto_applied`, `governance_level=L0` | `source_event_ids=["2a961875-b92b-4e98-a63c-0f9662ef8fbb"]`, confidence `0.95` |
| Memory | `60aefe68-a43b-48e4-874f-89f6473327d6` | Entity `active`; proposal `accepted`; `auto_applied`, `L0` | `source_experience_ids=["591b915d-9abc-472e-8d8a-9dd22774f26d"]`, `source_event_ids=["2a961875-b92b-4e98-a63c-0f9662ef8fbb"]`, tags `go`, `countwords`, `recovery` |
| Knowledge | `69cb18f9-d4b3-4966-9b3d-64a0d8fb1487` | Entity `supported`; proposal `accepted`; `auto_applied`, `L1` | `source_memory_ids=["60aefe68-a43b-48e4-874f-89f6473327d6"]`, `evidence_refs=["event:2a961875-b92b-4e98-a63c-0f9662ef8fbb", "experience:591b915d-9abc-472e-8d8a-9dd22774f26d"]` |
| Seed | — | none created | P8-R did not force a Seed; governance was unchanged |

Task/hook alignment checks:

- Hook events used provider `claude-code`, adapter `claude-hooks`, agent
  `claude-code`, and the explicit Task ID `p8r-e2e-001` with metadata
  `alaya.task.id_source=hook_option`.
- The MCP event used provider `claude-code`, adapter `alaya-mcp`, and agent
  `claude-code`; no agent-provider conflict occurred.
- The explicit Task row has `alaya.task.origin=explicit` and
  `alaya.task.id_source=hook_option`.

## 4. Governance and audit evidence

The persisted proposal decisions were:

| Proposal ID | Type | Level | Status | Decision status | Decision reason |
| --- | --- | --- | --- | --- | --- |
| `591b915d-9abc-472e-8d8a-9dd22774f26d` | experience | L0 | `accepted` | `auto_applied` | `runtime policy governance-revision-v1 level L0 requirements passed` |
| `60aefe68-a43b-48e4-874f-89f6473327d6` | memory | L0 | `accepted` | `auto_applied` | `runtime policy governance-revision-v1 level L0 requirements passed` |
| `69cb18f9-d4b3-4966-9b3d-64a0d8fb1487` | knowledge | L1 | `accepted` | `auto_applied` | `runtime policy governance-revision-v1 level L1 requirements passed` |

Read-only SQLite inspection of `audit_logs` confirmed `proposal.created` (actor `mcp`),
entity creation (`experience.created` / `memory.created` / `knowledge.created`, actor
`runtime`) and `proposal.applied` (actor `runtime`) for all three IDs.

## 5. Context retrieval

### Direct CLI projection

`alaya context build --task p8r-e2e-followup --description "CountWords whitespace handling in Go"`
returned:

- Memory `60aefe68-a43b-48e4-874f-89f6473327d6` (relevance `1.0`) with the
  Experience/Event provenance above.
- Knowledge `69cb18f9-d4b3-4966-9b3d-64a0d8fb1487` (`status=supported`, relevance `0.8`)
  with the Memory ID and evidence refs above.
- No Seeds.

### Independent real Claude follow-up

A second Claude Code invocation used Task ID `p8r-e2e-002` and called only
`mcp__alaya__alaya_get_context` with description
`"CountWords whitespace handling in Go using strings.Fields"`. The tool returned both
objects from the previous task:

- Memory `60aefe68-a43b-48e4-874f-89f6473327d6`
  (`source_experience_ids=["591b915d-9abc-472e-8d8a-9dd22774f26d"]`,
  `source_event_ids=["2a961875-b92b-4e98-a63c-0f9662ef8fbb"]`).
- Knowledge `69cb18f9-d4b3-4966-9b3d-64a0d8fb1487` (`status=supported`,
  `source_memory_ids=["60aefe68-a43b-48e4-874f-89f6473327d6"]`,
  `evidence_refs=["event:2a961875-b92b-4e98-a63c-0f9662ef8fbb", "experience:591b915d-9abc-472e-8d8a-9dd22774f26d"]`).
- Uncertainty reported by the projection:
  `knowledge 69cb18f9-d4b3-4966-9b3d-64a0d8fb1487 is supported, not validated`.
- No Seeds were returned.

This confirms the accepted Knowledge is projected as **supported, not validated**;
the trust boundary remains intact.

## 6. Evidence artifacts

The following gitignored artifacts were produced by the run:

- `build/p8r/e2e/first-run.stream.jsonl` and `first-run.stderr.log`
- `build/p8r/e2e/followup-run.stream.jsonl` and `followup-run.stderr.log`
- `build/p8r/e2e/events.json`, `tasks.json`, `proposals.json`, `memory.json`,
  `knowledge.json`, `context-followup.json`
- `build/p8r/e2e/mcp.json`, `hooks-settings.json`, `hooks-settings-followup.json`
- Isolated database: `build/p8r/e2e/alaya-home/alaya.db`

The test repository remained uncommitted after Claude's one-line fix; its diff was:

```diff
-	for _, word := range strings.Split(text, " ") {
+	for _, word := range strings.Fields(text) {
```
