package mcp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
	mcpserver "github.com/alaya-agi/alaya/internal/integration/mcp"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/alaya-agi/alaya/migrations"
	"github.com/google/uuid"
)

type testEnv struct {
	t      *testing.T
	ctx    context.Context
	db     *sql.DB
	cog    *cognitive.Service
	ingest *lifecycle.IngestionService
	client *sdk.ClientSession
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWithProvider(t, "")
}

func newTestEnvWithProvider(t *testing.T, sourceProvider string) *testEnv {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "alaya.db")
	db, err := sqlite.Open(ctx, sqlite.Options{Path: dbPath, BusyTimeout: 5 * time.Second, Create: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := sqlite.Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	cog := cognitive.NewService(sqlite.NewCognitiveStore(db), nil)
	ingestion := lifecycle.NewIngestionService(sqlite.NewLifecycleStore(db), nil, lifecycle.IngestionOptions{})
	server, err := mcpserver.NewServer(mcpserver.Deps{
		Cognitive:      cog,
		Ingestion:      ingestion,
		Version:        "test",
		SourceProvider: sourceProvider,
	})
	if err != nil {
		t.Fatalf("new mcp server: %v", err)
	}
	serverTransport, clientTransport := sdk.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := sdk.NewClient(&sdk.Implementation{Name: "alaya-test-client", Version: "0.1.0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { _ = clientSession.Close() })
	return &testEnv{t: t, ctx: ctx, db: db, cog: cog, ingest: ingestion, client: clientSession}
}

func (e *testEnv) call(name string, args map[string]any) *sdk.CallToolResult {
	e.t.Helper()
	res, err := e.client.CallTool(e.ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		e.t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

func (e *testEnv) callOK(name string, args map[string]any, out any) {
	e.t.Helper()
	res := e.call(name, args)
	if res.IsError {
		e.t.Fatalf("%s returned tool error: %s", name, resultText(res))
	}
	if out != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			e.t.Fatalf("marshal %s structured content: %v", name, err)
		}
		if err := json.Unmarshal(raw, out); err != nil {
			e.t.Fatalf("decode %s output: %v (raw=%s)", name, err, raw)
		}
	}
}

func (e *testEnv) callErr(name string, args map[string]any) string {
	e.t.Helper()
	res := e.call(name, args)
	if !res.IsError {
		e.t.Fatalf("%s unexpectedly succeeded: %s", name, resultText(res))
	}
	return resultText(res)
}

func resultText(res *sdk.CallToolResult) string {
	var parts []string
	for _, content := range res.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (e *testEnv) count(table string) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		e.t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func (e *testEnv) ingestEvent(agentID, sessionID, taskID string, eventType event.EventType, payload string, occurred time.Time) lifecycle.IngestResult {
	e.t.Helper()
	if payload == "" {
		payload = "{}"
	}
	res, err := e.ingest.Ingest(e.ctx, event.LifecycleEvent{
		Source:     event.EventSource{Provider: "test", Adapter: "test-adapter"},
		AgentID:    agentID,
		SessionID:  sessionID,
		TaskID:     taskID,
		EventType:  eventType,
		OccurredAt: occurred,
		Payload:    json.RawMessage(payload),
	})
	if err != nil {
		e.t.Fatalf("ingest %s: %v", eventType, err)
	}
	return res
}

func (e *testEnv) approveProposal(typ governance.ProposalType, payload map[string]any, sourceTaskID string) string {
	e.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		e.t.Fatalf("marshal payload: %v", err)
	}
	p, err := e.cog.CreateProposal(e.ctx, cognitive.CreateProposalInput{
		Type: typ, Payload: raw, SourceTaskID: sourceTaskID, Actor: "test",
	})
	if err != nil {
		e.t.Fatalf("create %s proposal: %v", typ, err)
	}
	res, err := e.cog.ApproveProposal(e.ctx, p.ID, cognitive.ReviewOptions{Actor: "test"})
	if err != nil {
		if !errors.Is(err, governance.ErrNotPending) {
			e.t.Fatalf("approve %s proposal: %v", typ, err)
		}
		return e.entityForProposal(p.ID)
	}
	return res.EntityID
}

func (e *testEnv) entityForProposal(proposalID string) string {
	e.t.Helper()
	var entityID string
	err := e.db.QueryRowContext(e.ctx, `
		SELECT entity_id
		FROM cognitive_transitions
		WHERE metadata LIKE ? AND from_status = '' AND to_status != 'pending'
		ORDER BY created_at, id
		LIMIT 1`, `%"proposal_id":"`+proposalID+`"%`).Scan(&entityID)
	if err != nil {
		e.t.Fatalf("find entity for proposal %s: %v", proposalID, err)
	}
	return entityID
}

// Tool output mirrors (MCP-facing JSON shapes).

type eventOut struct {
	Duplicate bool `json:"duplicate"`
	Event     struct {
		ID              string            `json:"id"`
		ProtocolVersion string            `json:"protocol_version"`
		Source          event.EventSource `json:"source"`
		AgentID         string            `json:"agent_id"`
		SessionID       string            `json:"session_id"`
		TaskID          string            `json:"task_id"`
		EventType       string            `json:"event_type"`
		OccurredAt      time.Time         `json:"occurred_at"`
		ObservedAt      time.Time         `json:"observed_at"`
		Payload         map[string]any    `json:"payload"`
		IdempotencyKey  string            `json:"idempotency_key"`
		Reliability     string            `json:"reliability"`
	} `json:"event"`
	Correlation struct {
		TaskID      string `json:"task_id"`
		Basis       string `json:"basis"`
		Inferred    bool   `json:"inferred"`
		CreatedTask bool   `json:"created_task"`
	} `json:"correlation"`
}

type proposalOut struct {
	ID              string    `json:"id"`
	ProposalType    string    `json:"proposal_type"`
	Status          string    `json:"status"`
	DecisionStatus  string    `json:"decision_status"`
	DecisionReason  string    `json:"decision_reason"`
	GovernanceLevel string    `json:"governance_level"`
	SourceTaskID    string    `json:"source_task_id"`
	EvidenceRefs    []string  `json:"evidence_refs"`
	CreatedAt       time.Time `json:"created_at"`
}

type proposeLearningOut struct {
	TaskID    string        `json:"task_id"`
	Summary   string        `json:"summary"`
	Count     int           `json:"count"`
	Status    string        `json:"status"`
	Proposals []proposalOut `json:"proposals"`
}

type memorySearchOut struct {
	Query   string `json:"query"`
	Count   int    `json:"count"`
	Results []struct {
		Relevance float64       `json:"relevance"`
		Memory    memory.Memory `json:"memory"`
	} `json:"results"`
}

type knowledgeSearchOut struct {
	Query   string `json:"query"`
	Count   int    `json:"count"`
	Results []struct {
		Relevance float64             `json:"relevance"`
		Knowledge knowledge.Knowledge `json:"knowledge"`
	} `json:"results"`
}

type listSeedsOut struct {
	Count int         `json:"count"`
	Seeds []seed.Seed `json:"seeds"`
}

type seededState struct {
	agentID         string
	sessionID       string
	taskID          string
	eventID         string
	expID           string
	memParserID     string
	memChineseID    string
	memArchivedID   string
	knValidatedID   string
	knCandidateID   string
	seedActiveID    string
	seedCandidateID string
}

// seedCognitiveState builds a small governed cognitive state: an Experience,
// three Memories (one archived), two Knowledge items and two Seeds (one
// low-risk Seed automatically adopted by Runtime policy and one high-impact
// candidate awaiting human adoption).
func (e *testEnv) seedCognitiveState() seededState {
	e.t.Helper()
	base := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	s := seededState{agentID: "agent-1", sessionID: "session-1"}
	session := e.ingestEvent(s.agentID, s.sessionID, "", event.EventSessionStarted, "", base)
	task := e.ingestEvent(s.agentID, s.sessionID, "", event.EventTaskStarted, `{"title":"Fix parser bug","description":"JSON parser"}`, base.Add(time.Minute))
	prompt := e.ingestEvent(s.agentID, s.sessionID, task.Event.TaskID, event.EventPromptSubmitted, `{"prompt":"Fix the parser"}`, base.Add(2*time.Minute))
	_ = session
	s.taskID = task.Event.TaskID
	s.eventID = prompt.Event.ID

	s.expID = e.approveProposal(governance.ProposalExperience, map[string]any{
		"task_id":          s.taskID,
		"summary":          "Fixed parser quote bug",
		"situation":        "CI failed",
		"actions":          []string{"reproduced", "patched"},
		"outcome":          "tests pass",
		"lessons":          []string{"escape quotes"},
		"evidence_refs":    []string{"event:" + s.eventID},
		"source_event_ids": []string{s.eventID},
		"confidence":       0.8,
	}, s.taskID)

	s.memParserID = e.approveProposal(governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser failures came from unescaped quotes in JSON payload",
		"summary":               "Quote escaping bug",
		"source_experience_ids": []string{s.expID},
		"source_event_ids":      []string{s.eventID},
		"tags":                  []string{"parser", "json"},
	}, "")
	s.memChineseID = e.approveProposal(governance.ProposalMemory, map[string]any{
		"memory_type":           "semantic",
		"content":               "数据库迁移失败时应先备份再恢复",
		"summary":               "迁移与备份",
		"source_experience_ids": []string{s.expID},
		"tags":                  []string{"数据库"},
	}, "")
	s.memArchivedID = e.approveProposal(governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser archived notes for JSON handling",
		"summary":               "Archived parser note",
		"source_experience_ids": []string{s.expID},
		"source_event_ids":      []string{s.eventID},
		"tags":                  []string{"parser"},
		"status":                "archived",
	}, "")

	s.knValidatedID = e.approveProposal(governance.ProposalKnowledge, map[string]any{
		"title":             "Escape quotes before parsing",
		"claim":             "Parser tests pass when escaped quotes are handled",
		"explanation":       "Validated in a JSON parser task",
		"context":           "JSON parser",
		"evidence_refs":     []string{"event:" + s.eventID},
		"source_memory_ids": []string{s.memParserID},
		"confidence":        0.9,
		"status":            "validated",
	}, "")
	s.knCandidateID = e.approveProposal(governance.ProposalKnowledge, map[string]any{
		"title":             "Parser candidate note",
		"claim":             "Parser candidate claim",
		"evidence_refs":     []string{"event:" + s.eventID},
		"source_memory_ids": []string{s.memParserID},
		"confidence":        0.5,
	}, "")

	s.seedActiveID = e.approveProposal(governance.ProposalSeed, map[string]any{
		"name":                  "Verify parser edge cases",
		"description":           "Inspect boundary inputs before parser fixes",
		"disposition":           "Test parser edge cases before coding",
		"applicability":         "parser, JSON",
		"expected_effect":       "Fewer parser bugs",
		"origin_type":           "experience",
		"source_experience_ids": []string{s.expID},
		"source_knowledge_ids":  []string{s.knValidatedID},
		"strength":              0.8,
		"confidence":            0.6,
		"maturity":              0.4,
	}, "")
	s.seedCandidateID = e.approveProposal(governance.ProposalSeed, map[string]any{
		"name":                  "Candidate database seed",
		"description":           "Candidate parser seed",
		"disposition":           "Candidate",
		"applicability":         "parser",
		"origin_type":           "experience",
		"source_experience_ids": []string{s.expID},
		"strength":              0.9,
		"confidence":            0.9,
		"maturity":              0.9,
	}, "")
	return s
}

func TestListToolsAndSchemas(t *testing.T) {
	env := newTestEnv(t)
	res, err := env.client.ListTools(env.ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != len(mcpserver.ToolNames) {
		t.Fatalf("tools = %d, want %d", len(res.Tools), len(mcpserver.ToolNames))
	}
	byName := make(map[string]*sdk.Tool, len(res.Tools))
	for _, tool := range res.Tools {
		byName[tool.Name] = tool
		if strings.TrimSpace(tool.Description) == "" {
			t.Errorf("tool %s has empty description", tool.Name)
		}
		schema, ok := tool.InputSchema.(map[string]any)
		if !ok || schema["type"] != "object" {
			t.Errorf("tool %s input schema = %#v, want object", tool.Name, tool.InputSchema)
		}
		if tool.OutputSchema == nil {
			t.Errorf("tool %s has no output schema", tool.Name)
		}
	}

	required := map[string][]string{
		mcpserver.ToolGetContext:       {"task_description"},
		mcpserver.ToolSubmitEvent:      {"event_type", "agent_id"},
		mcpserver.ToolSubmitExperience: {"task_id", "summary", "source_event_ids"},
		mcpserver.ToolSearchMemory:     {"query"},
		mcpserver.ToolSearchKnowledge:  {"query"},
		mcpserver.ToolListSeeds:        nil,
		mcpserver.ToolProposeLearning:  {"task_id", "proposals"},
	}
	for name, wantRequired := range required {
		tool, ok := byName[name]
		if !ok {
			t.Errorf("missing tool %s", name)
			continue
		}
		got := requiredFields(t, tool)
		if len(got) != len(wantRequired) {
			t.Errorf("%s required = %v, want %v", name, got, wantRequired)
			continue
		}
		for _, field := range wantRequired {
			if !got[field] {
				t.Errorf("%s required fields %v missing %q", name, got, field)
			}
		}
	}

	readOnly := map[string]bool{
		mcpserver.ToolSearchMemory:    true,
		mcpserver.ToolSearchKnowledge: true,
		mcpserver.ToolListSeeds:       true,
	}
	for name, wantReadOnly := range readOnly {
		ann := byName[name].Annotations
		if ann == nil || ann.ReadOnlyHint != wantReadOnly {
			t.Errorf("%s readOnlyHint = %+v, want %v", name, ann, wantReadOnly)
			continue
		}
		if !ann.IdempotentHint {
			t.Errorf("%s idempotentHint = false, want true for read-only tool", name)
		}
		if ann.DestructiveHint == nil || *ann.DestructiveHint {
			t.Errorf("%s destructiveHint = %v, want false", name, ann.DestructiveHint)
		}
		if ann.OpenWorldHint == nil || *ann.OpenWorldHint {
			t.Errorf("%s openWorldHint = %v, want false", name, ann.OpenWorldHint)
		}
	}
	for _, name := range []string{mcpserver.ToolGetContext, mcpserver.ToolSubmitEvent, mcpserver.ToolSubmitExperience, mcpserver.ToolProposeLearning} {
		ann := byName[name].Annotations
		if ann == nil {
			t.Errorf("%s has no annotations", name)
			continue
		}
		if ann.ReadOnlyHint {
			t.Errorf("%s unexpectedly marked read-only", name)
		}
		if ann.DestructiveHint == nil || *ann.DestructiveHint {
			t.Errorf("%s destructiveHint = %v, want false", name, ann.DestructiveHint)
		}
		if ann.OpenWorldHint == nil || *ann.OpenWorldHint {
			t.Errorf("%s openWorldHint = %v, want false", name, ann.OpenWorldHint)
		}
	}
}

func requiredFields(t *testing.T, tool *sdk.Tool) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	schema, ok := tool.InputSchema.(map[string]any)
	if !ok {
		t.Fatalf("tool %s schema is %T", tool.Name, tool.InputSchema)
	}
	raw, ok := schema["required"]
	if !ok {
		return out
	}
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("tool %s required is %T", tool.Name, raw)
	}
	for _, item := range list {
		if name, ok := item.(string); ok {
			out[name] = true
		}
	}
	return out
}

