# Phase 1–7 Final Acceptance Report

**Repository state:** merged `main` commit `409eff5dae375612a0c26e59a4e22e6030e27c7d`, containing the duplicate-key canonicalization fix.

**Scope:** completion and verification only. No Phase 8, product-scope expansion, architecture redesign, persistence-layer replacement, integration-interface replacement, governance-model change, or new infrastructure was introduced.

## Implementation Summary

- Replaced generic map decoding in `event.CanonicalJSON` with a stdlib token walker that rejects duplicate object keys at every nesting level before they can be silently overwritten.
- Preserved existing canonicalization semantics: sorted object keys, compact whitespace, preserved array order, exact decimal number normalization, decoded/re-encoded strings, and no payload mutation.
- Added deterministic duplicate-key tests for root objects, nested objects, objects in arrays, escaped equivalent keys, empty keys, and deep nesting.
- Kept `ComputeIdempotencyKey` fields and behavior unchanged; ambiguous payloads are rejected before canonical hashing.

## Changed Files

**Domain**

- `internal/domain/event/event.go`
- `internal/domain/event/event_test.go`

**Application, infrastructure, integrations**

- None.

**Tests**

- `internal/domain/event/event_test.go`

**Documentation**

- `README.md`
- `docs/TECHNICAL_DECISIONS.md`
- `docs/PHASE6_DESIGN.md`
- `docs/FINAL_ACCEPTANCE_REPORT.md`

## Verification Matrix

| Verification | Result | Evidence |
|---|---|---|
| Canonical JSON duplicate keys | PASS | `TestCanonicalJSONRejectsDuplicateKeys`; duplicate keys at root, nested, array-contained and escaped-key forms are rejected with a deterministic error. |
| Go unit tests | PASS | Local `go test ./... -count=1`, 2026-12-21 UTC; all packages with tests passed. |
| Race tests | PASS | Local `go test -race ./... -count=1`, 2026-12-21 UTC; all packages with tests passed. |
| Integration tests | PASS | Same command set; real SQLite-backed application, storage, CLI, MCP and hook integration tests passed. |
| Phase 7 E2E | PASS | `TestPhase7TaskAToTaskBLearningLoopEndToEnd` passed in the full suite and focused CLI run. |
| Claude Code real integration | PASS | Claude Code 2.1.346 discovered/called all seven ALAYA MCP tools, captured 50 real lifecycle rows with 50 unique idempotency keys, captured session/task/tool/prompt lifecycle events, and used the approved Seed in a fresh session. Evidence is sanitized in `build/verification/`. |
| Codex real integration | FAIL | Codex CLI 0.179.0-alpha.5.1 registered ALAYA and exposed `mcp__alaya` in the rendered prompt, but `codex exec` could not authenticate in an isolated subprocess. Therefore no real Codex task, lifecycle capture, or learning-loop workflow is claimed. |
| Windows runtime | PASS | All local commands ran on Windows 11 x64 with Go 1.26.0; unit, integration, race and runtime verification passed. |
| Linux runtime | NOT RUN | Linux binaries were built only. No Linux runtime execution was performed. |
| macOS runtime | NOT RUN | macOS binaries were built only. No macOS runtime execution was performed. |
| GitHub Actions | PASS | Latest run `50717445774` for `main` commit `173aaf485fce08176ce99562c429485011b76cb4` succeeded on 2026-12-21, including the duplicate-key fix and the current acceptance report. |

## Local Verification Evidence

- Environment: Windows 11 x64, Go 1.26.0, git 2.51.0.windows.1.
- Commands: `gofmt` on changed files, `go vet ./...`, `go test ./... -count=1`, `go test -race ./... -count=1`, `go build ./...`.
- Cross-compilation: `GOOS=windows GOARCH=amd64`, `GOOS=linux GOARCH=amd64`, `GOOS=linux GOARCH=arm64`, and `GOOS=darwin GOARCH=arm64` all built with `CGO_ENABLED=0`.
- Cross-compilation is not runtime verification. Linux and macOS runtime verification remain not run.

## GitHub Actions Evidence

- Commit SHA: `173aaf485fce08176ce99562c429485011b76cb4`.
- Workflow run URL: https://github.com/alaya-agi/alaya/actions/runs/50717445774.
- Run ID: `50717445774`.
- Job: `Format, vet, test, build` — success.
- Started: 2026-12-21T02:54:27Z; completed: 2026-12-21T02:55:38Z.
- Steps: checkout, setup Go, format, vet, test, race, build and cross-compile all succeeded.

## Claude Code Verification

**Environment**

- Claude Code: 2.1.346 native, commit `196f1b6ab6d5`, Windows x64.
- ALAYA: local build from the current working tree.
- Isolation: temporary ALAYA home, temporary MCP config, temporary Claude settings and no-session persistence.

