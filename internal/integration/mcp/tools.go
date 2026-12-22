package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

const (
	// defaultEventSourceProvider and eventSourceAdapter identify events
	// submitted through the generic MCP tool. Deployments can set
	// SourceProvider to claude-code or codex so MCP and hook events share the
	// same agent identity provider.
	defaultEventSourceProvider = "mcp"
	eventSourceAdapter         = "alaya-mcp"

	// actorMCP attributes proposal transitions and audit entries created by
	// MCP tools.
	actorMCP = "mcp"

	// experienceDefaultConfidence is used when alaya_submit_experience omits
	// confidence, so a spec-shaped call records a neutral score instead of 0.
	experienceDefaultConfidence = 0.5

	toolDefaultLimit = 10
	toolMaxLimit     = 100
)

// supportedLearningTypes maps alaya_propose_learning types to proposal types.
var supportedLearningTypes = map[string]governance.ProposalType{
	"memory":     governance.ProposalMemory,
	"knowledge":  governance.ProposalKnowledge,
	"seed":       governance.ProposalSeed,
	"evaluation": governance.ProposalEvaluation,
}

type handlers struct {
	cognitive      *cognitive.Service
	ingestion      *lifecycle.IngestionService
	version        string
	sourceProvider string
	now            func() time.Time
}

func (h *handlers) getContext(ctx context.Context, _ *sdk.CallToolRequest, in getContextInput) (*sdk.CallToolResult, cogcontext.CognitiveContext, error) {
	out, err := h.cognitive.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          in.TaskID,
		TaskDescription: in.TaskDescription,
		WorkingContext:  in.WorkingContext,
		AgentID:         in.AgentID,
		SessionID:       in.SessionID,
		MemoryLimit:     in.Limit,
		KnowledgeLimit:  in.Limit,
		SeedLimit:       in.Limit,
	})
	if err != nil {
		return nil, cogcontext.CognitiveContext{}, err
	}
	return nil, out, nil
}

func (h *handlers) submitEvent(ctx context.Context, _ *sdk.CallToolRequest, in submitEventInput) (*sdk.CallToolResult, submitEventOutput, error) {
	now := h.now().UTC()
	occurredAt := now
	if raw := strings.TrimSpace(in.OccurredAt); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return nil, submitEventOutput{}, fmt.Errorf("occurred_at must be RFC3339: %v", err)
		}
		occurredAt = parsed
	}
	payload := json.RawMessage("{}")
	if len(in.Payload) > 0 {
		encoded, err := json.Marshal(in.Payload)
		if err != nil {
			return nil, submitEventOutput{}, fmt.Errorf("payload must be a JSON object: %w", err)
		}
		payload = encoded
	}
	result, err := h.ingestion.Ingest(ctx, event.LifecycleEvent{
		Source: event.EventSource{
			Provider:        h.sourceProvider,
			Adapter:         eventSourceAdapter,
			ProviderVersion: h.version,
		},
		AgentID:        in.AgentID,
		SessionID:      in.SessionID,
		TaskID:         in.TaskID,
		EventType:      event.EventType(in.EventType),
		OccurredAt:     occurredAt,
		ObservedAt:     now,
		Payload:        payload,
		Metadata:       in.Metadata,
		CorrelationID:  in.CorrelationID,
		IdempotencyKey: in.IdempotencyKey,
		Reliability:    event.ReliabilityObserved,
	})
	if err != nil {
		return nil, submitEventOutput{}, err
	}
	return nil, submitEventOutput{
		Duplicate: result.Duplicate,
		Event:     eventToView(result.Event),
		Correlation: correlationView{
			TaskID:      result.Correlation.TaskID,
			Basis:       string(result.Correlation.Basis),
			Inferred:    result.Correlation.Inferred,
			CreatedTask: result.Correlation.CreatedTask,
		},
	}, nil
}