func TestGetContextTool(t *testing.T) {
	env := newTestEnv(t)
	s := env.seedCognitiveState()

	out := cogcontext.CognitiveContext{}
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"agent_id":         s.agentID,
		"session_id":       s.sessionID,
		"task_id":          "task-mcp-ctx",
		"task_description": "Fix parser bug in JSON handling",
		"limit":            3,
	}, &out)
	if err := out.Validate(); err != nil {
		t.Errorf("projection invalid: %v", err)
	}
	if out.TaskID != "task-mcp-ctx" || out.AgentID != s.agentID || out.SessionID != s.sessionID {
		t.Errorf("context header = %+v", out)
	}
	if len(out.Memories) != 1 || out.Memories[0].MemoryID != s.memParserID {
		t.Fatalf("memories = %+v, want only %s", out.Memories, s.memParserID)
	}
	if len(out.Memories[0].SourceExperienceIDs) == 0 || out.Memories[0].SourceExperienceIDs[0] != s.expID {
		t.Errorf("memory provenance = %v", out.Memories[0].SourceExperienceIDs)
	}
	if len(out.Knowledge) != 1 || out.Knowledge[0].KnowledgeID != s.knValidatedID {
		t.Fatalf("knowledge = %+v, want only %s", out.Knowledge, s.knValidatedID)
	}
	if len(out.Seeds) != 1 || out.Seeds[0].SeedID != s.seedActiveID {
		t.Fatalf("seeds = %+v, want only %s", out.Seeds, s.seedActiveID)
	}
	if out.Seeds[0].ActivationID == "" {
		t.Errorf("seed activation_id is empty")
	}
	if len(out.Constraints) != 0 {
		t.Errorf("constraints = %v, want empty", out.Constraints)
	}
	joinedUncertainties := strings.Join(out.Uncertainties, " | ")
	for _, want := range []string{"does not establish causal contribution", "has low maturity"} {
		if !strings.Contains(joinedUncertainties, want) {
			t.Errorf("uncertainties %q missing %q", joinedUncertainties, want)
		}
	}

	// Activation row was persisted with the requested task/agent/session.
	records, err := env.cog.ListActivations(env.ctx, cognitive.ActivationFilter{TaskID: "task-mcp-ctx"})
	if err != nil {
		t.Fatalf("ListActivations: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("activations = %+v, want 1", records)
	}
	rec := records[0]
	if rec.ID != out.Seeds[0].ActivationID || rec.SeedID != s.seedActiveID || rec.AgentID != s.agentID || rec.SessionID != s.sessionID {
		t.Errorf("activation record = %+v", rec)
	}
	if rec.Relevance != out.Seeds[0].Relevance || rec.Activation != out.Seeds[0].Activation {
		t.Errorf("activation scores = %v/%v, projection = %v/%v", rec.Relevance, rec.Activation, out.Seeds[0].Relevance, out.Seeds[0].Activation)
	}

	// Missing required field and unsearchable description are explicit tool errors.
	if errText := env.callErr(mcpserver.ToolGetContext, map[string]any{"task_id": "t"}); !strings.Contains(errText, "task_description") {
		t.Errorf("missing description error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolGetContext, map[string]any{"task_id": "t", "task_description": "!!!"}); !strings.Contains(errText, "no searchable terms") {
		t.Errorf("unsearchable description error = %q", errText)
	}
}

func TestSubmitEventTool(t *testing.T) {
	env := newTestEnv(t)

	args := map[string]any{
		"event_type":      "task.started",
		"agent_id":        "agent-mcp",
		"session_id":      "sess-1",
		"payload":         map[string]any{"title": "Implement feature", "description": "desc"},
		"idempotency_key": "key-1",
	}
	first := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, args, &first)
	if first.Duplicate {
		t.Errorf("first submit reported duplicate")
	}
	if first.Event.ID == "" || first.Event.TaskID == "" {
		t.Fatalf("first event = %+v", first.Event)
	}
	if first.Event.Source.Provider != "mcp" || first.Event.Source.Adapter != "alaya-mcp" || first.Event.Source.ProviderVersion != "test" {
		t.Errorf("event source = %+v", first.Event.Source)
	}
	if first.Event.Reliability != "observed" || first.Event.EventType != "task.started" {
		t.Errorf("event = %+v", first.Event)
	}
	if first.Event.Payload["title"] != "Implement feature" {
		t.Errorf("event payload = %+v", first.Event.Payload)
	}
	if first.Event.IdempotencyKey != "key-1" || first.Correlation.TaskID == "" {
		t.Errorf("correlation = %+v", first.Correlation)
	}

	dup := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, args, &dup)
	if !dup.Duplicate || dup.Event.ID != first.Event.ID || dup.Event.TaskID != first.Event.TaskID {
		t.Errorf("duplicate result = %+v", dup)
	}
	if got := env.count("events"); got != 1 {
		t.Errorf("events rows = %d, want 1", got)
	}

	// Explicit occurred_at and unknown event types are accepted.
	prompt := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type":  "prompt.submitted",
		"agent_id":    "agent-mcp",
		"session_id":  "sess-1",
		"task_id":     first.Event.TaskID,
		"payload":     map[string]any{"prompt": "fix parser"},
		"occurred_at": "2026-12-20T10:00:00Z",
	}, &prompt)
	if want := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC); !prompt.Event.OccurredAt.Equal(want) {
		t.Errorf("occurred_at = %v, want %v", prompt.Event.OccurredAt, want)
	}
	future := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "custom.future.event",
		"agent_id":   "agent-mcp",
		"task_id":    first.Event.TaskID,
	}, &future)
	if future.Event.EventType != "custom.future.event" {
		t.Errorf("future event = %+v", future)
	}
	if len(future.Event.Payload) != 0 {
		t.Errorf("future event payload = %+v, want empty object", future.Event.Payload)
	}

	// Validation errors.
	if errText := env.callErr(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.completed", "agent_id": "agent-mcp", "occurred_at": "not-a-time",
	}); !strings.Contains(errText, "occurred_at must be RFC3339") {
		t.Errorf("invalid occurred_at error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitEvent, map[string]any{"event_type": "task.completed"}); !strings.Contains(errText, "agent_id") {
		t.Errorf("missing agent_id error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.completed", "agent_id": "agent-mcp", "unexpected_field": true,
	}); errText == "" || !strings.Contains(errText, "unexpected_field") {
		t.Errorf("unknown field error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.completed", "agent_id": "agent-mcp", "payload": "not-an-object",
	}); !strings.Contains(errText, "payload") {
		t.Errorf("invalid payload type error = %q", errText)
	}
}

