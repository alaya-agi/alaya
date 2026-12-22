# Phase 5 — MCP Server: Design Blueprint

**Status:** Implemented (2026-12-20); verified SDK facts and decisions recorded in `TECHNICAL_DECISIONS.md` D25.
**Sources:** `docs/mvp-design.md` §11 (MCP Interface), §12 (CLI), Phase 5 acceptance; `docs/IMPLEMENTATION_PLAN.md` §5 (MCP Integration Strategy), §6 milestone 5; `docs/TECHNICAL_DECISIONS.md` open items for Phase 5.

**Governance revision note (D29, 2026-12-21):** The server still exposes exactly
seven tools and no approval, rejection or Seed-adoption tool. `alaya_submit_experience`
and `alaya_propose_learning` go through the shared `CreateProposal(s)` service, where
Runtime governance policy may auto-apply L0–L2 proposals in the creation transaction.
Their responses report `status: "accepted"`, `"pending"` (L3 or deferred validation),
or, for batches, `"mixed"`; `alaya_propose_learning` accepts `evaluation` as well.
L3 human review and Seed adoption remain CLI/application-only. See
[`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md) and
`TECHNICAL_DECISIONS.md` D29.

## 1. Scope

Delivered in Phase 5:

1. MCP server over stdio using the official Go SDK
   (`github.com/modelcontextprotocol/go-sdk` **v1.9.1**), constructed in
   `internal/integration/mcp`.
2. Seven MCP tools — thin adapters over the existing application services:
   `alaya_get_context`, `alaya_submit_event`, `alaya_submit_experience`,
   `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds`,
   `alaya_propose_learning`.
3. Structured inputs and outputs (inferred JSON Schemas + `StructuredContent`),
   explicit tool errors, provenance in results.
4. CLI `alaya serve` starting the stdio server through `internal/app` with the same
   initialization / pending-migration guards as other commands.
5. Small application-layer additions required by the tools:
   `SeedFilter.Query` / `SeedFilter.Units` (for `alaya_list_seeds` query filtering) and
   `Service.CreateProposals` (atomic multi-proposal creation for
   `alaya_propose_learning`).

Explicitly **not** in Phase 5: Claude Code / Codex adapters, hooks and Agent Skill
(Phase 6); Seed adoption workflow, contribution/evaluation records, Task A → Task B
learning loop (Phase 7); HTTP/SSE transport, daemon mode, MCP resources/prompts/sampling;
automatic approval of any proposal at the Phase 5 baseline (Runtime L0–L3 policy was
added later by D29, see the governance revision note above).

Acceptance mapping (spec Phase 5):

| Acceptance | Where satisfied |
|---|---|
| An external MCP client can retrieve context | `alaya_get_context` → `cognitive.Service.BuildContext` |
| Events can be submitted | `alaya_submit_event` → `lifecycle.IngestionService.Ingest` |
| Experiences and proposals can be submitted | `alaya_submit_experience` and `alaya_propose_learning` → `cognitive.Service.CreateProposal(s)` (Runtime policy may auto-apply L0–L2; L3/deferred stay pending) |
| Memory, Knowledge and Seed can be searched | `alaya_search_memory`, `alaya_search_knowledge`, `alaya_list_seeds` → `cognitive.Service` retrieval methods |

## 2. Verified go-sdk facts (2026-12-20, v1.9.1, Go 1.27.3)

Downloaded module inspected (`go mod download -json`) and exercised with a probe
program using the real SDK server, in-memory transport and SDK client:

- Module `github.com/modelcontextprotocol/go-sdk` v1.9.1; `go.mod` declares
  `go 1.25.0`; license Apache-2.0 for new contributions / MIT for existing code.
  Direct dependency `github.com/google/jsonschema-go` v0.4.3 is pulled in for schema
  inference.
- Server: `sdk.NewServer(&sdk.Implementation{Name, Title, Version}, &sdk.ServerOptions{Instructions, Logger})`;
  `sdk.AddTool[In, Out](server, &sdk.Tool{Name, Description, Annotations}, handler)`
  where the handler is `func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error)`.
  `server.Run(ctx, transport)` blocks until the client disconnects or `ctx` is
  cancelled. `server.Connect(ctx, transport, nil)` returns a session for tests.
- Transports: `&sdk.StdioTransport{}` is hard-wired to `os.Stdin`/`os.Stdout`;
  `&sdk.IOTransport{Reader, Writer, MaxLineLength}` speaks the same newline-delimited
  JSON-RPC over injected streams (used by `alaya serve` and CLI tests);
  `sdk.NewInMemoryTransports()` returns a connected pair for tests.
- Client (tests): `sdk.NewClient(&sdk.Implementation{...}, nil)`,
  `client.Connect(ctx, transport, nil)` → `*ClientSession` with `ListTools(ctx, nil)`
  and `CallTool(ctx, &sdk.CallToolParams{Name, Arguments})`.
- Structured output: when `Out` is not `any`, `AddTool` infers `outputSchema` from the
  Go type. On success `StructuredContent` is auto-populated with the marshalled value
  and `Content` gets a JSON text block when unset. The client sees
  `res.StructuredContent` as `map[string]any`.
- Tool errors: a handler returning a regular `error` is converted by the SDK into a
  normal result with `IsError=true` and the error text in `Content` (no JSON-RPC error);
  protocol-level problems stay JSON-RPC errors. Output-schema violations surface as
  `CallTool` errors, so outputs must always conform.
- Schema inference (`jsonschema-go`): non-`omitempty` fields are `required`;
  `omitempty` fields are optional; `*float64` with `omitempty` becomes
  `type: ["null","number"]`; `time.Time` becomes `type: "string"`;
  `map[string]any` becomes an open object; **`json.RawMessage` is inferred as an
  array of integers** and must not appear in input/output structs. `[]T` fields with
  `omitempty` infer as `type: ["null","array"]`; slices should still be returned
  non-nil so clients get `[]` instead of `null`/omitted.
- Probe results: success call returned `IsError=false` with structured content and JSON
  text; handler error returned `IsError=true` with `text="explicit failure for err"`.

## 3. Architecture

```text
internal/integration/mcp/        (package mcp; SDK imported as sdk)
├── server.go   Deps, NewServer, tool registration, annotations, tool list constant
├── types.go    MCP input/output DTOs, schema tags, conversions
├── tools.go    seven handlers and validation helpers
└── server_test.go, ...            integration tests (real SQLite + SDK client)

