# ALAYA
## Technical Architecture & Implementation Specification

**Version:** 0.1  
**Status:** Initial Development Specification  
**Architecture:** Go Modular Monolith  
**Deployment:** Local-first  
**Primary Integration:** MCP + Agent Skills + Lifecycle Adapters  
**Storage:** SQLite

---

> **Governance revision note (D29, 2026-12-21):** This is the initial MVP specification. Where it describes mandatory human approval for every cognitive change, or says AI-generated proposals must not be applied automatically, the current L0–L3 Runtime policy supersedes it: ordinary L0–L2 changes may be applied in the proposal transaction on creation, while L3 (high-impact, security-sensitive, weak/unverified-provenance, or explicitly gated) changes require human authorization. See [`README.md`](../README.md), [`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md), and [`TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) D29.

# 1. Project Overview

## 1.1 What is ALAYA?

ALAYA is an evolving cognitive architecture for AI Agents.

It provides a persistent cognitive layer that allows existing AI Agents to accumulate, organize, retrieve, evaluate, and evolve knowledge and behavioral dispositions across tasks and sessions.

ALAYA is not another AI Agent, LLM, or chatbot.

It does not replace the reasoning and execution capabilities of existing Agents. Instead, it organizes their cognitive continuity over time.

**Core positioning:**

> ALAYA — The Cognitive Layer for AI Agents.

中文定位：

> ALAYA 是面向 AI Agent 的认知层，使 Agent 能够在跨任务、跨会话的运行过程中持续积累经验、形成知识、演化认知倾向，并在后续任务中利用这些积累改善行为。

## 1.2 Product Principles

The implementation MUST follow these principles:

1. **Agent-independent:** ALAYA Core must not depend on any specific Agent implementation.
2. **Local-first:** User cognitive data is stored locally by default.
3. **LLM-independent:** ALAYA must not depend on a specific LLM provider.
4. **Cognitive continuity:** Experience and knowledge must remain available across Agent sessions.
5. **Governed evolution:** AI-generated proposals must not automatically become authoritative cognitive state.
6. **Traceability:** Important cognitive state changes must have provenance and history.
7. **Minimum sufficient architecture:** Only implement mechanisms necessary to demonstrate the core product value.
8. **Modular monolith:** Keep logical boundaries clear without introducing unnecessary distributed services.

## 1.3 Initial Target Users and Agents

The initial target scenario is software development using Code Agents.

Initial integrations:

- Claude Code
- OpenAI Codex

The architecture must allow additional Agent integrations without modifying the Cognitive Core.

---

# 2. Product Scope

## 2.1 MVP Objectives

The MVP must demonstrate the following complete workflow:

1. An Agent starts a development task.
2. ALAYA receives task lifecycle events.
3. ALAYA retrieves relevant historical cognitive context.
4. The Agent uses this context while performing the task.
5. Task results and relevant experiences are recorded.
6. ALAYA extracts candidate memories and knowledge.
7. ALAYA can propose candidate Seeds.
8. Candidate Seeds can be evaluated and explicitly adopted.
9. A subsequent related task can activate relevant Seeds.
10. The activated Seeds influence the context provided to the Agent.
11. The system can evaluate whether the cognitive intervention produced a useful behavioral difference.

The central MVP hypothesis is:

**Past experience, when organized into validated cognitive dispositions, can systematically improve the behavior of an Agent in future tasks.**

This is the primary difference between ALAYA and a conventional Agent Memory or RAG system.

## 2.2 MVP Functional Scope

### Required

- Local runtime
- SQLite persistence
- Unified Agent Lifecycle Event Protocol
- Agent session and task tracking
- Event and Experience management
- Memory management
- Knowledge management
- Basic Seed lifecycle
- Context retrieval and projection
- MCP server
- CLI
- Agent Skills
- Claude Code adapter
- Codex adapter
- Provenance and audit history
- Basic evaluation and recovery

### Deferred

The following are explicitly outside the initial MVP:

- Multi-Agent collective intelligence
- Distributed state synchronization
- Autonomous execution of development tasks
- Autonomous goal generation
- Full causal discovery engine
- Complex causal inference algorithms
- Large-scale vector database
- Independent web console
- Multi-user collaboration
- Self-modification of governance policies
- Independent Agent orchestration runtime

Do not implement deferred features unless explicitly requested.

---

# 3. High-Level Architecture

## 3.1 Logical Architecture

ALAYA consists of four logical components.

### A. Cognitive Core

Responsible for domain models and cognitive state.

Responsibilities:

- Experience
- Memory
- Knowledge
- Belief
- Seed
- Goal and Intention
- Cognitive state
- Provenance
- Cognitive state transitions

### B. Cognitive Runtime

Responsible for organizing cognitive operations during Agent execution.

Responsibilities:

- Task context initialization
- Relevant memory retrieval
- Knowledge retrieval
- Seed activation
- Context projection
- Experience recording
- Task evaluation