func TestSubmitExperienceTool(t *testing.T) {
	env := newTestEnv(t)
	started := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.started", "agent_id": "agent-mcp", "session_id": "sess-1",
		"payload": map[string]any{"title": "Fix parser"},
	}, &started)
	taskID := started.Event.TaskID
	eventID := started.Event.ID
	if taskID == "" {
		t.Fatal("submit_event created no task")
	}

	proposal := proposalOut{}
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Found parser quote issue",
		"situation":        "CI failed",
		"actions":          []any{"patch parser"},
		"outcome":          "tests pass",
		"lessons":          []any{"escape quotes"},
		"evidence_refs":    []any{eventID},
		"source_event_ids": []any{eventID},
	}, &proposal)
	if proposal.ID == "" || proposal.ProposalType != "experience" || proposal.Status != "accepted" || proposal.SourceTaskID != taskID {
		t.Fatalf("experience proposal = %+v", proposal)
	}
	if proposal.DecisionStatus != "auto_applied" || proposal.GovernanceLevel != cognitive.GovernanceL0 ||
		!strings.Contains(proposal.DecisionReason, "runtime policy") {
		t.Errorf("experience proposal decision diagnostics = %+v", proposal)
	}
	if len(proposal.EvidenceRefs) != 1 || proposal.EvidenceRefs[0] != eventID {
		t.Errorf("proposal evidence_refs = %v, want [%s]", proposal.EvidenceRefs, eventID)
	}
	if got := env.count("experiences"); got != 1 {
		t.Errorf("experiences rows = %d, want 1 (L0 proposal applied by Runtime policy)", got)
	}
	if got := env.count("proposals"); got != 1 {
		t.Errorf("proposals rows = %d, want 1", got)
	}

	var payloadJSON, metadataJSON string
	if err := env.db.QueryRowContext(env.ctx, `SELECT payload, metadata FROM proposals WHERE id = ?`, proposal.ID).Scan(&payloadJSON, &metadataJSON); err != nil {
		t.Fatalf("read proposal: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	assertStringList(t, "source_event_ids", payload["source_event_ids"], []string{eventID})
	assertStringList(t, "evidence_refs", payload["evidence_refs"], []string{eventID})
	if payload["confidence"] != 0.5 {
		t.Errorf("default confidence = %v, want 0.5", payload["confidence"])
	}
	if payload["summary"] != "Found parser quote issue" {
		t.Errorf("payload summary = %v", payload["summary"])
	}
	var metadata map[string]string
	if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata["submitted_via"] != "mcp" {
		t.Errorf("proposal metadata = %v", metadata)
	}
	if metadata["governance_level"] != cognitive.GovernanceL0 || metadata["policy_version"] == "" {
		t.Errorf("proposal governance metadata = %v", metadata)
	}

	// Explicit overrides are preserved.
	override := proposalOut{}
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Explicit provenance",
		"evidence_refs":    []any{"ref-a"},
		"source_event_ids": []any{eventID},
		"confidence":       0.9,
	}, &override)
	if err := env.db.QueryRowContext(env.ctx, `SELECT payload FROM proposals WHERE id = ?`, override.ID).Scan(&payloadJSON); err != nil {
		t.Fatalf("read override proposal: %v", err)
	}
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		t.Fatalf("decode override payload: %v", err)
	}
	assertStringList(t, "evidence_refs", payload["evidence_refs"], []string{"ref-a"})
	assertStringList(t, "source_event_ids", payload["source_event_ids"], []string{eventID})
	if payload["confidence"] != 0.9 {
		t.Errorf("override confidence = %v, want 0.9", payload["confidence"])
	}

	// Errors: missing Event IDs, evidence-only input, unsupported agent_id,
	// missing summary, and unknown task.
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": taskID, "summary": "no evidence",
	}); !strings.Contains(errText, "source_event_ids") {
		t.Errorf("missing source_event_ids error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": taskID, "summary": "evidence only", "evidence_refs": []any{eventID},
	}); !strings.Contains(errText, "source_event_ids") {
		t.Errorf("evidence-only error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": taskID, "summary": "empty event list", "source_event_ids": []any{},
	}); !strings.Contains(errText, "Event ID") || !strings.Contains(errText, "not converted") {
		t.Errorf("empty source_event_ids error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": taskID, "summary": "wrong tool", "source_event_ids": []any{eventID}, "agent_id": "agent-mcp",
	}); !strings.Contains(errText, "agent_id") {
		t.Errorf("unsupported agent_id error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": taskID, "summary": "", "source_event_ids": []any{eventID},
	}); !strings.Contains(errText, "summary is required") {
		t.Errorf("missing summary error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id": "missing-task", "summary": "orphan", "source_event_ids": []any{eventID},
	}); !strings.Contains(errText, "not found") {
		t.Errorf("missing task error = %q", errText)
	}
	if got := env.count("proposals"); got != 2 {
		t.Errorf("proposals rows after errors = %d, want 2", got)
	}
	if got := env.count("experiences"); got != 2 {
		t.Errorf("experiences rows after errors = %d, want 2", got)
	}
}

