package mcp

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// jsonObject is a JSON object whose numbers are decoded as json.Number
// instead of float64, so large integers in event and proposal payloads keep
// their exact digits across the MCP round trip.
type jsonObject map[string]any

// UnmarshalJSON decodes the object with UseNumber. The SDK's schema
// validation decodes numbers with UseNumber as well, but its typed unmarshal
// into the handler input struct does not, hence this custom type.
func (o *jsonObject) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return err
	}
	*o = m
	return nil
}

// getContextInput mirrors spec §11.1 alaya_get_context. WorkingContext is an
// optional additive extension mirroring cognitive.ContextRequest.
type getContextInput struct {
	AgentID         string `json:"agent_id,omitempty" jsonschema:"optional id of the requesting agent"`
	SessionID       string `json:"session_id,omitempty" jsonschema:"optional session id"`
	TaskID          string `json:"task_id,omitempty" jsonschema:"optional task id; omit to allocate a UUIDv4 for a new task, then reuse the returned task_id within that task"`
	TaskDescription string `json:"task_description" jsonschema:"description of the task used to retrieve relevant Memories, Knowledge and Seeds"`
	WorkingContext  string `json:"working_context,omitempty" jsonschema:"optional current working context used for retrieval"`
	Limit           int    `json:"limit,omitempty" jsonschema:"maximum items per section (Memories, Knowledge, Seeds); default 5/5/3, max 50"`
}

// submitEventInput mirrors spec §11.1 alaya_submit_event with additive
// optional fields for idempotent retries and explicit timestamps.
type submitEventInput struct {
	EventType      string            `json:"event_type" jsonschema:"lifecycle event type, for example task.started or task.completed"`
	AgentID        string            `json:"agent_id" jsonschema:"agent submitting the event"`
	SessionID      string            `json:"session_id,omitempty" jsonschema:"optional session id"`
	TaskID         string            `json:"task_id,omitempty" jsonschema:"optional task id"`
	Payload        jsonObject        `json:"payload,omitempty" jsonschema:"event payload object; defaults to {}"`
	OccurredAt     string            `json:"occurred_at,omitempty" jsonschema:"when the event happened in RFC3339 format; defaults to the current time"`
	CorrelationID  string            `json:"correlation_id,omitempty" jsonschema:"optional correlation id"`
	IdempotencyKey string            `json:"idempotency_key,omitempty" jsonschema:"optional idempotency key; retries with the same key return the stored event"`
	Metadata       map[string]string `json:"metadata,omitempty" jsonschema:"optional string metadata"`
}

// submitExperienceInput mirrors spec §11.1 alaya_submit_experience.
// SourceEventIDs and Confidence are additive extensions. SourceEventIDs is
// required and must contain Event IDs, never Task IDs or evidence_refs.
type submitExperienceInput struct {
	TaskID         string            `json:"task_id" jsonschema:"task the experience is derived from"`
	Summary        string            `json:"summary" jsonschema:"short summary of what happened"`
	Situation      string            `json:"situation,omitempty" jsonschema:"optional situation description"`
	Actions        []string          `json:"actions,omitempty" jsonschema:"optional actions taken"`
	Outcome        string            `json:"outcome,omitempty" jsonschema:"optional outcome description"`
	Lessons        []string          `json:"lessons,omitempty" jsonschema:"optional lessons learned"`
	EvidenceRefs   []string          `json:"evidence_refs,omitempty" jsonschema:"optional free-form evidence references; never converted into source_event_ids"`
	SourceEventIDs []string          `json:"source_event_ids" jsonschema:"required non-empty list of Event IDs returned by alaya_submit_event; Task IDs and evidence_refs are not accepted"`
	Confidence     *float64          `json:"confidence,omitempty" jsonschema:"optional confidence between 0 and 1; default 0.5"`
	Metadata       map[string]string `json:"metadata,omitempty" jsonschema:"optional string metadata"`
}

// searchMemoryInput / searchKnowledgeInput mirror spec §11.1.
type searchMemoryInput struct {
	Query string `json:"query" jsonschema:"full-text query; all terms must match"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of results; default 10, max 100"`
}

type searchKnowledgeInput struct {
	Query string `json:"query" jsonschema:"full-text query; all terms must match"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of results; default 10, max 100"`
}