**Installation and startup**

- `--mcp-config` with `--strict-mcp-config` registered a stdio ALAYA server.
- Claude reported all seven ALAYA MCP tools.
- An allowed tool call to `alaya_list_seeds` returned `{"count":0,"seeds":[]}` on the empty initialized database.
- Schema acceptance and client execution were exercised by the successful structured tool calls. Claude blocked unallowlisted MCP tools by normal permission policy, which is expected behavior.
- A deliberately missing/executable-format-invalid MCP server was reported by Claude and did not alter the ALAYA database.

**Lifecycle capture**

- Hook events configured: `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, `SessionEnd`.
- Captured types include `session.started`, `prompt.submitted`, `tool.started`, `tool.completed`, `task.completed` and `session.ended`.
- Real capture used one Claude session identity and a stable inferred ALAYA task identity.
- Correlation IDs/prompt IDs were retained in payload fields and reflected in deterministic idempotency keys.
- SQLite persisted 50 rows with 50 unique idempotency keys; no duplicate row was introduced by retries in the captured runs.

**Cognitive workflow**

- A real Claude session submitted an Experience through `alaya_submit_experience`.
- Human CLI approval created the authoritative Experience.
- A real Claude session submitted a Seed learning proposal through `alaya_propose_learning`.
- Human governance approved the proposal, then adopted the Seed through `alaya seed adopt`.
- A fresh Claude session called `alaya_get_context` for a related Task B.
- ALAYA returned Seed `Reject duplicate JSON keys` with its disposition and provenance; Claude correctly stated that `{"a":1,"a":2}` is ambiguous and should be rejected.
- `activation list` independently persisted one activation for Task B.

**Failure behavior**

- Invalid hook JSON failed open (exit 0, stderr only); `--strict` failed with a deterministic non-zero error.
- Invalid/missing MCP startup did not load ALAYA tools and did not corrupt or add ALAYA data.
- Default capture omitted `tool_input`; sensitive keys and token-bearing command strings were redacted by the existing tests and hook policy.

## Codex Verification

**Environment**

- Codex CLI: `codex-cli 0.179.0-alpha.5.1`, Windows x64.
- Isolation: separate `CODEX_HOME` and temporary ALAYA home.

**Observed**

- `codex mcp add`/configuration was represented in `codex mcp get alaya`.
- `codex debug prompt-input` rendered the deferred `mcp__alaya` namespace and its ALAYA description, proving configuration-based MCP discovery.

**Blocked**

- `codex exec` in an isolated subprocess returned `Not logged in. Run codex login or set CODEX_API_KEY.`
- The parent Desktop-managed session does not expose reusable CLI credentials through a standalone auth file.
- Therefore the real Codex lifecycle, cognitive workflow and tool call verification is **FAIL/NOT RUN**, not PASS.

**Independent integration verification item**

- Resolve an isolated Codex CLI authentication method that does not reuse or expose Desktop-managed credentials.
- Then rerun the real Codex MCP tool calls, lifecycle capture, Task A → Learning → Task B workflow, duplicate delivery and failure scenarios.
- This is an external integration verification task. It requires no ALAYA Core, adapter redesign, or product-scope change.

## Task D Interpretation

The Phase 7 E2E and real Claude workflow establish:

- Data-flow integrity through lifecycle events, Experience, proposals, governed approval, Seed adoption, activation and evaluation.
- Context availability: an approved active Seed is returned to a later task with provenance and uncertainty.

They do **not** establish:

- Improved Agent intelligence.
- Causal learning.
- A statistically valid performance improvement from Seed context.

Evaluation records intentionally retain `causal_status: not_established`.

## Known Limitations

- Linux and macOS have build verification only; runtime is not run.
- Codex real-agent execution is blocked by isolated-subprocess authentication; only registration/discovery is verified. Resolve it as the independent integration verification item above.
- Claude `SessionStart`/`SessionEnd` and compaction-style events do not provide provider-stable IDs, so exact redelivery can create distinct observations. Events carrying prompt/tool IDs deduplicate.
- The real Claude failure test exercised missing/invalid MCP startup and malformed hook input; a live mid-session transport interruption was not forced.
- Claude integration used a custom local model route, not Anthropic first-party API infrastructure.
- Cross-platform runtime behavior beyond Go/SQLite portability is not proven.
- No automatic installer writes agent configuration.

## Release Recommendation

**READY WITH DOCUMENTED LIMITATIONS**

The MVP’s Phase 1–7 behavior, Windows runtime, race safety, full test suite, post-merge CI, SQLite persistence and real Claude Code learning loop are verified. Release remains limited because Linux/macOS runtime verification and real Codex agent-task verification are incomplete.