func assertStringList(t *testing.T, label string, got any, want []string) {
	t.Helper()
	list, ok := got.([]any)
	if !ok {
		t.Fatalf("%s = %#v, want %v", label, got, want)
	}
	if len(list) != len(want) {
		t.Fatalf("%s = %v, want %v", label, list, want)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("%s[%d] = %v, want %v", label, i, list[i], want[i])
		}
	}
}

func TestProposeLearningTool(t *testing.T) {
	env := newTestEnv(t)
	started := eventOut{}
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.started", "agent_id": "agent-mcp", "session_id": "sess-1",
		"payload": map[string]any{"title": "Fix parser"},
	}, &started)
	taskID := started.Event.TaskID
	eventID := started.Event.ID

	validProposals := []any{
		map[string]any{
			"type": "memory",
			"payload": map[string]any{
				"memory_type":           "episodic",
				"content":               "Parser fails on unescaped quotes",
				"summary":               "Quote bug",
				"source_experience_ids": []any{"exp-x"},
				"source_event_ids":      []any{eventID},
				"tags":                  []any{"parser"},
			},
		},
		map[string]any{
			"type": "knowledge",
			"payload": map[string]any{
				"title":             "Escape quotes before parsing",
				"claim":             "Escape quotes before parsing JSON",
				"evidence_refs":     []any{"event:" + eventID},
				"source_memory_ids": []any{"mem-x"},
				"confidence":        0.7,
			},
		},
		map[string]any{
			"type": "seed",
			"payload": map[string]any{
				"name":                  "Verify edge cases",
				"description":           "Inspect boundaries before parser fixes",
				"disposition":           "Test first",
				"applicability":         "parser",
				"origin_type":           "experience",
				"source_experience_ids": []any{"exp-x"},
				"strength":              0.6,
				"confidence":            0.5,
				"maturity":              0.2,
			},
		},
	}

	out := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id":   taskID,
		"summary":   "Parser quote lesson",
		"proposals": validProposals,
	}, &out)
	if out.TaskID != taskID || out.Summary != "Parser quote lesson" || out.Count != 3 || out.Status != "pending" || len(out.Proposals) != 3 {
		t.Fatalf("propose_learning output = %+v", out)
	}
	wantTypes := []string{"memory", "knowledge", "seed"}
	for i, p := range out.Proposals {
		if p.ProposalType != wantTypes[i] || p.Status != "pending" || p.SourceTaskID != taskID || p.ID == "" {
			t.Errorf("proposal[%d] = %+v", i, p)
		}
		if i < 2 {
			if p.DecisionStatus != "deferred" || p.GovernanceLevel == "" ||
				!strings.Contains(p.DecisionReason, "missing") {
				t.Errorf("deferred proposal[%d] decision diagnostics = %+v", i, p)
			}
		} else if p.DecisionStatus != "" || p.GovernanceLevel != cognitive.GovernanceL3 ||
			!strings.Contains(p.DecisionReason, "human authorization") {
			t.Errorf("L3 proposal[%d] decision diagnostics = %+v", i, p)
		}
	}
	if got := env.count("proposals"); got != 3 {
		t.Errorf("proposals = %d, want 3", got)
	}
	for _, table := range []string{"memories", "knowledge", "seeds"} {
		if got := env.count(table); got != 0 {
			t.Errorf("%s rows = %d, want 0", table, got)
		}
	}
	if got := env.count("cognitive_transitions"); got != 3 {
		t.Errorf("transitions = %d, want 3", got)
	}
	if got := env.count("audit_logs"); got != 5 {
		t.Errorf("audit_logs = %d, want 5 (3 created + 2 validation deferred)", got)
	}
	var metadataJSON string
	if err := env.db.QueryRowContext(env.ctx, `SELECT metadata FROM proposals WHERE id = ?`, out.Proposals[0].ID).Scan(&metadataJSON); err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	var metadata map[string]string
	if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
		t.Fatalf("decode metadata: %v", err)
	}
	if metadata["submitted_via"] != "mcp" || metadata["summary"] != "Parser quote lesson" {
		t.Errorf("proposal metadata = %v", metadata)
	}
	if metadata["governance_level"] != cognitive.GovernanceL0 || metadata["decision_status"] != "deferred" {
		t.Errorf("deferred proposal governance metadata = %v", metadata)
	}
	wantEvidence := "exp-x," + eventID
	if metadata["evidence_refs"] != wantEvidence {
		t.Errorf("deferred proposal evidence_refs = %q, want %q", metadata["evidence_refs"], wantEvidence)
	}
	var auditMetaJSON string
	if err := env.db.QueryRowContext(env.ctx, `SELECT metadata FROM audit_logs WHERE entity_id = ? AND action = 'proposal.validation_deferred'`, out.Proposals[0].ID).Scan(&auditMetaJSON); err != nil {
		t.Fatalf("read deferred audit metadata: %v", err)
	}
	var auditMeta map[string]string
	if err := json.Unmarshal([]byte(auditMetaJSON), &auditMeta); err != nil {
		t.Fatalf("decode deferred audit metadata: %v", err)
	}
	if auditMeta["evidence_refs"] != wantEvidence {
		t.Errorf("deferred audit evidence_refs = %q, want %q", auditMeta["evidence_refs"], wantEvidence)
	}
	var actor string
	if err := env.db.QueryRowContext(env.ctx, `SELECT actor FROM audit_logs WHERE entity_id = ? AND action = 'proposal.created'`, out.Proposals[0].ID).Scan(&actor); err != nil {
		t.Fatalf("read audit actor: %v", err)
	}
	if actor != "mcp" {
		t.Errorf("audit actor = %q, want mcp", actor)
	}

	// Error paths must not create any rows.
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"empty proposals", map[string]any{"task_id": taskID, "proposals": []any{}}, "proposals must contain at least one item"},
		{"missing task id", map[string]any{"task_id": " ", "proposals": validProposals}, "task_id is required"},
		{"unsupported type", map[string]any{"task_id": taskID, "proposals": []any{map[string]any{"type": "experience", "payload": map[string]any{"summary": "x"}}}}, "unsupported proposal type"},
		{"missing payload", map[string]any{"task_id": taskID, "proposals": []any{map[string]any{"type": "memory"}}}, "payload is required"},
		{"invalid payload type", map[string]any{"task_id": taskID, "proposals": []any{map[string]any{"type": "memory", "payload": "not-an-object"}}}, "payload"},
		{"invalid payload", map[string]any{"task_id": taskID, "proposals": []any{map[string]any{"type": "memory", "payload": map[string]any{"memory_type": "episodic"}}}}, "content is required"},
		{"atomic batch", map[string]any{"task_id": taskID, "proposals": []any{validProposals[0], map[string]any{"type": "knowledge", "payload": map[string]any{"title": "only title"}}}}, "claim is required"},
		{"unknown task", map[string]any{"task_id": "missing-task", "proposals": validProposals}, "not found"},
	}
	for _, tc := range cases {
		errText := env.callErr(mcpserver.ToolProposeLearning, tc.args)
		if !strings.Contains(errText, tc.want) {
			t.Errorf("%s error = %q, want containing %q", tc.name, errText, tc.want)
		}
	}
	if got := env.count("proposals"); got != 3 {
		t.Errorf("proposals after errors = %d, want 3", got)
	}
	if got := env.count("cognitive_transitions"); got != 3 {
		t.Errorf("transitions after errors = %d, want 3", got)
	}
	if got := env.count("audit_logs"); got != 5 {
		t.Errorf("audit_logs after errors = %d, want 5", got)
	}
}

