package mcp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/event"
	mcpserver "github.com/alaya-agi/alaya/internal/integration/mcp"
)

func TestMCPProviderMatchesHookAgent(t *testing.T) {
	env := newTestEnvWithProvider(t, "claude-code")
	hookTaskID := "p8r-provider-task"
	sessionID := "p8r-provider-session"
	hookResult := env.ingestEventWithSource(
		"claude-code",
		"claude-hooks",
		"claude-code",
		sessionID,
		hookTaskID,
		event.EventTaskStarted,
		`{"title":"Provider alignment recovery"}`,
		time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC),
	)
	if hookResult.Event.Source.Provider != "claude-code" {
		t.Fatalf("hook source provider = %q, want claude-code", hookResult.Event.Source.Provider)
	}

	var submitted eventOut
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.completed",
		"agent_id":   "claude-code",
		"session_id": sessionID,
		"task_id":    hookTaskID,
	}, &submitted)
	if submitted.Event.Source.Provider != "claude-code" || submitted.Event.Source.Adapter != "alaya-mcp" {
		t.Errorf("MCP event source = %+v, want provider claude-code / adapter alaya-mcp", submitted.Event.Source)
	}
	if submitted.Event.AgentID != "claude-code" || submitted.Correlation.TaskID != hookTaskID {
		t.Errorf("MCP event identity = agent %q task %q, want claude-code / %q",
			submitted.Event.AgentID, submitted.Correlation.TaskID, hookTaskID)
	}
}

func TestMCPCognitiveRecoveryLoop(t *testing.T) {
	env := newTestEnv(t)
	taskID := "p8r-loop-task"
	var started eventOut
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type":      "task.started",
		"agent_id":        "agent-mcp",
		"session_id":      "p8r-loop-session",
		"task_id":         taskID,
		"payload":         map[string]any{"title": "Recovery loop", "description": "Verify explicit cognitive IDs"},
		"idempotency_key": "p8r-loop-start",
	}, &started)
	eventID := started.Event.ID
	if eventID == "" || started.Correlation.TaskID != taskID {
		t.Fatalf("started event = %+v", started)
	}

	var experience proposalOut
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Recovery loop verified explicit Experience provenance",
		"situation":        "Phase 8 exposed mixed Event, Task and Experience identifiers",
		"actions":          []any{"kept Task ID separate from Event ID", "submitted the returned Event ID"},
		"outcome":          "Experience accepted with its own entity ID",
		"lessons":          []any{"Memory proposals must reference the returned Experience ID"},
		"source_event_ids": []any{eventID},
		"confidence":       0.9,
	}, &experience)
	if experience.Status != "accepted" || experience.DecisionStatus != "auto_applied" ||
		experience.GovernanceLevel != "L0" || experience.ID == "" || experience.ID == eventID {
		t.Fatalf("experience proposal = %+v", experience)
	}
	if got := env.countByID("experiences", experience.ID); got != 1 {
		t.Fatalf("experience %q rows = %d, want 1", experience.ID, got)
	}

	var memoryOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "Recovery loop memory",
		"proposals": []any{
			memoryProposalPayload(
				"ALAYA recovery loop: command wiring changes must cite accepted Experience IDs in Memory proposals.",
				experience.ID,
				eventID,
			),
		},
	}, &memoryOut)
	if memoryOut.Status != "accepted" || len(memoryOut.Proposals) != 1 {
		t.Fatalf("memory proposal output = %+v", memoryOut)
	}
	memory := memoryOut.Proposals[0]
	if memory.Status != "accepted" || memory.DecisionStatus != "auto_applied" ||
		memory.GovernanceLevel != "L0" || memory.ID == experience.ID {
		t.Fatalf("memory proposal = %+v", memory)
	}

	var knowledgeOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "Recovery loop knowledge",
		"proposals": []any{
			knowledgeProposalPayload(
				"Recovery command wiring cites Experience IDs",
				memory.ID,
				eventID,
			),
		},
	}, &knowledgeOut)
	if knowledgeOut.Status != "accepted" || len(knowledgeOut.Proposals) != 1 {
		t.Fatalf("knowledge proposal output = %+v", knowledgeOut)
	}
	knowledge := knowledgeOut.Proposals[0]
	if knowledge.Status != "accepted" || knowledge.DecisionStatus != "auto_applied" ||
		knowledge.GovernanceLevel != "L1" || knowledge.ID == memory.ID {
		t.Fatalf("knowledge proposal = %+v", knowledge)
	}
	var knowledgeStatus string
	if err := env.db.QueryRowContext(env.ctx, `SELECT status FROM knowledge WHERE id = ?`, knowledge.ID).Scan(&knowledgeStatus); err != nil {
		t.Fatalf("read knowledge status: %v", err)
	}
	if knowledgeStatus != "supported" {
		t.Fatalf("knowledge %q status = %q, want supported", knowledge.ID, knowledgeStatus)
	}

	var projected cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_id":          "p8r-loop-followup",
		"task_description": "ALAYA recovery command wiring accepted Experience provenance",
		"agent_id":         "agent-mcp",
		"session_id":       "p8r-loop-followup-session",
		"limit":            10,
	}, &projected)
	foundMemory := false
	for _, item := range projected.Memories {
		if item.MemoryID != memory.ID {
			continue
		}
		foundMemory = true
		if len(item.SourceExperienceIDs) != 1 || item.SourceExperienceIDs[0] != experience.ID ||
			len(item.SourceEventIDs) != 1 || item.SourceEventIDs[0] != eventID {
			t.Errorf("projected memory provenance = %+v", item)
		}
	}
	if !foundMemory {
		t.Fatalf("accepted memory %q missing from context: %+v", memory.ID, projected.Memories)
	}
	foundKnowledge := false
	for _, item := range projected.Knowledge {
		if item.KnowledgeID != knowledge.ID {
			continue
		}
		foundKnowledge = true
		if item.Status != "supported" ||
			len(item.SourceMemoryIDs) != 1 || item.SourceMemoryIDs[0] != memory.ID ||
			len(item.EvidenceRefs) != 1 || item.EvidenceRefs[0] != "event:"+eventID {
			t.Errorf("projected knowledge provenance = %+v", item)
		}
	}
	if !foundKnowledge {
		t.Fatalf("accepted knowledge %q missing from context: %+v", knowledge.ID, projected.Knowledge)
	}
}