### C. Evolution Runtime

Responsible for controlled changes to long-term cognitive state.

Responsibilities:

- Learning proposals
- Candidate Seed creation
- Seed evaluation
- Seed adoption
- Seed refinement
- Seed retirement

### D. Governance

Responsible for authority and integrity.

Responsibilities:

- Distinguishing proposals from adopted state
- Recording provenance
- Validating state transitions
- Enforcing permissions
- Recording important changes
- Supporting rollback and recovery

Governance is a cross-cutting concern, not an independent Agent or reasoning engine.

## 3.2 System Architecture

```text
                  AI Agents
             ┌────────┴────────┐
             │                 │
        Claude Code          Codex
             │                 │
       MCP / Hooks / Skills / Adapters
             │
             ▼
       ALAYA Local Runtime
             │
     ┌───────┴────────┐
     │                │
Cognitive Runtime  Evolution Runtime
     │                │
     └───────┬────────┘
             │
        Cognitive Core
             │
         Governance
             │
       Storage Layer
             │
          SQLite
```

## 3.3 Deployment Model

The MVP MUST use a local modular monolith.

The CLI and MCP server share the same application services and domain logic.

Do not create independent microservices.

Initially, MCP can run as a stdio process. Multiple Agent configurations can launch separate ALAYA processes while accessing the same local database.

SQLite transaction handling and busy timeout must be configured appropriately.

A standalone daemon and HTTP API may be introduced later if actual requirements justify them.

---

# 4. Technology Stack

## 4.1 Primary Stack

| Component | Technology |
|---|---|
| Language | Go |
| MCP | Official or actively maintained Go MCP SDK |
| Database | SQLite |
| Database access | database/sql |
| CLI | Cobra |
| Configuration | YAML |
| Logging | slog |
| Serialization | encoding/json |
| Search | SQLite FTS5 |
| Testing | Go testing |
| Migrations | Versioned SQL migrations |

Before selecting a specific third-party library, verify its maintenance status, API stability, licensing, and compatibility with the current Go version.

Avoid introducing dependencies without a clear requirement.

## 4.2 Engineering Constraints

- Use the latest stable Go version available at implementation time.
- Keep the application buildable as a single executable.
- Support macOS, Linux, and Windows where practical.
- Prefer standard library functionality.
- Avoid unnecessary reflection and complex dependency injection frameworks.
- Use interfaces at meaningful boundaries, not for every struct.
- Keep domain logic independent of storage and Agent protocols.

---

# 5. Repository Structure

Use the following initial structure:

```text
alaya/
├── cmd/
│   └── alaya/
│       └── main.go
│
├── internal/
│   ├── domain/
│   │   ├── agent/
│   │   ├── event/
│   │   ├── experience/
│   │   ├── memory/
│   │   ├── knowledge/
│   │   ├── belief/
│   │   ├── seed/
│   │   ├── goal/
│   │   └── governance/
│   │
│   ├── application/
│   │   ├── task/
│   │   ├── context/
│   │   ├── experience/
│   │   ├── memory/
│   │   ├── knowledge/
│   │   ├── seed/
│   │   └── evaluation/
│   │
│   ├── runtime/
│   │   ├── cognitive/
│   │   ├── evolution/
│   │   └── lifecycle/
│   │
│   ├── integration/
│   │   ├── mcp/
│   │   ├── claude/
│   │   └── codex/
│   │
│   ├── storage/
│   │   └── sqlite/
│   │
│   ├── config/
│   └── cli/
│
├── skills/
│   └── alaya/
│       └── SKILL.md
│
├── migrations/
├── docs/
├── go.mod
└── README.md
```

This is a logical starting structure, not a requirement to implement every package immediately.

Create packages incrementally when their responsibilities become concrete.

Avoid circular dependencies.

Dependency direction:

```text
Integration ───────┐
CLI ───────────────┤
                   ▼
              Application
                   │
                   ▼
                Domain

Application ───────► Storage Interfaces
                         ▲
                         │
                    SQLite Adapter
```

The domain layer must never import MCP, SQLite, Claude Code, or Codex packages.

---

# 6. Core Domain Model

The MVP must preserve the semantic boundaries between the following entities.

## 6.1 Agent

Represents an external AI Agent.

Important fields:

- id
- name
- provider
- version
- created_at
- metadata

Examples:

- claude-code
- codex

## 6.2 Session

Represents an Agent execution session.

Important fields:

- id
- agent_id
- started_at
- ended_at
- status
- metadata

## 6.3 Task

Represents a logical unit of work.

A session may contain multiple tasks.

Important fields:

- id
- session_id
- agent_id
- title
- description
- goal
- status
- started_at
- completed_at
- metadata

## 6.4 Event

Event represents a recorded occurrence or state transition.

Important fields:

- id
- event_type
- source
- agent_id
- session_id
- task_id
- occurred_at
- observed_at
- payload
- metadata