func TestSearchTools(t *testing.T) {
	env := newTestEnv(t)
	s := env.seedCognitiveState()

	// Memory search: default active only, provenance present, limit respected.
	memOut := memorySearchOut{}
	env.callOK(mcpserver.ToolSearchMemory, map[string]any{"query": "parser"}, &memOut)
	if memOut.Query != "parser" || memOut.Count != len(memOut.Results) || memOut.Count == 0 {
		t.Fatalf("memory search output = %+v", memOut)
	}
	seen := map[string]bool{}
	for _, hit := range memOut.Results {
		seen[hit.Memory.ID] = true
		if len(hit.Memory.SourceExperienceIDs) == 0 || hit.Relevance <= 0 {
			t.Errorf("memory hit missing provenance/relevance: %+v", hit)
		}
	}
	if !seen[s.memParserID] {
		t.Errorf("memory search missing %s: %v", s.memParserID, seen)
	}
	if seen[s.memArchivedID] {
		t.Errorf("archived memory returned by default search")
	}
	if seen[s.memChineseID] {
		t.Errorf("unrelated Chinese memory returned for parser query")
	}

	cn := memorySearchOut{}
	env.callOK(mcpserver.ToolSearchMemory, map[string]any{"query": "数据库"}, &cn)
	if cn.Count != 1 || cn.Results[0].Memory.ID != s.memChineseID {
		t.Errorf("chinese memory search = %+v", cn)
	}

	limited := memorySearchOut{}
	env.callOK(mcpserver.ToolSearchMemory, map[string]any{"query": "parser", "limit": 1}, &limited)
	if len(limited.Results) != 1 {
		t.Errorf("limited memory search = %+v", limited)
	}

	if errText := env.callErr(mcpserver.ToolSearchMemory, map[string]any{}); !strings.Contains(errText, "query") {
		t.Errorf("missing memory query error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSearchMemory, map[string]any{"query": "!!!"}); !strings.Contains(errText, "no searchable terms") {
		t.Errorf("unsearchable memory query error = %q", errText)
	}

	// Knowledge search: default supported/validated only.
	knOut := knowledgeSearchOut{}
	env.callOK(mcpserver.ToolSearchKnowledge, map[string]any{"query": "parser"}, &knOut)
	if knOut.Query != "parser" || knOut.Count != len(knOut.Results) || knOut.Count != 1 {
		t.Fatalf("knowledge search output = %+v", knOut)
	}
	kn := knOut.Results[0].Knowledge
	if kn.ID != s.knValidatedID || len(kn.SourceMemoryIDs) == 0 || knOut.Results[0].Relevance <= 0 {
		t.Errorf("knowledge hit = %+v (relevance %v)", kn, knOut.Results[0].Relevance)
	}
	candidate := knowledgeSearchOut{}
	env.callOK(mcpserver.ToolSearchKnowledge, map[string]any{"query": "candidate"}, &candidate)
	if candidate.Count != 0 || candidate.Results == nil {
		t.Errorf("candidate knowledge returned by default search: %+v", candidate)
	}
	if errText := env.callErr(mcpserver.ToolSearchKnowledge, map[string]any{}); !strings.Contains(errText, "query") {
		t.Errorf("missing knowledge query error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolSearchKnowledge, map[string]any{"query": "!!!"}); !strings.Contains(errText, "no searchable terms") {
		t.Errorf("unsearchable knowledge query error = %q", errText)
	}

	// Searches never record Seed activations.
	if got := env.count("seed_activations"); got != 0 {
		t.Errorf("seed_activations rows after searches = %d, want 0", got)
	}
}

func TestListSeedsTool(t *testing.T) {
	env := newTestEnv(t)
	s := env.seedCognitiveState()

	all := listSeedsOut{}
	env.callOK(mcpserver.ToolListSeeds, map[string]any{}, &all)
	if all.Count != 2 || len(all.Seeds) != 2 {
		t.Fatalf("all seeds = %+v", all)
	}
	byID := map[string]seed.Seed{}
	for _, item := range all.Seeds {
		byID[item.ID] = item
	}
	activeSeed, ok := byID[s.seedActiveID]
	if !ok {
		t.Fatalf("active seed %s missing from %+v", s.seedActiveID, all.Seeds)
	}
	if activeSeed.Status != seed.StatusActive || len(activeSeed.SourceExperienceIDs) == 0 {
		t.Errorf("active seed = %+v", activeSeed)
	}
	if _, ok := byID[s.seedCandidateID]; !ok {
		t.Errorf("candidate seed %s missing", s.seedCandidateID)
	}

	active := listSeedsOut{}
	env.callOK(mcpserver.ToolListSeeds, map[string]any{"status": "active"}, &active)
	if active.Count != 1 || active.Seeds[0].ID != s.seedActiveID {
		t.Errorf("active seeds = %+v", active)
	}

	query := listSeedsOut{}
	env.callOK(mcpserver.ToolListSeeds, map[string]any{"query": "edge cases"}, &query)
	if query.Count != 1 || query.Seeds[0].ID != s.seedActiveID {
		t.Errorf("query seeds = %+v", query)
	}

	filtered := listSeedsOut{}
	env.callOK(mcpserver.ToolListSeeds, map[string]any{"query": "parser", "status": "candidate"}, &filtered)
	if filtered.Count != 1 || filtered.Seeds[0].ID != s.seedCandidateID {
		t.Errorf("query+status seeds = %+v", filtered)
	}

	limited := listSeedsOut{}
	env.callOK(mcpserver.ToolListSeeds, map[string]any{"limit": 1}, &limited)
	if limited.Count != 1 || len(limited.Seeds) != 1 {
		t.Errorf("limited seeds = %+v", limited)
	}

	if errText := env.callErr(mcpserver.ToolListSeeds, map[string]any{"status": "bogus"}); !strings.Contains(errText, "unsupported seed status") {
		t.Errorf("invalid seed status error = %q", errText)
	}
	if errText := env.callErr(mcpserver.ToolListSeeds, map[string]any{"query": "!!!"}); !strings.Contains(errText, "seed query has no searchable terms") {
		t.Errorf("invalid seed query error = %q", errText)
	}
}

func TestGetContextToolAllocatesTaskIDWhenOmitted(t *testing.T) {
	env := newTestEnv(t)

	var first cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_description": "allocate a task id for this context",
	}, &first)
	requireUUIDv4(t, first.TaskID)

	var reused cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_id":          first.TaskID,
		"task_description": "allocate a task id for this context",
	}, &reused)
	if reused.TaskID != first.TaskID {
		t.Fatalf("explicit reuse task_id = %q, want %q", reused.TaskID, first.TaskID)
	}

	var second cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_description": "allocate a task id for this context",
	}, &second)
	requireUUIDv4(t, second.TaskID)
	if second.TaskID == first.TaskID {
		t.Fatalf("omitted task_id was unexpectedly reused: %q", second.TaskID)
	}
}