internal/cli/
├── serve.go    `alaya serve` command (stdio transport over injected stdin/stdout)
└── phase5_test.go                 CLI + SDK client end-to-end tests
```

Dependency direction: `cli ─► app ─► application/{cognitive,lifecycle} ─► domain`;
`cli ─► internal/integration/mcp ─► application service interfaces + domain types`;
`internal/integration/mcp` imports the SDK and never imports `internal/storage/sqlite`,
`internal/cli` or `internal/app`. The domain layer is untouched.

`Deps` passed to `NewServer`:

```go
type Deps struct {
    Cognitive *cognitive.Service      // proposals, retrieval, context, seeds
    Ingestion *lifecycle.IngestionService // event ingestion
    Logger    *slog.Logger            // logger for the SDK (nil → discard)
    Version   string                  // server implementation version (buildinfo)
}
```

`NewServer(deps Deps) (*sdk.Server, error)` validates that both services are present
and registers the tools. It performs no database access at construction time.

Service reuse: `app.Runtime.Cognitive()` and `app.Runtime.EventIngestion()` back both
CLI and MCP tools; handlers only translate/validate inputs, call the shared service and
shape outputs. No business logic lives in the MCP layer.

## 4. Tool contracts

Common rules:

- Names and JSON fields follow spec §11.1 snake_case. Required fields are non-omitempty
  in the Go input structs; optional fields use `omitempty`.
- Every handler checks `ctx.Err()` first (via the service, which does this) and returns
  service validation errors as-is; the SDK turns them into `IsError=true` results with
  the message text. Messages keep the service wording (e.g. `task_description is required`,
  `unsupported seed status "x" (supported: ...)`).
- Outputs are structured objects validated against the inferred output schema. Result
  collections (`results`, `seeds`, `proposals`) are always serialized as arrays; empty
  optional `omitempty` fields (for example empty sections of `CognitiveContext`) may be
  omitted on the wire. Provenance (`source_*_ids`, `evidence_refs`, `activation_id`,
  `event.id`) is included whenever present.
- Payload numbers are decoded with `UseNumber` (the `jsonObject` input type), so large
  integers in event and proposal payloads keep their exact digits through validation,
  canonical JSON and storage instead of being rounded through float64.
- Logs go to the configured logger (stderr in `alaya serve`); payload contents
  (event payload, experience fields, proposal payloads) are never logged.
- Tool annotations: read-only tools (`alaya_search_memory`, `alaya_search_knowledge`,
  `alaya_list_seeds`) set `ReadOnlyHint=true`, `DestructiveHint=false`,
  `IdempotentHint=true` and `OpenWorldHint=false`; the additive write tools
  (`alaya_get_context` records activations, `alaya_submit_event`,
  `alaya_submit_experience`, `alaya_propose_learning`) set `ReadOnlyHint=false`,
  `DestructiveHint=false`, `IdempotentHint=false` and `OpenWorldHint=false` (for
  `alaya_submit_event` with an explicit `idempotency_key`, the key makes retries
  idempotent at the application level; the annotation stays false because it is
  tool-level).

### 4.1 `alaya_get_context`

Description: "Retrieve relevant cognitive context (Memories, Knowledge, applicable
Seeds) for a task with provenance, uncertainties and recorded Seed activations."

Input:

```go
type getContextInput struct {
    AgentID         string `json:"agent_id,omitempty"`
    SessionID       string `json:"session_id,omitempty"`
    TaskID          string `json:"task_id,omitempty"`
    TaskDescription string `json:"task_description"`
    WorkingContext  string `json:"working_context,omitempty"` // optional extension
    Limit           int    `json:"limit,omitempty"`           // per-section; 0 → service defaults 5/5/3, max 50
}
```

Mapping: `cognitive.ContextRequest{TaskID, TaskDescription, WorkingContext, AgentID,
SessionID, MemoryLimit: in.Limit, KnowledgeLimit: in.Limit, SeedLimit: in.Limit}`;
`MaxChars` stays at the service default (4000). Output: `cogcontext.CognitiveContext`
(`task_id`, `agent_id`, `session_id`, `memories`, `knowledge`, `seeds`, `constraints`,
`uncertainties`, `generated_at`) whose items carry provenance and `activation_id`.
When `TaskID` is omitted or blank, `BuildContext` allocates a UUIDv4 and returns
it in `CognitiveContext.TaskID` for reuse by later calls in the same task; explicit
IDs remain supported for resuming existing tasks. Each omitted call allocates a new
ID (no server-side session or task state is retained).
Side effects: records one `seed_activations` row per projected Seed via
`BuildContext` (additive, Seed rows unchanged); hence not read-only.

### 4.2 `alaya_submit_event`

Description: "Submit an Agent lifecycle event (e.g. task.started, task.completed,
tool.failed). Returns the stored normalized event, duplicate flag and task correlation.
Use idempotency_key to make retries safe."

Input:

```go
type submitEventInput struct {
    EventType      string            `json:"event_type"`                // required; unknown types allowed
    AgentID        string            `json:"agent_id"`                  // required
    SessionID      string            `json:"session_id,omitempty"`
    TaskID         string            `json:"task_id,omitempty"`
    Payload        map[string]any    `json:"payload,omitempty"`         // JSON object; default {}
    OccurredAt     string            `json:"occurred_at,omitempty"`     // RFC3339; default now (UTC) extension
    CorrelationID  string            `json:"correlation_id,omitempty"`
    IdempotencyKey string            `json:"idempotency_key,omitempty"` // optional retry key
    Metadata       map[string]string `json:"metadata,omitempty"`
}
```

Mapping: builds `event.LifecycleEvent` with `Source{Provider: "mcp", Adapter:
"alaya-mcp", ProviderVersion: in.Version}`, `Reliability: event.ReliabilityObserved`,
`Payload` marshalled from `Payload`, `OccurredAt` parsed from RFC3339 (default
`time.Now().UTC()`, invalid → explicit error `occurred_at must be RFC3339: ...`),
`ObservedAt: time.Now().UTC()`; calls `Ingestion.Ingest`. Ingestion validates, applies
defaults, correlates session/task and persists atomically with idempotency.

Output (`submitEventOutput`): `duplicate` (bool), `event` (`eventView`: id,
protocol_version, source, agent_id, session_id, task_id, event_type, occurred_at,
observed_at, payload as `any`, metadata, correlation_id, idempotency_key, reliability)
and `correlation` (`task_id`, `basis`, `inferred`, `created_task`). `RawEvent` is
intentionally never exposed.

### 4.3 `alaya_submit_experience`

Description: "Submit an interpreted Experience for a task as a cognitive proposal.
Runtime governance policy normally applies an L0 Experience automatically; pending or
deferred responses report decision_status and decision_reason. The tool never directly
approves or adopts proposals and does not accept agent_id."

Input:

```go
type submitExperienceInput struct {
    TaskID         string            `json:"task_id"`
    Summary        string            `json:"summary"`
    Situation      string            `json:"situation,omitempty"`
    Actions        []string          `json:"actions,omitempty"`
    Outcome        string            `json:"outcome,omitempty"`
    Lessons        []string          `json:"lessons,omitempty"`
    EvidenceRefs   []string          `json:"evidence_refs,omitempty"`    // free-form only
    SourceEventIDs []string          `json:"source_event_ids"`           // required Event IDs
    Confidence     *float64          `json:"confidence,omitempty"`       // extension; default 0.5
    Metadata       map[string]string `json:"metadata,omitempty"`
}
```

Mapping: creates an Experience proposal via `CreateProposal{Type: ProposalExperience,
Payload: {task_id, summary, situation, actions, outcome, lessons, evidence_refs,
source_event_ids, confidence}, SourceTaskID: task_id, EvidenceRefs: evidence_refs,
Actor: "mcp", Metadata: {"submitted_via": "mcp"}}`. `source_event_ids` is required and
must contain Event IDs returned by `alaya_submit_event`; `evidence_refs` is free-form
and is never converted into Event IDs. If `source_event_ids` is missing or empty the
tool returns an explicit error naming the expected Event ID type. `confidence`
defaults to `0.5` so a spec-shaped call yields a neutral score instead of 0. Passing
`EvidenceRefs` on the proposal input keeps `proposals.evidence_refs` and
`proposalView.evidence_refs` populated; apply/approval merges payload and proposal
evidence with duplicates removed by the Experience normalizer. The task must already
exist (`source_task_id` is checked at creation, `ErrNotFound` surfaces as an explicit
tool error). Under D29 an L0 Experience is normally applied in the creation
transaction; wrong or missing event provenance defers it as `pending` with
`decision_status=deferred` and a typed `decision_reason`. Output: `proposalView` (`id`,
`proposal_type`, `status`, `decision_status`, `decision_reason`, `governance_level`,
`source_task_id`, `evidence_refs`, `created_at`), where `status` is `accepted` or
`pending`.

### 4.4 `alaya_search_memory` / 4.5 `alaya_search_knowledge`

Description: "Search Memories/Knowledge by full-text query (all terms must match).
Returns ranked results with relevance and provenance."

Input (both):

```go
type searchMemoryInput struct { // and searchKnowledgeInput
    Query string `json:"query"`           // required; must yield at least one searchable unit
    Limit int    `json:"limit,omitempty"` // default 10, max 100
}
```

Mapping: `SearchMemories{Query, Limit}` / `SearchKnowledge{Query, Limit}` (service
applies default statuses: memory `active`; knowledge `supported`/`validated`, and
clamps limit). Output:

```go
type searchMemoryOutput struct {
    Query   string            `json:"query"`
    Count   int               `json:"count"`
    Results []memoryHitView   `json:"results"` // {relevance, memory: memory.Memory}
}
type searchKnowledgeOutput struct {
    Query   string                `json:"query"`
    Count   int                   `json:"count"`
    Results []knowledgeHitView    `json:"results"` // {relevance, knowledge: knowledge.Knowledge}
}
```

Entity JSON shapes are the canonical domain JSON already exposed by CLI `--json`
(provenance arrays included). Read-only: no activation rows or other writes.

### 4.6 `alaya_list_seeds`

Description: "List Seeds and their current status; query matches Seed text (all terms
must match)."

Input:

```go
type listSeedsInput struct {
    Query  string `json:"query,omitempty"`  // optional text filter
    Status string `json:"status,omitempty"` // optional: candidate, validated, active, deprecated, retired
    Limit  int    `json:"limit,omitempty"`  // default 10, max 100
}
```

Mapping: `ListSeeds(SeedFilter{Status, Query, Limit})`. Handler normalizes
`Limit` (`<= 0` → 10, `> 100` → 100). Output: `listSeedsOutput{Count int, Seeds
[]seed.Seed}` (`Seeds` non-nil). Read-only.

### 4.7 `alaya_propose_learning`

Description: "Submit learning proposals (Memory, Knowledge, Seed or Evaluation)
derived from a task in one transaction. Runtime governance policy applies authorized
L0–L2 proposals in that transaction; L3 or missing-reference proposals stay pending
for human review. The returned status is accepted, pending or mixed."

Input:

```go
type proposeLearningInput struct {
    TaskID    string                  `json:"task_id"`
    Summary   string                  `json:"summary,omitempty"`
    Proposals []learningProposalInput `json:"proposals"` // at least one
}
type learningProposalInput struct {
    Type    string         `json:"type"`    // memory | knowledge | seed | evaluation
    Payload map[string]any `json:"payload"` // schema follows the typed proposal payload
}
```

Mapping: handler trims and validates inputs, then calls
`cognitive.Service.CreateProposals` with one `CreateProposalInput` per item
(`Type`, `Payload` marshalled to JSON, `SourceTaskID: task_id`, `Actor: "mcp"`,
`Metadata: {"submitted_via": "mcp"}` plus `"summary"` when provided). All proposals
are created in a single transaction: invalid payloads/persistence failures roll back
the whole batch, while missing provenance defers only that proposal. Credential-like
payloads, proposal metadata (including `summary`) or evidence refs fail with
`ErrPrivacyRestricted` and roll back the whole batch. `type` accepts
`memory`, `knowledge`, `seed`, `evaluation` case-insensitively (trimmed and
lowercased; `experience` is rejected here and belongs to
`alaya_submit_experience`); unknown types return an explicit supported-types error.
`payload` is optional in the inferred schema so omitted or empty payloads get the
handler's consistent `proposals[i].payload is required` error. Payloads are strictly
validated by the existing proposal payload rules (unknown fields rejected; Seed
proposals cannot set `status` and always start as `candidate`).
Output: `proposeLearningOutput{TaskID, Summary, Count, Status, Proposals
[]proposalView}`, where aggregate `Status` is `"accepted"` (all applied), `"pending"`
(none applied) or `"mixed"`. Each `proposalView` also exposes `decision_status`,
`decision_reason` and `governance_level`. No approval/adoption call exists in this
server.

## 5. Application-layer additions

1. **`SeedFilter` query support** (`internal/application/cognitive/ports.go`,
   `service.go`; `internal/storage/sqlite/cognitive_store.go`):
   - `SeedFilter` gains `Query string` (caller input) and `Units []string` (derived
     from `Query` by `Service.ListSeeds` via `queryUnits`; adapters match every unit).
   - `Service.ListSeeds`: trims `Query`; a non-empty query with no searchable units
     returns `seed query has no searchable terms`; otherwise fills `Units`.
   - SQLite `ListSeeds`: for each unit appends
     `(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(description) LIKE ? ESCAPE '\' OR
     LOWER(disposition) LIKE ? ESCAPE '\' OR LOWER(applicability) LIKE ? ESCAPE '\' OR
     LOWER(expected_effect) LIKE ? ESCAPE '\')` with `%<escapeLike(unit)>%`; conditions
     are ANDed with status/origin filters and applied before `ORDER BY ... LIMIT ?`.
     Reuses `escapeLike`; no new tables or migrations.
   - Existing CLI `seed list` behavior is unchanged (no `--query` flag added in
     Phase 5).

2. **Atomic batch proposal creation** (`internal/application/cognitive/service.go`):
   - `CreateProposals(ctx, inputs []CreateProposalInput) ([]governance.CognitiveProposal, error)`
     validates every input first (same path as `CreateProposal`: normalize, validate,
     `buildEntity` preview, transition/audit preparation), then inserts all proposals
     with their `proposal.created` transitions and audit logs in one transaction; a
     missing `source_task_id` returns `ErrNotFound` and rolls back all rows.
   - `CreateProposal` delegates to the same preparation code for a single input, so
     behavior and existing tests stay identical. Empty `inputs` returns
     `at least one proposal is required`.

## 6. CLI `alaya serve`

- New command `alaya serve [--provider PROVIDER]` (plus the persistent
  `--home`/`--config`):
  loads config via `openExistingRuntime` (same uninitialized and pending-migration
  errors as other commands), obtains `Cognitive()` and `EventIngestion()`, builds the
  MCP server (`NewServer` with `buildinfo.Get().Version` and the configured source
  provider, default `mcp`), logs `mcp server starting`
  (transport stdio) to the configured logger and runs `sdk.Server.Run` over
  `&sdk.IOTransport{Reader: stdin, Writer: stdout}`.
- `Options` gains `In io.Reader` (default `os.Stdin`) with an `env.in()` helper so
  tests can inject pipes; `IOTransport` is wrapped with no-op closers so the CLI does
  not close the process streams.
- stdout carries only MCP protocol messages; logs and errors stay on stderr. On
  context cancellation (SIGINT/SIGTERM) or client disconnect (`stdin` EOF) the server
  stops; `context.Canceled` from a cancelled command context is treated as a clean
  exit. The runtime is closed deterministically and its close error is returned when
  Run succeeded.
- Root command long help gains a Phase 5 sentence; README command table and examples
  document `alaya serve`.

## 7. Error model, limits and safety

- Tool execution errors (validation, not found, storage) are returned as Go errors
  from handlers → `IsError=true` results with the error text; no partial writes because
  every write goes through an application-service transaction.
- No arbitrary SQL, no entity mutation tool beyond the governed proposal path; no
  approval/rejection/adoption tool over MCP. Proposal tools go through Runtime policy,
  which may auto-apply L0–L2; L3 or deferred proposals stay pending for human review.
- Input schema enforcement is automatic (typed inputs validated against inferred
  schema before the handler runs); unknown arguments are rejected by the SDK
  (`additionalProperties: false`).
- Stdio line limit stays at the SDK default (16 MiB); retrieval and list limits are
  bounded by the services (search 100; context sections 50; seeds 100).
- Logs never include payload content; `RawEvent` is never returned.

## 8. Test matrix

- **Application unit/integration tests (real SQLite):**
  - `SeedFilter` query: units ANDed across all five searchable fields, status/origin
    combined with query, no-match, 2-rune Chinese/English units, punctuation-only query
    error, limit applied after filtering.
  - `CreateProposals`: multiple proposals created in one transaction with transitions
    and audit logs; L0–L2 auto-apply and L3/deferred pending behavior; missing
    provenance defers only that proposal; one invalid payload rolls back all (no
    proposals/transitions/audit rows); missing source task rolls back all; empty input
    error; `CreateProposal` behavior unchanged.
- **MCP integration tests (`internal/integration/mcp`, real SQLite + SDK client over
  `NewInMemoryTransports`):**
  - `ListTools`: exactly the seven names; non-empty descriptions; read-only annotations
    on search/list tools; write tools marked non-destructive/non-open-world; required
    fields present in input schemas.
  - `alaya_get_context`: seeded memory/knowledge/active Seed projected with provenance
    and `activation_id`, activation row persisted with task/agent/session; irrelevant
    or inactive records excluded; missing `task_description` → `IsError`; empty
    results still valid structured output (`TestGetContextToolEmpty`).
  - `alaya_submit_event`: stores event with source `mcp`/`alaya-mcp`, reliability
    `observed`, correlation basis; duplicate with same `idempotency_key` returns
    `duplicate=true` and the original event; invalid `occurred_at`/empty `event_type`
    → `IsError`; invalid payload type rejected by schema (tool error); large integer
    payload numbers preserved exactly (`TestSubmitEventPreservesLargeIntegers`).
  - `alaya_submit_experience`: explicit `source_event_ids` creates an L0 Experience
    proposal that is auto-applied (with `evidence_refs` echoed); evidence-only calls
    are rejected rather than converted; missing/wrong provenance stays pending with
    `decision_status`/`decision_reason`; `confidence` override respected; unknown task
    → `ErrNotFound` text.
  - `alaya_propose_learning`: single-batch creates proposals and applies authorized
    L0–L2 entries (aggregate status `accepted`/`pending`/`mixed`), while missing
    provenance defers only those entries; unsupported type, empty proposals or invalid
    payload → error and no rows created (atomic); approval remains CLI-only.
  - `alaya_search_memory` / `alaya_search_knowledge`: ranked results with provenance,
    default status exclusion, limit handling, missing query → `IsError`, no activation
    rows written.
  - `alaya_list_seeds`: status/query filters, limit normalization, empty result as
    `[]`, invalid status → explicit error.
  - Unknown tool name and malformed arguments: tool/JSON-RPC error behavior matches
    SDK expectations.
- **CLI tests (`internal/cli`):**
  - `alaya serve` over injected stdin/stdout pipes with an SDK client: initialize
    succeeds, `ListTools` returns 7 tools, one tool call round-trips (e.g.
    `alaya_submit_event` then `alaya_list_seeds` / `alaya_get_context`), stdout
    contains only protocol JSON, logs appear on stderr, cancelling the context shuts
    the command down cleanly.
  - Uninitialized home and pending migration (`0005_pending.sql`) return the standard
    actionable errors without starting the server.
  - Help shows `serve`.

## 9. Deferred / limitations

- Claude Code and Codex registration, hooks and the Agent Skill are Phase 6.
- Seed adoption workflow, contribution/evaluation records, beliefs and the Task A →
  Task B learning loop are Phase 7.
- Transport is stdio only; no HTTP/SSE/streamable endpoint or daemon mode.
- No MCP resources, prompts, sampling, or authentication (local stdio process).
- Events submitted through the generic MCP tool carry source provider `mcp` by
  default (adapter `alaya-mcp`); `alaya serve --provider claude-code|codex` aligns MCP
  events with the corresponding hook provider, while reliability remains `observed`.
- No MCP tool to approve/reject proposals or inspect transition/audit history beyond
  the fields returned by list/search/get-context tools; explicit human review and
  Seed adoption stay in the CLI/application.