// listSeedsInput mirrors spec §11.1 alaya_list_seeds.
type listSeedsInput struct {
	Query  string `json:"query,omitempty" jsonschema:"optional text query; all terms must match a Seed field"`
	Status string `json:"status,omitempty" jsonschema:"optional status filter: candidate, validated, active, deprecated or retired"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum number of Seeds; default 10, max 100"`
}

// learningProposalInput is one typed proposal inside alaya_propose_learning.
// Payload is optional at the schema level so the handler can report a
// consistent "payload is required" error for omitted or empty payloads.
type learningProposalInput struct {
	Type    string     `json:"type" jsonschema:"proposal type: memory, knowledge, seed or evaluation"`
	Payload jsonObject `json:"payload,omitempty" jsonschema:"proposal payload matching the typed proposal schema"`
}

// proposeLearningInput mirrors spec §11.1 alaya_propose_learning.
type proposeLearningInput struct {
	TaskID    string                  `json:"task_id" jsonschema:"task the learning is derived from"`
	Summary   string                  `json:"summary,omitempty" jsonschema:"optional summary of the learning"`
	Proposals []learningProposalInput `json:"proposals" jsonschema:"one or more proposals to submit; Runtime policy may auto-apply L0-L2, while L3 or deferred proposals remain pending"`
}

// eventView is the MCP-facing representation of an ingested lifecycle event.
// Provider raw payloads are intentionally omitted.
type eventView struct {
	ID              string            `json:"id"`
	ProtocolVersion string            `json:"protocol_version"`
	Source          event.EventSource `json:"source"`
	AgentID         string            `json:"agent_id"`
	SessionID       string            `json:"session_id,omitempty"`
	TaskID          string            `json:"task_id,omitempty"`
	EventType       string            `json:"event_type"`
	OccurredAt      time.Time         `json:"occurred_at"`
	ObservedAt      time.Time         `json:"observed_at"`
	Payload         any               `json:"payload,omitempty"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	CorrelationID   string            `json:"correlation_id,omitempty"`
	IdempotencyKey  string            `json:"idempotency_key,omitempty"`
	Reliability     string            `json:"reliability"`
}

type correlationView struct {
	TaskID      string `json:"task_id,omitempty"`
	Basis       string `json:"basis"`
	Inferred    bool   `json:"inferred"`
	CreatedTask bool   `json:"created_task"`
}

// submitEventOutput is returned by alaya_submit_event.
type submitEventOutput struct {
	Duplicate   bool            `json:"duplicate"`
	Event       eventView       `json:"event"`
	Correlation correlationView `json:"correlation"`
}

// proposalView is the stable MCP representation of a created proposal; its
// status is accepted when Runtime policy applied it, otherwise pending. Its ID
// is reused as the created entity ID when the proposal is applied or approved.
type proposalView struct {
	ID              string    `json:"id"`
	ProposalType    string    `json:"proposal_type"`
	Status          string    `json:"status"`
	DecisionStatus  string    `json:"decision_status,omitempty"`
	DecisionReason  string    `json:"decision_reason,omitempty"`
	GovernanceLevel string    `json:"governance_level,omitempty"`
	SourceTaskID    string    `json:"source_task_id,omitempty"`
	EvidenceRefs    []string  `json:"evidence_refs,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// proposeLearningOutput is returned by alaya_propose_learning. Status is
// "accepted" when every proposal was applied, "pending" when none was, or
// "mixed" for a combination.
type proposeLearningOutput struct {
	TaskID    string         `json:"task_id"`
	Summary   string         `json:"summary,omitempty"`
	Count     int            `json:"count"`
	Status    string         `json:"status"`
	Proposals []proposalView `json:"proposals"`
}

type memoryHitView struct {
	Relevance float64       `json:"relevance"`
	Memory    memory.Memory `json:"memory"`
}

type searchMemoryOutput struct {
	Query   string          `json:"query"`
	Count   int             `json:"count"`
	Results []memoryHitView `json:"results"`
}

type knowledgeHitView struct {
	Relevance float64             `json:"relevance"`
	Knowledge knowledge.Knowledge `json:"knowledge"`
}

type searchKnowledgeOutput struct {
	Query   string             `json:"query"`
	Count   int                `json:"count"`
	Results []knowledgeHitView `json:"results"`
}

type listSeedsOutput struct {
	Count int         `json:"count"`
	Seeds []seed.Seed `json:"seeds"`
}