func requireUUIDv4(t *testing.T, value string) {
	t.Helper()
	parsed, err := uuid.Parse(value)
	if err != nil {
		t.Fatalf("task_id %q is not a UUID: %v", value, err)
	}
	if parsed.Version() != uuid.Version(4) {
		t.Fatalf("task_id %q UUID version = %d, want 4", value, parsed.Version())
	}
}

func TestGetContextToolEmpty(t *testing.T) {
	env := newTestEnv(t)
	var out cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_id":          "task-empty",
		"task_description": "nothing matches this description",
	}, &out)
	if out.TaskID != "task-empty" || out.GeneratedAt.IsZero() {
		t.Errorf("empty context = %+v", out)
	}
	if len(out.Memories) != 0 || len(out.Knowledge) != 0 || len(out.Seeds) != 0 {
		t.Errorf("empty context has items: %+v", out)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("empty context invalid: %v", err)
	}
	if got := env.count("seed_activations"); got != 0 {
		t.Errorf("seed_activations rows = %d, want 0", got)
	}
}

func TestSubmitEventPreservesLargeIntegers(t *testing.T) {
	env := newTestEnv(t)
	var out struct {
		Event struct {
			ID      string          `json:"id"`
			Payload json.RawMessage `json:"payload"`
		} `json:"event"`
	}
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.started",
		"agent_id":   "agent-mcp",
		"payload": map[string]any{
			"big":    json.Number("9007199254740993"),
			"huge":   json.Number("18446744073709551615"),
			"nested": map[string]any{"id": json.Number("-9007199254740993")},
		},
	}, &out)
	for _, want := range []string{"9007199254740993", "18446744073709551615", "-9007199254740993"} {
		if !strings.Contains(string(out.Event.Payload), want) {
			t.Errorf("returned payload %s missing %s", out.Event.Payload, want)
		}
	}
	var stored string
	if err := env.db.QueryRowContext(env.ctx, `SELECT payload FROM events WHERE id = ?`, out.Event.ID).Scan(&stored); err != nil {
		t.Fatalf("read stored event: %v", err)
	}
	for _, want := range []string{"9007199254740993", "18446744073709551615", "-9007199254740993"} {
		if !strings.Contains(stored, want) {
			t.Errorf("stored payload %s missing %s", stored, want)
		}
	}
	if strings.Contains(stored, "1.8446744073709552e+19") || strings.Contains(stored, "9007199254740992") {
		t.Errorf("stored payload lost precision: %s", stored)
	}
}