func TestMCPWrongSourceIDsAreDeferredWithTypedReasons(t *testing.T) {
	env := newTestEnv(t)
	taskID := "p8r-wrong-id-task"
	var started eventOut
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.started",
		"agent_id":   "agent-mcp",
		"task_id":    taskID,
		"payload":    map[string]any{"title": "Wrong ID handling"},
	}, &started)
	eventID := started.Event.ID

	var wrongEvent proposalOut
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Task ID was mistakenly used as an Event ID",
		"source_event_ids": []any{taskID},
	}, &wrongEvent)
	if wrongEvent.Status != "pending" || wrongEvent.DecisionStatus != "deferred" ||
		!strings.Contains(wrongEvent.DecisionReason, "missing event") ||
		!strings.Contains(wrongEvent.DecisionReason, "expected an Event ID") ||
		!strings.Contains(wrongEvent.DecisionReason, "Task IDs") {
		t.Fatalf("wrong Event ID proposal = %+v", wrongEvent)
	}
	if got := env.countByID("experiences", wrongEvent.ID); got != 0 {
		t.Fatalf("wrong Event ID created %d Experience rows, want 0", got)
	}

	var memoryOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"proposals": []any{
			memoryProposalPayload(
				"An Event ID cannot satisfy source_experience_ids.",
				eventID,
				eventID,
			),
		},
	}, &memoryOut)
	if memoryOut.Status != "pending" || len(memoryOut.Proposals) != 1 {
		t.Fatalf("wrong Experience ID output = %+v", memoryOut)
	}
	wrongExperience := memoryOut.Proposals[0]
	if wrongExperience.Status != "pending" || wrongExperience.DecisionStatus != "deferred" ||
		!strings.Contains(wrongExperience.DecisionReason, "missing experience") ||
		!strings.Contains(wrongExperience.DecisionReason, "expected an Experience ID") ||
		!strings.Contains(wrongExperience.DecisionReason, "Event IDs") {
		t.Fatalf("wrong Experience ID proposal = %+v", wrongExperience)
	}
	if got := env.countByID("memories", wrongExperience.ID); got != 0 {
		t.Fatalf("wrong Experience ID created %d Memory rows, want 0", got)
	}

	for _, proposalID := range []string{wrongEvent.ID, wrongExperience.ID} {
		var audits int
		if err := env.db.QueryRowContext(
			env.ctx,
			`SELECT COUNT(*) FROM audit_logs WHERE entity_id = ? AND action = 'proposal.validation_deferred'`,
			proposalID,
		).Scan(&audits); err != nil {
			t.Fatalf("count deferred audits for %q: %v", proposalID, err)
		}
		if audits != 1 {
			t.Errorf("deferred audit rows for %q = %d, want 1", proposalID, audits)
		}
	}
}