Events are immutable after successful recording, except for explicitly documented administrative corrections represented by additional audit records.

## 6.5 Experience

Experience represents an interpreted record of an Agent's participation in or observation of an event and its outcome.

Experience is not identical to Event.

Important fields:

- id
- task_id
- summary
- situation
- actions
- outcome
- lessons
- evidence_refs
- source_event_ids
- confidence
- created_at

An Experience may reference multiple Events.

An Event does not automatically become an Experience.

## 6.6 Memory

Memory preserves useful historical information.

Important fields:

- id
- memory_type
- content
- summary
- source_experience_ids
- source_event_ids
- tags
- created_at
- updated_at
- status

The MVP may initially support:

- Episodic Memory
- Semantic Memory
- Procedural Memory

Memory must preserve its provenance.

## 6.7 Knowledge

Knowledge represents a structured claim or understanding supported by evidence.

Important fields:

- id
- title
- claim
- explanation
- context
- evidence_refs
- source_memory_ids
- confidence
- limitations
- status
- created_at
- updated_at

Knowledge must not be treated as automatically true merely because an LLM generated it.

The MVP may use statuses:

- candidate
- supported
- validated
- rejected
- deprecated

## 6.8 Belief

Belief represents an accepted but potentially revisable proposition held by the system.

Belief is part of the conceptual domain model, but a complete Belief Runtime is not required for the MVP.

Do not collapse Knowledge and Belief into the same semantic concept.

## 6.9 Seed

Seed is a core ALAYA concept.

Definition:

> A Seed is a historically formed latent causal disposition of an intelligent system.

中文：

> Seed 是智能系统在历史经验中形成或继承的潜在因果倾向。它具有适用条件、因果指向和作用范围，能够在适当情境中参与系统的认知、判断、决策或行为，并通过后续经验持续演化。

A Seed is not:

- A Memory
- A Knowledge item
- A Skill
- A Policy
- A model parameter
- A simple preference
- An activation counter

Important fields:

- id
- name
- description
- disposition
- applicability
- expected_effect
- origin_type
- source_experience_ids
- source_knowledge_ids
- strength
- confidence
- maturity
- status
- lineage
- created_at
- updated_at

Separate the following dimensions:

- Strength: estimated intensity of the disposition.
- Confidence: confidence in the supporting evidence and causal attribution.
- Maturity: lifecycle stage and validation progress.

Suggested statuses:

- candidate
- validated
- active
- deprecated
- retired

> **Superseded by D29:** This MVP baseline rule is superseded for low-risk L2 Seeds. Under the Runtime L0–L3 policy, a candidate with database-verified trusted provenance may be adopted automatically (`candidate -> validated -> active`) in the proposal transaction; high-impact, weak/unverified-provenance or `require_seed_approval: true` Seeds remain L3 and require human authorization and adoption. See [`GOVERNANCE_REVISION_REPORT.md`](GOVERNANCE_REVISION_REPORT.md) and [`TECHNICAL_DECISIONS.md`](TECHNICAL_DECISIONS.md) D29.

The MVP should support:

1. Candidate creation
2. Human or explicitly authorized adoption
3. Contextual activation
4. Contribution recording
5. Evaluation
6. Refinement or retirement

Do not implement complex Seed composition or a sophisticated causal graph in the MVP.

## 6.10 Goal and Intention

Goal describes a desired outcome.

Intention represents a commitment to pursue a goal under defined conditions.

The MVP may store task goals and derived intentions but does not need autonomous goal generation.

## 6.11 Governance

Governance controls state transitions and permissions.

The following distinctions are mandatory:

- Proposal is not Authorization.
- Authorization is not Execution.
- Execution is not Successful Completion.
- Agent explanation is not Evidence.
- Candidate Seed is not Validated Seed.
- Activation is not Causal Confirmation.

---

# 7. Unified Agent Lifecycle Event Protocol

This protocol is the most important integration boundary in ALAYA.

Claude Code, Codex, and future Agents may expose different lifecycle mechanisms. Their events must be normalized into a common internal representation.

## 7.1 Protocol Requirements

The protocol MUST:

1. Preserve the original event source.
2. Support multiple Agent providers.
3. Support session and task correlation.
4. Preserve raw provider payloads.
5. Support idempotent ingestion.
6. Distinguish occurrence time from observation time.
7. Allow unknown future event types.
8. Support partial or unreliable lifecycle information.
9. Avoid assuming all Agents expose identical events.

## 7.2 Event Structure

Use the following initial Go structure:

```go
type LifecycleEvent struct {
    ID          string          `json:"id"`

    ProtocolVersion string     `json:"protocol_version"`

    Source      EventSource     `json:"source"`

    AgentID     string          `json:"agent_id"`
    SessionID   string          `json:"session_id,omitempty"`
    TaskID      string          `json:"task_id,omitempty"`

    EventType   EventType       `json:"event_type"`

    OccurredAt  time.Time       `json:"occurred_at"`
    ObservedAt  time.Time       `json:"observed_at"`

    Payload     json.RawMessage `json:"payload"`

    Metadata    map[string]string `json:"metadata,omitempty"`

    CorrelationID string        `json:"correlation_id,omitempty"`
    IdempotencyKey string       `json:"idempotency_key,omitempty"`

    RawEvent    json.RawMessage `json:"raw_event,omitempty"`
}
```

Source:

```go
type EventSource struct {
    Provider    string `json:"provider"`
    Adapter     string `json:"adapter"`
    ProviderVersion string `json:"provider_version,omitempty"`
}
```

Event types:

```go
type EventType string

const (
    EventSessionStarted EventType = "session.started"
    EventSessionEnded   EventType = "session.ended"

    EventTaskStarted    EventType = "task.started"
    EventTaskUpdated    EventType = "task.updated"
    EventTaskCompleted  EventType = "task.completed"
    EventTaskFailed     EventType = "task.failed"
    EventTaskAborted    EventType = "task.aborted"

    EventPromptSubmitted EventType = "prompt.submitted"

    EventToolStarted    EventType = "tool.started"
    EventToolCompleted  EventType = "tool.completed"
    EventToolFailed     EventType = "tool.failed"

    EventContextCompacted EventType = "context.compacted"

    EventExperienceSubmitted EventType = "experience.submitted"
)
```

Unknown event types must be accepted and preserved.

Do not reject an event solely because its type is not recognized by the current application version.

## 7.3 Event Reliability

Not every Agent exposes reliable task completion events.

Add source reliability metadata:

```go
type EventReliability string

const (
    ReliabilityAuthoritative EventReliability = "authoritative"
    ReliabilityObserved     EventReliability = "observed"
    ReliabilityInferred     EventReliability = "inferred"
)
```

The adapter must identify the reliability level where possible.

Never silently convert inferred events into authoritative events.

## 7.4 Event Ingestion

Application service:

```go
type EventIngestionService interface {
    Ingest(
        ctx context.Context,
        event LifecycleEvent,
    ) error
}
```

Requirements:

- Validate required fields.
- Generate an ID if missing.
- Normalize timestamps.
- Calculate or use an idempotency key.
- Persist the event.
- Prevent duplicate ingestion.
- Preserve raw payload.
- Return a meaningful error when ingestion fails.

Use database uniqueness constraints for idempotency where possible.

## 7.5 Task Correlation

Task correlation is difficult because different Agents may not expose the same task boundaries.

Use the following priority:

1. Explicit provider task ID.
2. Explicit correlation ID.
3. Existing active task in the same session.
4. Create a new task when necessary.
5. Mark uncertain associations as inferred.

Never silently merge unrelated tasks.

---

# 8. Cognitive Runtime

## 8.1 Task Initialization

When a task starts, ALAYA should construct a contextual projection.

Input:

- Agent identity
- Session identity
- Task description
- Current working context
- Relevant historical records

Output:

- Relevant Memories
- Relevant Knowledge
- Applicable Seeds
- Known constraints
- Uncertainty and provenance information

The runtime must not dump the entire database into the Agent context.

## 8.2 Context Projection

Define:

```go
type CognitiveContext struct {
    TaskID string `json:"task_id"`

    Memories  []MemoryReference  `json:"memories,omitempty"`
    Knowledge []KnowledgeReference `json:"knowledge,omitempty"`
    Seeds     []SeedActivation   `json:"seeds,omitempty"`

    Constraints []string `json:"constraints,omitempty"`

    Uncertainties []string `json:"uncertainties,omitempty"`

    GeneratedAt time.Time `json:"generated_at"`
}
```

Seed activation:

```go
type SeedActivation struct {
    SeedID      string  `json:"seed_id"`
    Relevance   float64 `json:"relevance"`
    Activation  float64 `json:"activation"`
    Rationale   string  `json:"rationale,omitempty"`
}
```

Activation and relevance are not the same concept.

The initial implementation may use transparent rule-based relevance scoring.

Do not introduce complex neural ranking or reinforcement learning in the MVP.

Every projected item must preserve its source reference.

## 8.3 Retrieval

Initial retrieval strategy:

1. Exact identifier and tag matching.
2. SQLite FTS5 full-text search.
3. Metadata and context filtering.
4. Seed applicability filtering.
5. Relevance ranking.
6. Context size limiting.

Vector retrieval is optional and deferred until actual retrieval quality demonstrates a need.

## 8.4 Context Injection

ALAYA should expose a compact, structured result through MCP.

The Agent decides how to incorporate the information into its reasoning.

ALAYA does not control the LLM's internal token-by-token reasoning.

---

# 9. Evolution Runtime

## 9.1 Learning Workflow

The MVP learning workflow:

```text
Task Completed
      │
      ▼
Collect Relevant Events
      │
      ▼
Create Experience Proposal
      │
      ▼
Extract Memory / Knowledge Proposals
      │
      ▼
Evaluate Learning Opportunities
      │
      ▼
Propose Candidate Seed
      │
      ▼
Validate / Review
      │
      ▼
Adopt or Reject
      │
      ▼
Future Contextual Activation
      │
      ▼
Evaluate Behavioral Contribution
```

## 9.2 Proposal and Adoption

LLMs may generate structured proposals.

However, proposal generation must not automatically modify authoritative cognitive state.

Use a common proposal model:

```go
type CognitiveProposal struct {
    ID          string `json:"id"`
    ProposalType string `json:"proposal_type"`

    Payload     json.RawMessage `json:"payload"`

    SourceTaskID string `json:"source_task_id,omitempty"`

    EvidenceRefs []string `json:"evidence_refs,omitempty"`

    Status      ProposalStatus `json:"status"`

    CreatedAt   time.Time `json:"created_at"`
    ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
}
```

Statuses:

- pending
- accepted
- rejected
- superseded

The MVP may support explicit user review through CLI.

The governance revision (D29) implements a Runtime policy with L0–L3 levels:
ordinary L0–L2 changes may be applied automatically in the proposal transaction,
while L3 (high-impact, security-sensitive or explicitly gated) changes require
explicit human authorization. Automatic adoption must never bypass hard
governance constraints.

## 9.3 Seed Evaluation

The MVP must not assume that a Seed is effective merely because:

- It has been activated many times.
- An Agent claims it was useful.
- A task succeeded after activation.
- Its confidence was increased by an LLM.

Record:

- Seed activation
- Context and task
- Agent behavior or strategy where observable
- Task outcome
- Evaluation evidence
- Whether a meaningful comparison is available

Support basic comparison between tasks with and without a Seed when practical.

Causal claims must remain conservative.

---

# 10. Storage Architecture

## 10.1 Database

Use SQLite as the initial persistent store.

Requirements:

- Foreign key enforcement
- WAL mode where appropriate
- Configurable busy timeout
- Transactional writes
- Versioned schema migrations
- Database backup support
- Idempotent event ingestion

Do not store the entire cognitive state as one large JSON document.

Use relational tables for core entities and JSON columns for flexible metadata and payloads.

## 10.2 Initial Tables

The initial schema should include:

```text
agents
sessions
tasks
events
experiences
memories
knowledge
beliefs
seeds
seed_activations
proposals
cognitive_transitions
audit_logs
schema_migrations
```

Not every conceptual entity requires a complex runtime in the MVP.

The `beliefs` table may be deferred if no concrete MVP workflow requires it.

## 10.3 Common Fields

Where appropriate, entities should include:

- id
- created_at
- updated_at
- status
- metadata

Use UTC timestamps.

Use stable IDs, preferably UUIDs.

Use explicit foreign keys for important relationships.

## 10.4 Event Sourcing and Snapshots

The system should preserve important state transitions.

However, do not implement a sophisticated event-sourcing framework in the MVP.

Use:

- Immutable event records
- Explicit cognitive transition records
- Versioned entity state
- Database transactions
- Periodic or explicit snapshots where useful

SQLite remains the authoritative local persistence layer.

Search indexes and other derived data can be rebuilt.

## 10.5 Local Data Layout

Default configuration directory:

```text
~/.alaya/
├── config.yaml
├── alaya.db
├── logs/
├── backups/
└── skills/
```

Allow overriding the data directory through configuration and environment variables.

On Windows, use the appropriate user application data directory rather than assuming a Unix home layout.

Do not store sensitive raw Agent conversations by default.

Provide configurable capture policies and retention controls.

---

# 11. MCP Interface

MCP is the primary cross-Agent interface.

The initial server should expose a small, stable set of tools.

Avoid exposing internal database operations directly.

## 11.1 Initial Tools

### 1. `alaya_get_context`

Description:

Retrieve relevant cognitive context for the current task.

Input:

```json
{
  "agent_id": "string",
  "session_id": "string",
  "task_id": "string",
  "task_description": "string",
  "limit": 10
}
```

Output:

- Relevant memories
- Relevant knowledge
- Applicable Seeds
- Constraints
- Uncertainties
- Provenance

### 2. `alaya_submit_event`

Description:

Submit an Agent lifecycle event.

Input:

```json
{
  "event_type": "task.completed",
  "agent_id": "string",
  "session_id": "string",
  "task_id": "string",
  "payload": {}
}
```

### 3. `alaya_submit_experience`

Description:

Submit an experience proposal derived from a task.

Input:

```json
{
  "task_id": "string",
  "summary": "string",
  "situation": "string",
  "actions": [],
  "outcome": "string",
  "lessons": [],
  "evidence_refs": []
}
```

The application must preserve its proposal or review status.

