// Package mcp exposes the ALAYA cognitive services as a Model Context
// Protocol server. Handlers are thin adapters: they validate and translate
// inputs, call the shared application services and shape structured outputs.
//
// The package never touches SQLite directly and exposes no human review,
// approval or Seed adoption tool. All writes go through the shared application
// services, which apply Runtime governance policy and transactions.
package mcp

import (
	"errors"
	"log/slog"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
)

// Tool names exposed by the ALAYA MCP server.
const (
	ToolGetContext       = "alaya_get_context"
	ToolSubmitEvent      = "alaya_submit_event"
	ToolSubmitExperience = "alaya_submit_experience"
	ToolSearchMemory     = "alaya_search_memory"
	ToolSearchKnowledge  = "alaya_search_knowledge"
	ToolListSeeds        = "alaya_list_seeds"
	ToolProposeLearning  = "alaya_propose_learning"
)

// ToolNames lists every tool registered by NewServer in registration order.
var ToolNames = []string{
	ToolGetContext,
	ToolSubmitEvent,
	ToolSubmitExperience,
	ToolSearchMemory,
	ToolSearchKnowledge,
	ToolListSeeds,
	ToolProposeLearning,
}

// Deps carries the application services and metadata used by the MCP server.
type Deps struct {
	Cognitive      *cognitive.Service
	Ingestion      *lifecycle.IngestionService
	Logger         *slog.Logger
	Version        string
	SourceProvider string
}

// NewServer builds the MCP server and registers the seven ALAYA tools. It
// performs no database access; the services are used only when tools run.
func NewServer(deps Deps) (*sdk.Server, error) {
	if deps.Cognitive == nil {
		return nil, errors.New("mcp: cognitive service is required")
	}
	if deps.Ingestion == nil {
		return nil, errors.New("mcp: event ingestion service is required")
	}
	version := deps.Version
	if version == "" {
		version = "dev"
	}
	sourceProvider := strings.TrimSpace(deps.SourceProvider)
	if sourceProvider == "" {
		sourceProvider = defaultEventSourceProvider
	}
	server := sdk.NewServer(&sdk.Implementation{
		Name:    "alaya",
		Title:   "ALAYA cognitive layer",
		Version: version,
	}, &sdk.ServerOptions{
		Instructions: "ALAYA is a local cognitive layer for AI agents. " +
			"Submit lifecycle events with alaya_submit_event, retrieve task context with alaya_get_context, " +
			"search memories, knowledge and Seeds with the search tools, and submit experiences or learning " +
			"proposals. Runtime governance policy may apply ordinary L0-L2 proposals in the same transaction; " +
			"L3 or deferred proposals remain pending for explicit human review. No MCP tool approves, rejects, " +
			"adopts or retires cognitive state. Keep Task, Session, Event, Experience and Proposal IDs distinct; " +
			"alaya_get_context allocates a UUIDv4 when task_id is omitted; save the returned task_id and reuse it " +
			"for later calls in the same task (passing the returned ID is required for continuity; each omitted call " +
			"allocates a new task ID). " +
			"source_event_ids require Event IDs returned by alaya_submit_event, and Memory source_experience_ids " +
			"require Experience IDs returned by an accepted alaya_submit_experience.",
		Logger: deps.Logger,
	})
	h := &handlers{
		cognitive:      deps.Cognitive,
		ingestion:      deps.Ingestion,
		version:        version,
		sourceProvider: sourceProvider,
		now:            time.Now,
	}
	registerTools(server, h)
	return server, nil
}

func registerTools(server *sdk.Server, h *handlers) {
	readOnly := &sdk.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  true,
		OpenWorldHint:   boolPtr(false),
	}
	additive := &sdk.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: boolPtr(false),
		IdempotentHint:  false,
		OpenWorldHint:   boolPtr(false),
	}

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolGetContext,
		Description: "Retrieve relevant cognitive context for a task: matching Memories, Knowledge and " +
			"applicable active Seeds with relevance, provenance and uncertainties. Also records one Seed " +
			"activation row per projected Seed. Describe the task in task_description. task_id is optional: " +
			"omit it to allocate a UUIDv4 for a new task, then reuse the returned task_id for later calls in " +
			"the same task; omitting it again allocates a different task. Per-section limits " +
			"default to 5/5/3; runtime.max_context_items and runtime.max_context_tokens configure the total " +
			"item cap and projected text budget.",
		Annotations: additive,
	}, h.getContext)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolSubmitEvent,
		Description: "Submit an Agent lifecycle event (for example task.started, task.completed, tool.failed). " +
			"Returns the stored normalized event, whether it was a duplicate and how it was correlated to a " +
			"session/task. Pass idempotency_key to make retries safe. Events submitted this way carry source " +
			"provider configured for the server (default \"mcp\"; use alaya serve --provider claude-code or " +
			"--provider codex to align with hook-captured agent identities) and reliability \"observed\". " +
			"The returned event.id is the Event ID used in source_event_ids; task_id is a Task ID, not an Event ID.",
		Annotations: additive,
	}, h.submitEvent)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolSubmitExperience,
		Description: "Submit an interpreted Experience for a task as a cognitive proposal. Runtime governance " +
			"policy normally applies an L0 Experience automatically; the returned status reports accepted or " +
			"pending (deferred validation) with decision_status and decision_reason. This tool never directly " +
			"approves or adopts proposals. source_event_ids is required and must contain Event IDs returned by " +
			"alaya_submit_event; evidence_refs is free-form and is never converted into Event IDs. This tool does " +
			"not accept agent_id (agent_id belongs to alaya_submit_event). When accepted, the returned proposal id " +
			"is also the created Experience ID used in Memory source_experience_ids.",
		Annotations: additive,
	}, h.submitExperience)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolSearchMemory,
		Description: "Search historical Memories by full-text query (all terms must match). Returns ranked " +
			"results with relevance and provenance. Default status is active; default limit is 10.",
		Annotations: readOnly,
	}, h.searchMemory)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolSearchKnowledge,
		Description: "Search structured Knowledge by full-text query (all terms must match). Returns ranked " +
			"results with relevance and provenance. Default statuses are supported and validated (validated " +
			"only when governance.require_knowledge_review is enabled); default limit is 10.",
		Annotations: readOnly,
	}, h.searchKnowledge)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolListSeeds,
		Description: "List Seeds and their current status. Optional query matches Seed name, description, " +
			"disposition, applicability and expected effect (all terms must match); optional status filters " +
			"candidate, validated, active, deprecated or retired.",
		Annotations: readOnly,
	}, h.listSeeds)

	sdk.AddTool(server, &sdk.Tool{
		Name: ToolProposeLearning,
		Description: "Submit learning proposals (Memory, Knowledge, Seed or Evaluation) derived from a " +
			"task in one transaction. Runtime governance policy applies authorized L0-L2 proposals in that " +
			"transaction; L3 or missing-reference proposals stay pending for human review. The returned status " +
			"is accepted, pending or mixed; each proposal also reports decision_status, decision_reason and " +
			"governance_level. Memory source_experience_ids require Experience IDs, Knowledge source_memory_ids " +
			"require Memory IDs, and evidence_refs is free-form. When accepted (or later approved), the proposal " +
			"id is also the created entity id and can be reused as a provenance reference. No approval or adoption " +
			"tool is exposed.",
		Annotations: additive,
	}, h.proposeLearning)
}

func boolPtr(v bool) *bool { return &v }