func (h *handlers) submitExperience(ctx context.Context, _ *sdk.CallToolRequest, in submitExperienceInput) (*sdk.CallToolResult, proposalView, error) {
	taskID := strings.TrimSpace(in.TaskID)
	evidence := append([]string(nil), in.EvidenceRefs...)
	sourceEvents := append([]string(nil), in.SourceEventIDs...)
	if !containsNonEmpty(sourceEvents) {
		return nil, proposalView{}, errors.New("source_event_ids must contain at least one Event ID returned by alaya_submit_event; evidence_refs are free-form and are not converted to Event IDs, and Task IDs are not Event IDs")
	}
	confidence := experienceDefaultConfidence
	if in.Confidence != nil {
		confidence = *in.Confidence
	}
	payload, err := json.Marshal(struct {
		TaskID         string            `json:"task_id"`
		Summary        string            `json:"summary"`
		Situation      string            `json:"situation,omitempty"`
		Actions        []string          `json:"actions,omitempty"`
		Outcome        string            `json:"outcome,omitempty"`
		Lessons        []string          `json:"lessons,omitempty"`
		EvidenceRefs   []string          `json:"evidence_refs,omitempty"`
		SourceEventIDs []string          `json:"source_event_ids"`
		Confidence     float64           `json:"confidence"`
		Metadata       map[string]string `json:"metadata,omitempty"`
	}{
		TaskID:         taskID,
		Summary:        in.Summary,
		Situation:      in.Situation,
		Actions:        in.Actions,
		Outcome:        in.Outcome,
		Lessons:        in.Lessons,
		EvidenceRefs:   evidence,
		SourceEventIDs: sourceEvents,
		Confidence:     confidence,
		Metadata:       in.Metadata,
	})
	if err != nil {
		return nil, proposalView{}, fmt.Errorf("encode experience payload: %w", err)
	}
	proposal, err := h.cognitive.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalExperience,
		Payload:      payload,
		SourceTaskID: taskID,
		EvidenceRefs: evidence,
		Actor:        actorMCP,
		Metadata:     proposalMetadata(""),
	})
	if err != nil {
		return nil, proposalView{}, err
	}
	return nil, toProposalView(proposal), nil
}

func (h *handlers) searchMemory(ctx context.Context, _ *sdk.CallToolRequest, in searchMemoryInput) (*sdk.CallToolResult, searchMemoryOutput, error) {
	hits, err := h.cognitive.SearchMemories(ctx, cognitive.MemorySearchFilter{
		Query: in.Query,
		Limit: in.Limit,
	})
	if err != nil {
		return nil, searchMemoryOutput{}, err
	}
	out := searchMemoryOutput{
		Query:   strings.TrimSpace(in.Query),
		Count:   len(hits),
		Results: make([]memoryHitView, 0, len(hits)),
	}
	for _, hit := range hits {
		out.Results = append(out.Results, memoryHitView{Relevance: hit.Relevance, Memory: hit.Memory})
	}
	return nil, out, nil
}

func (h *handlers) searchKnowledge(ctx context.Context, _ *sdk.CallToolRequest, in searchKnowledgeInput) (*sdk.CallToolResult, searchKnowledgeOutput, error) {
	hits, err := h.cognitive.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{
		Query: in.Query,
		Limit: in.Limit,
	})
	if err != nil {
		return nil, searchKnowledgeOutput{}, err
	}
	out := searchKnowledgeOutput{
		Query:   strings.TrimSpace(in.Query),
		Count:   len(hits),
		Results: make([]knowledgeHitView, 0, len(hits)),
	}
	for _, hit := range hits {
		out.Results = append(out.Results, knowledgeHitView{Relevance: hit.Relevance, Knowledge: hit.Knowledge})
	}
	return nil, out, nil
}

func (h *handlers) listSeeds(ctx context.Context, _ *sdk.CallToolRequest, in listSeedsInput) (*sdk.CallToolResult, listSeedsOutput, error) {
	items, err := h.cognitive.ListSeeds(ctx, cognitive.SeedFilter{
		Status: seed.Status(strings.TrimSpace(in.Status)),
		Query:  in.Query,
		Limit:  normalizeToolLimit(in.Limit),
	})
	if err != nil {
		return nil, listSeedsOutput{}, err
	}
	if items == nil {
		items = []seed.Seed{}
	}
	return nil, listSeedsOutput{Count: len(items), Seeds: items}, nil
}