### 4. `alaya_search_memory`

Description:

Search historical memories.

Input:

```json
{
  "query": "string",
  "limit": 10
}
```

### 5. `alaya_search_knowledge`

Description:

Search structured knowledge.

Input:

```json
{
  "query": "string",
  "limit": 10
}
```

### 6. `alaya_list_seeds`

Description:

List relevant Seeds and their current status.

Input:

```json
{
  "query": "string",
  "status": "active",
  "limit": 10
}
```

### 7. `alaya_propose_learning`

Description:

Submit a learning proposal based on task experience.

Input:

```json
{
  "task_id": "string",
  "summary": "string",
  "proposals": []
}
```

The tool must not automatically adopt proposed cognitive changes.

## 11.2 MCP Design Principles

- Tool descriptions must clearly explain intended use.
- Inputs must be validated.
- Outputs must be structured.
- Errors must be explicit.
- Results must include provenance references.
- Avoid exposing unrestricted database mutation tools.
- Keep MCP tools stable even if internal domain models evolve.

MCP tools are application interfaces, not direct domain entities.

---

# 12. CLI

The CLI provides installation, initialization, inspection, management, and debugging.

Suggested commands:

```bash
alaya version

alaya init

alaya status

alaya serve

alaya doctor

alaya config show

alaya agent list

alaya session list

alaya task list

alaya event list

alaya memory search "query"

alaya knowledge search "query"

alaya seed list

alaya seed inspect <id>

alaya proposal list

alaya proposal approve <id>

alaya proposal reject <id>

alaya backup create

alaya backup restore <file>
```

Command names may be refined during implementation.

The CLI and MCP server must use the same application services.

Do not duplicate business logic in CLI handlers.

## 12.1 Configuration

Example:

```yaml
version: 1

data:
  directory: "~/.alaya"

storage:
  driver: sqlite
  path: "~/.alaya/alaya.db"
  busy_timeout: 5000

runtime:
  max_context_items: 20
  max_context_tokens: 8000

capture:
  events: true
  tool_details: false
  raw_payloads: false
  retention_days: 0

governance:
  require_seed_approval: false
  require_knowledge_review: false

logging:
  level: info
  format: text
```

Configuration must be validated during startup.

Sensitive content capture must be configurable.

A retention value of zero means no automatic deletion, not unlimited capture of content that the user has explicitly excluded.

---

# 13. Agent Integration

## 13.1 Integration Strategy

Use three complementary mechanisms:

- MCP: capability interface.
- Skills: workflow guidance.
- Hooks / lifecycle adapters: automatic event capture.

Do not treat any one mechanism as the entire integration architecture.

## 13.2 Claude Code

Implement a Claude Code adapter.

Responsibilities:

- Register ALAYA MCP server.
- Provide ALAYA Skill.
- Capture supported lifecycle events through Hooks.
- Normalize provider events into LifecycleEvent.
- Preserve raw provider payloads.
- Handle missing or incomplete event information.

The adapter must be tolerant of changes in Claude Code event schemas.

## 13.3 Codex

Implement a Codex adapter.

Responsibilities:

- Register ALAYA MCP server.
- Provide an appropriate Skill package.
- Integrate supported lifecycle hooks where available.
- Normalize events.
- Preserve source metadata.

Do not assume Codex and Claude Code expose identical lifecycle events.

## 13.4 Agent Skill

Create a portable Agent Skill at:

```text
skills/alaya/SKILL.md
```

The Skill should instruct the Agent to:

1. Retrieve ALAYA context before substantial tasks.
2. Consider relevant memories and Seeds.
3. Preserve important context during task execution.
4. Submit meaningful experiences after tasks.
5. Propose learning only when supported by evidence.
6. Never treat a proposal as an adopted cognitive state.
7. Distinguish observed facts from assumptions.
8. Avoid submitting secrets or unnecessary sensitive information.

Hooks should handle automatic lifecycle capture where possible.

Skills provide semantic workflow guidance.

The system must still function at a basic level when a Skill is not explicitly invoked.

---

# 14. Application Interfaces

Define application-level interfaces before implementing concrete adapters.

Suggested interfaces:

```go
type EventRepository interface {
    Save(ctx context.Context, event LifecycleEvent) error
    Get(ctx context.Context, id string) (*LifecycleEvent, error)
    ListByTask(ctx context.Context, taskID string) ([]LifecycleEvent, error)
}

type ExperienceRepository interface {
    Save(ctx context.Context, experience Experience) error
    Get(ctx context.Context, id string) (*Experience, error)
    ListByTask(ctx context.Context, taskID string) ([]Experience, error)
}

type MemoryRepository interface {
    Save(ctx context.Context, memory Memory) error
    Search(ctx context.Context, query string, limit int) ([]Memory, error)
}

type KnowledgeRepository interface {
    Save(ctx context.Context, knowledge Knowledge) error
    Search(ctx context.Context, query string, limit int) ([]Knowledge, error)
}

type SeedRepository interface {
    Save(ctx context.Context, seed Seed) error
    Get(ctx context.Context, id string) (*Seed, error)
    List(ctx context.Context, filter SeedFilter) ([]Seed, error)
}

type ProposalRepository interface {
    Save(ctx context.Context, proposal CognitiveProposal) error
    Get(ctx context.Context, id string) (*CognitiveProposal, error)
    UpdateStatus(ctx context.Context, id string, status ProposalStatus) error
}
```