func TestUnknownToolError(t *testing.T) {
	env := newTestEnv(t)
	_, err := env.client.CallTool(env.ctx, &sdk.CallToolParams{Name: "alaya_does_not_exist"})
	if err == nil {
		t.Fatal("expected protocol error for unknown tool")
	}
}

func TestNewServerRequiresServices(t *testing.T) {
	if _, err := mcpserver.NewServer(mcpserver.Deps{}); err == nil {
		t.Fatal("expected error without cognitive service")
	}
	cog := cognitive.NewService(nil, nil)
	if _, err := mcpserver.NewServer(mcpserver.Deps{Cognitive: cog}); err == nil {
		t.Fatal("expected error without ingestion service")
	}
}

func TestProposeEvaluationTool(t *testing.T) {
	env := newTestEnv(t)
	started := env.ingestEvent("agent-mcp", "sess-eval", "", event.EventTaskStarted, `{"title":"Fix parser"}`, time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC))
	taskID := started.Event.TaskID
	eventID := started.Event.ID
	expID := env.approveProposal(governance.ProposalExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Fixed parser quote handling",
		"outcome":          "parser tests pass",
		"source_event_ids": []string{eventID},
		"confidence":       0.8,
	}, taskID)

	validPayload := map[string]any{
		"kind":              "experience",
		"task_id":           taskID,
		"task_description":  "Fix parser quote handling",
		"context":           "CI parser failure",
		"experience_id":     expID,
		"observed_behavior": "Reproduced the failure before editing",
		"task_outcome":      "Parser tests pass",
		"evidence_refs":     []any{"event:" + eventID},
	}
	out := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id":   taskID,
		"summary":   "evaluate parser outcome",
		"proposals": []any{map[string]any{"type": "evaluation", "payload": validPayload}},
	}, &out)
	if out.TaskID != taskID || out.Count != 1 || out.Status != "accepted" || len(out.Proposals) != 1 {
		t.Fatalf("propose_learning evaluation output = %+v", out)
	}
	p := out.Proposals[0]
	if p.ProposalType != "evaluation" || p.Status != "accepted" || p.SourceTaskID != taskID || p.ID == "" {
		t.Fatalf("evaluation proposal = %+v", p)
	}
	// L0 Runtime policy applies the evaluation proposal in the creation
	// transaction; the MCP tool itself never approves or adopts.
	if got := env.count("evaluations"); got != 1 {
		t.Errorf("evaluations after propose_learning = %d, want 1", got)
	}
	if got := env.count("proposals"); got != 2 {
		t.Errorf("proposals = %d, want 2 (accepted experience + accepted evaluation)", got)
	}

	evals, err := env.cog.ListEvaluations(env.ctx, cognitive.EvaluationFilter{TaskID: taskID})
	if err != nil || len(evals) != 1 {
		t.Fatalf("ListEvaluations = %+v, err = %v", evals, err)
	}
	rec := evals[0]
	if rec.Kind != "experience" || rec.CausalStatus != "not_established" || rec.TaskID != taskID || rec.ExperienceID != expID {
		t.Errorf("evaluation record = %+v", rec)
	}
	// A second human review of the already-accepted proposal is refused.
	if _, err := env.cog.ApproveProposal(env.ctx, p.ID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("second review error = %v, want ErrNotPending", err)
	}

	// Invalid evaluation payloads stay explicit errors and create nothing.
	errorCases := []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{"causal claim field rejected", func() map[string]any {
			m := cloneAnyMap(validPayload)
			m["causal_status"] = "proven"
			return m
		}(), "unknown field"},
		{"missing evidence", func() map[string]any {
			m := cloneAnyMap(validPayload)
			delete(m, "evidence_refs")
			return m
		}(), "evidence_refs must contain"},
		{"comparison conclusion without comparison", func() map[string]any {
			m := cloneAnyMap(validPayload)
			m["conclusion"] = "consistent_with_comparison"
			return m
		}(), "requires a meaningful comparison"},
	}
	for _, tc := range errorCases {
		errText := env.callErr(mcpserver.ToolProposeLearning, map[string]any{
			"task_id":   taskID,
			"proposals": []any{map[string]any{"type": "evaluation", "payload": tc.payload}},
		})
		if !strings.Contains(errText, tc.want) {
			t.Errorf("%s error = %q, want containing %q", tc.name, errText, tc.want)
		}
	}
	if got := env.count("proposals"); got != 2 {
		t.Errorf("proposals after invalid evaluation payloads = %d, want 2", got)
	}
	if got := env.count("evaluations"); got != 1 {
		t.Errorf("evaluations after invalid evaluation payloads = %d, want 1", got)
	}
}

func cloneAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if slice, ok := v.([]any); ok {
			out[k] = append([]any(nil), slice...)
			continue
		}
		out[k] = v
	}
	return out
}