func (h *handlers) proposeLearning(ctx context.Context, _ *sdk.CallToolRequest, in proposeLearningInput) (*sdk.CallToolResult, proposeLearningOutput, error) {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return nil, proposeLearningOutput{}, errors.New("task_id is required")
	}
	if len(in.Proposals) == 0 {
		return nil, proposeLearningOutput{}, errors.New("proposals must contain at least one item")
	}
	inputs := make([]cognitive.CreateProposalInput, 0, len(in.Proposals))
	for i, item := range in.Proposals {
		kind := strings.ToLower(strings.TrimSpace(item.Type))
		proposalType, ok := supportedLearningTypes[kind]
		if !ok {
			return nil, proposeLearningOutput{}, fmt.Errorf("proposals[%d]: unsupported proposal type %q (supported: memory, knowledge, seed, evaluation)", i, item.Type)
		}
		if len(item.Payload) == 0 {
			return nil, proposeLearningOutput{}, fmt.Errorf("proposals[%d].payload is required", i)
		}
		raw, err := json.Marshal(item.Payload)
		if err != nil {
			return nil, proposeLearningOutput{}, fmt.Errorf("proposals[%d].payload must be a JSON object: %v", i, err)
		}
		inputs = append(inputs, cognitive.CreateProposalInput{
			Type:         proposalType,
			Payload:      raw,
			SourceTaskID: taskID,
			Actor:        actorMCP,
			Metadata:     proposalMetadata(in.Summary),
		})
	}
	created, err := h.cognitive.CreateProposals(ctx, inputs)
	if err != nil {
		return nil, proposeLearningOutput{}, err
	}
	out := proposeLearningOutput{
		TaskID:    taskID,
		Summary:   strings.TrimSpace(in.Summary),
		Count:     len(created),
		Status:    aggregateProposalStatus(created),
		Proposals: make([]proposalView, 0, len(created)),
	}
	for _, p := range created {
		out.Proposals = append(out.Proposals, toProposalView(p))
	}
	return nil, out, nil
}

// aggregateProposalStatus summarizes the outcome of a proposal batch: all
// accepted, all pending (human review or deferred validation), or mixed.
func aggregateProposalStatus(proposals []governance.CognitiveProposal) string {
	accepted, pending := 0, 0
	for _, p := range proposals {
		switch p.Status {
		case governance.ProposalAccepted:
			accepted++
		case governance.ProposalPending:
			pending++
		}
	}
	switch {
	case pending == 0:
		return string(governance.ProposalAccepted)
	case accepted == 0:
		return string(governance.ProposalPending)
	default:
		return "mixed"
	}
}

// proposalMetadata builds the proposal metadata attached by MCP tools.
func proposalMetadata(summary string) map[string]string {
	metadata := map[string]string{"submitted_via": "mcp"}
	if s := strings.TrimSpace(summary); s != "" {
		metadata["summary"] = s
	}
	return metadata
}

func toProposalView(p governance.CognitiveProposal) proposalView {
	return proposalView{
		ID:              p.ID,
		ProposalType:    string(p.ProposalType),
		Status:          string(p.Status),
		DecisionStatus:  p.Metadata["decision_status"],
		DecisionReason:  p.Metadata["decision_reason"],
		GovernanceLevel: p.Metadata["governance_level"],
		SourceTaskID:    p.SourceTaskID,
		EvidenceRefs:    append([]string(nil), p.EvidenceRefs...),
		CreatedAt:       p.CreatedAt.UTC(),
	}
}

func containsNonEmpty(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func eventToView(e event.LifecycleEvent) eventView {
	view := eventView{
		ID:              e.ID,
		ProtocolVersion: e.ProtocolVersion,
		Source:          e.Source,
		AgentID:         e.AgentID,
		SessionID:       e.SessionID,
		TaskID:          e.TaskID,
		EventType:       string(e.EventType),
		OccurredAt:      e.OccurredAt.UTC(),
		ObservedAt:      e.ObservedAt.UTC(),
		CorrelationID:   e.CorrelationID,
		IdempotencyKey:  e.IdempotencyKey,
		Reliability:     string(e.Reliability),
	}
	if len(e.Payload) > 0 {
		dec := json.NewDecoder(bytes.NewReader(e.Payload))
		dec.UseNumber()
		var payload any
		if err := dec.Decode(&payload); err == nil {
			view.Payload = payload
		}
	}
	if len(e.Metadata) > 0 {
		metadata := make(map[string]string, len(e.Metadata))
		for k, v := range e.Metadata {
			metadata[k] = v
		}
		view.Metadata = metadata
	}
	return view
}

func normalizeToolLimit(limit int) int {
	switch {
	case limit <= 0:
		return toolDefaultLimit
	case limit > toolMaxLimit:
		return toolMaxLimit
	default:
		return limit
	}
}