These are conceptual starting interfaces.

Adjust signatures to match the actual domain design and transaction requirements.

Do not create generic repositories for every entity without a concrete need.

---

# 15. Security, Privacy, and Governance

ALAYA may store information derived from source code, development tasks, and Agent conversations.

Privacy must be considered from the beginning.

Requirements:

1. Local storage by default.
2. No automatic upload to remote services.
3. No secret capture by default.
4. Configurable event capture.
5. Configurable raw payload retention.
6. Explicit user control over memory and knowledge.
7. Traceable provenance.
8. Auditable state transitions.
9. Safe database backup and restore.
10. No unauthorized execution of external actions.

MCP tools should expose only the capabilities needed by the connected Agent.

Seed activation must never override hard constraints, security policies, permissions, or user authorization.

---

# 16. Observability and Reliability

Provide structured logs for:

- Runtime startup and shutdown
- Database initialization
- MCP requests
- Event ingestion
- Duplicate event rejection
- Context retrieval
- Seed activation
- Proposal creation
- Proposal adoption and rejection
- Storage errors
- Recovery operations

Do not log raw sensitive payloads by default.

Reliability requirements:

- Graceful shutdown
- Context cancellation
- Transactional writes
- Idempotent event ingestion
- Database backup
- Database integrity checks
- Recoverable migrations
- Clear error messages

---

# 17. Testing Strategy

## 17.1 Unit Tests

Test:

- Domain validation
- State transitions
- Proposal adoption rules
- Seed lifecycle
- Context ranking
- Event normalization
- Idempotency
- Governance constraints

## 17.2 Integration Tests

Test:

- SQLite persistence
- Migrations
- MCP tool calls
- CLI commands
- Agent adapter event normalization
- Database backup and restore

## 17.3 End-to-End Test

The most important acceptance test:

### Scenario: Learning from a Previous Development Task

**Task A**

An Agent encounters a recurring implementation problem.

ALAYA records relevant lifecycle events.

The Agent submits an experience proposal.

ALAYA creates a memory and knowledge proposal.

A candidate Seed is proposed.

The user reviews and adopts the Seed.

**Task B**

The Agent encounters a related problem in a new session.

ALAYA retrieves relevant memory and activates the Seed.

The resulting context is provided to the Agent.

The Agent uses the context to adjust its approach.

ALAYA records the new experience and evaluation evidence.

**Expected result**

The system demonstrates:

- Cross-session continuity.
- Historical retrieval.
- Seed activation.
- Traceable influence on subsequent tasks.
- Evidence-based evaluation.
- Governed cognitive evolution.

The test must distinguish between merely retrieving a Memory and activating a Seed.

A Seed's activation must be recorded independently from its contribution.

---

# 18. Development Roadmap

Implement incrementally.

Do not generate the entire codebase in one pass.

## Phase 1 — Project Foundation

Deliverables:

- Go project initialization
- Configuration
- Logging
- CLI
- SQLite connection
- Migration framework
- Health and status commands

Acceptance:

- `alaya init` works.
- `alaya status` reports database status.
- Database migrations run correctly.
- Application starts and shuts down cleanly.

## Phase 2 — Core Domain and Lifecycle Protocol

Deliverables:

- Agent
- Session
- Task
- Event
- Unified Lifecycle Event Protocol
- Event ingestion
- Event persistence
- Idempotency

Acceptance:

- Events from different simulated Agents can be normalized.
- Duplicate events are safely handled.
- Original payloads are preserved.
- Task and session relationships are traceable.

## Phase 3 — Cognitive State

Deliverables:

- Experience
- Memory
- Knowledge
- Seed
- Proposal
- Provenance
- State transition history

Acceptance:

- Experiences can reference source events.
- Memories can reference source experiences.
- Knowledge can reference evidence.
- Seed candidates can be created and reviewed.
- Proposal and adoption remain separate.

## Phase 4 — Cognitive Runtime

Deliverables:

- Task context construction
- Memory retrieval
- Knowledge retrieval
- Seed activation
- Context projection
- Context size limits

Acceptance:

- Relevant context can be retrieved for a new task.
- Context includes provenance.
- Seed activation is distinguishable from Memory retrieval.
- Irrelevant records are excluded.

## Phase 5 — MCP Server

Deliverables:

- MCP server
- Initial MCP tools
- Structured inputs and outputs
- Error handling
- Integration tests