func TestMCPProvisionalKnowledgeIsNotProjected(t *testing.T) {
	env := newTestEnv(t)
	taskID := "p8r-provisional-task"
	var started eventOut
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type": "task.started",
		"agent_id":   "agent-mcp",
		"task_id":    taskID,
		"payload":    map[string]any{"title": "Provisional knowledge"},
	}, &started)
	eventID := started.Event.ID

	var experience proposalOut
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Observed provisional knowledge behavior",
		"source_event_ids": []any{eventID},
	}, &experience)
	var memoryOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"proposals": []any{
			memoryProposalPayload(
				"Provisional knowledge must remain outside trusted context.",
				experience.ID,
				eventID,
			),
		},
	}, &memoryOut)
	memoryID := memoryOut.Proposals[0].ID

	var knowledgeOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"proposals": []any{
			map[string]any{
				"type": "knowledge",
				"payload": map[string]any{
					"title":             "Provisional command wiring note",
					"claim":             "Provisional command wiring needs more evidence before projection.",
					"evidence_refs":     []any{"event:" + eventID},
					"source_memory_ids": []any{memoryID},
					"confidence":        0.5,
				},
			},
		},
	}, &knowledgeOut)
	knowledge := knowledgeOut.Proposals[0]
	if knowledge.Status != "accepted" || knowledge.DecisionStatus != "auto_applied" {
		t.Fatalf("provisional knowledge proposal = %+v", knowledge)
	}
	var status string
	if err := env.db.QueryRowContext(env.ctx, `SELECT status FROM knowledge WHERE id = ?`, knowledge.ID).Scan(&status); err != nil {
		t.Fatalf("read provisional knowledge status: %v", err)
	}
	if status != "candidate" {
		t.Fatalf("provisional knowledge status = %q, want candidate", status)
	}

	var projected cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"task_id":          "p8r-provisional-followup",
		"task_description": "Provisional command wiring evidence before projection",
		"limit":            10,
	}, &projected)
	for _, item := range projected.Knowledge {
		if item.KnowledgeID == knowledge.ID {
			t.Fatalf("candidate knowledge %q was projected into trusted context: %+v", knowledge.ID, item)
		}
	}
}

func (e *testEnv) ingestEventWithSource(provider, adapter, agentID, sessionID, taskID string, eventType event.EventType, payload string, occurred time.Time) lifecycle.IngestResult {
	e.t.Helper()
	res, err := e.ingest.Ingest(e.ctx, event.LifecycleEvent{
		Source:     event.EventSource{Provider: provider, Adapter: adapter},
		AgentID:    agentID,
		SessionID:  sessionID,
		TaskID:     taskID,
		EventType:  eventType,
		OccurredAt: occurred,
		Payload:    []byte(payload),
	})
	if err != nil {
		e.t.Fatalf("ingest %s with source %s: %v", eventType, provider, err)
	}
	return res
}