Acceptance:

- An external MCP client can retrieve context.
- Events can be submitted.
- Experiences and proposals can be submitted.
- Memory, Knowledge, and Seed can be searched.

## Phase 6 — Agent Integrations

Deliverables:

- Claude Code adapter
- Codex adapter
- Agent Skills
- Supported lifecycle hooks
- Installation documentation

Acceptance:

- Both Agents can connect to ALAYA.
- Both can retrieve context.
- Lifecycle events can be captured.
- Different provider payloads map to the unified protocol.

## Phase 7 — Cognitive Learning Loop

Deliverables:

- Experience evaluation
- Memory and Knowledge proposals
- Seed proposal
- Seed adoption
- Seed activation
- Evaluation records
- End-to-end test

Acceptance:

- The complete Task A → Learning → Task B workflow works.
- State changes are traceable.
- Governance is enforced.
- The system can demonstrate a measurable or observable difference between context conditions.

---

# 19. Explicit Architectural Constraints

The implementation agent MUST observe these constraints.

## 19.1 Do Not Over-Engineer

Do not introduce:

- Microservices
- Distributed event buses
- Complex plugin frameworks
- Independent vector databases
- Generic workflow engines
- Autonomous multi-Agent orchestration
- Complex graph databases
- Unnecessary abstraction layers

## 19.2 Do Not Collapse Domain Semantics

Maintain these distinctions:

| Concept A | Concept B |
|---|---|
| Event | Experience |
| Experience | Memory |
| Memory | Knowledge |
| Knowledge | Belief |
| Seed | Memory |
| Seed | Knowledge |
| Seed | Capability |
| Goal | Intention |
| Intention | Plan |
| Plan | Action |
| Proposal | Authorization |
| Activation | Causal Contribution |

## 19.3 Do Not Let the LLM Own Authoritative State

LLMs may propose:

- Experiences
- Memories
- Knowledge
- Seeds
- Evaluations

ALAYA controls validation, persistence, authorization, and adoption.

## 19.4 Do Not Claim Causality Without Evidence

A successful task following Seed activation does not prove that the Seed caused the success.

Record uncertainty and evidence.

Use controlled comparisons where practical.

## 19.5 Do Not Make Agent-Specific Logic Part of Core

Agent-specific event parsing, configuration, and lifecycle behavior belong in adapters.

The Core must remain provider-independent.

---

# 20. Definition of Done

The MVP is considered complete when all the following conditions are satisfied:

- [ ] ALAYA can be installed and initialized locally.
- [ ] ALAYA runs as a local Go application.
- [ ] SQLite stores persistent cognitive state.
- [ ] Claude Code can connect through MCP.
- [ ] Codex can connect through MCP.
- [ ] Agent Skills are available.
- [ ] Lifecycle events are normalized.
- [ ] Sessions and tasks can be correlated.
- [ ] Events are persisted idempotently.
- [ ] Experiences can be created with provenance.
- [ ] Memories can be searched.
- [ ] Knowledge can be searched.
- [ ] Candidate Seeds can be proposed.
- [ ] Seeds require governed adoption.
- [ ] Relevant Seeds can be activated for subsequent tasks.
- [ ] Cognitive context is projected to Agents.
- [ ] Task outcomes can be evaluated.
- [ ] Important state transitions are auditable.
- [ ] Backup and recovery work.
- [ ] The Task A → Learning → Task B end-to-end scenario passes.

---

# 21. Instructions to the Implementation Agent

You are implementing ALAYA, an evolving cognitive architecture for AI Agents.

Treat this document as the initial product and technical specification.

Your responsibilities:

1. Read and understand the entire specification before coding.
2. Identify ambiguities and technical risks.
3. Propose a concise implementation plan.
4. Start with Phase 1 and proceed incrementally.
5. Keep the project buildable and testable at every phase.
6. Write tests for domain rules and state transitions.
7. Document important architectural decisions.
8. Do not expand the MVP scope without explicit approval.
9. Do not silently change core domain semantics.
10. Prefer simple, reliable implementations over speculative abstractions.

Before implementing a major architectural change, explain:

- What problem it solves.
- Why the existing design is insufficient.
- What alternatives were considered.
- What additional complexity it introduces.

If a requirement cannot be implemented because a particular Agent does not expose the necessary lifecycle information, document the limitation and provide the best available adapter behavior.

Do not pretend that different Agent integrations have identical capabilities.

## First Task

Begin with the following:

1. Review this specification.
2. Produce a short technical implementation plan.
3. Verify the current Go MCP SDK options and SQLite driver choices.
4. Define the initial domain package boundaries.
5. Implement Phase 1.
6. Provide build instructions, tests, and a working CLI demonstration.

Do not implement all phases at once.

**The primary objective is to build a small but real ALAYA system that demonstrates cognitive continuity and governed learning, not a large framework that merely models these concepts.**
