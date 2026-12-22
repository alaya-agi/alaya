package mcp_test

import (
	"fmt"
	"testing"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	mcpserver "github.com/alaya-agi/alaya/internal/integration/mcp"
)

func TestMCPReturnedProposalIDsAreReusableAsEntityIDs(t *testing.T) {
	env := newTestEnv(t)
	taskID := "task-id-chain"

	eventIDs := make([]string, 2)
	for i := range eventIDs {
		var submitted eventOut
		env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
			"event_type":      "task.completed",
			"agent_id":        "agent-mcp",
			"task_id":         taskID,
			"payload":         map[string]any{"step": i},
			"idempotency_key": fmt.Sprintf("id-chain-event-%d", i),
		}, &submitted)
		eventIDs[i] = submitted.Event.ID
	}

	experiences := make([]proposalOut, 2)
	for i, eventID := range eventIDs {
		env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
			"task_id":          taskID,
			"summary":          fmt.Sprintf("Validated change %d", i),
			"evidence_refs":    []any{eventID},
			"source_event_ids": []any{eventID},
			"confidence":       0.9,
		}, &experiences[i])
		if experiences[i].Status != "accepted" {
			t.Fatalf("experience %d status = %q, want accepted", i, experiences[i].Status)
		}
		if got := env.countByID("experiences", experiences[i].ID); got != 1 {
			t.Fatalf("experience entity id %q rows = %d, want 1", experiences[i].ID, got)
		}
	}

	memoriesOut := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "ID chaining memories",
		"proposals": []any{
			memoryProposalPayload("First validated change", experiences[0].ID, eventIDs[0]),
			memoryProposalPayload("Second validated change", experiences[1].ID, eventIDs[1]),
		},
	}, &memoriesOut)
	if memoriesOut.Status != "accepted" || len(memoriesOut.Proposals) != 2 {
		t.Fatalf("memory proposals output = %+v", memoriesOut)
	}
	for i, proposal := range memoriesOut.Proposals {
		if proposal.Status != "accepted" {
			t.Fatalf("memory proposal %d status = %q, want accepted", i, proposal.Status)
		}
		if got := env.countByID("memories", proposal.ID); got != 1 {
			t.Fatalf("memory entity id %q rows = %d, want 1", proposal.ID, got)
		}
	}

	knowledgeOut := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "ID chaining knowledge",
		"proposals": []any{
			knowledgeProposalPayload("Proposal IDs identify created entities", memoriesOut.Proposals[0].ID, eventIDs[0]),
			knowledgeProposalPayload("Knowledge IDs can back Seed provenance", memoriesOut.Proposals[1].ID, eventIDs[1]),
		},
	}, &knowledgeOut)
	if knowledgeOut.Status != "accepted" || len(knowledgeOut.Proposals) != 2 {
		t.Fatalf("knowledge proposals output = %+v", knowledgeOut)
	}
	for i, proposal := range knowledgeOut.Proposals {
		if proposal.Status != "accepted" {
			t.Fatalf("knowledge proposal %d status = %q, want accepted", i, proposal.Status)
		}
		var status string
		if err := env.db.QueryRowContext(env.ctx, `SELECT status FROM knowledge WHERE id = ?`, proposal.ID).Scan(&status); err != nil {
			t.Fatalf("knowledge entity id %q: %v", proposal.ID, err)
		}
		if status != "supported" {
			t.Fatalf("knowledge entity %q status = %q, want supported", proposal.ID, status)
		}
	}

	seedOut := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "ID chaining seed",
		"proposals": []any{
			seedProposalPayload(
				"Check command wiring before editing",
				"Existing command wiring and tests should be inspected before lifecycle changes.",
				"Proposal changes to lifecycle commands",
				0.6,
				0.8,
				0.4,
				[]any{knowledgeOut.Proposals[0].ID, knowledgeOut.Proposals[1].ID},
			),
		},
	}, &seedOut)
	if seedOut.Status != "accepted" || len(seedOut.Proposals) != 1 {
		t.Fatalf("seed proposal output = %+v", seedOut)
	}
	seedID := seedOut.Proposals[0].ID
	var seedStatus string
	if err := env.db.QueryRowContext(env.ctx, `SELECT status FROM seeds WHERE id = ?`, seedID).Scan(&seedStatus); err != nil {
		t.Fatalf("seed entity id %q: %v", seedID, err)
	}
	if seedStatus != "active" {
		t.Fatalf("seed entity %q status = %q, want active", seedID, seedStatus)
	}

	pendingOut := proposeLearningOut{}
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "ID chaining pending seed",
		"proposals": []any{
			seedProposalPayload(
				"Review lifecycle transition tests",
				"Low-confidence candidate retained for human review.",
				"Lifecycle command review",
				0.5,
				0.3,
				0.3,
				[]any{knowledgeOut.Proposals[0].ID, knowledgeOut.Proposals[1].ID},
			),
		},
	}, &pendingOut)
	if pendingOut.Status != "pending" || len(pendingOut.Proposals) != 1 {
		t.Fatalf("pending seed output = %+v", pendingOut)
	}
	pendingID := pendingOut.Proposals[0].ID
	if got := env.countByID("seeds", pendingID); got != 0 {
		t.Fatalf("pending seed rows = %d, want 0 before approval", got)
	}
	review, err := env.cog.ApproveProposal(env.ctx, pendingID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil {
		t.Fatalf("approve pending seed: %v", err)
	}
	if review.EntityID != pendingID {
		t.Fatalf("approved entity id = %q, want proposal id %q", review.EntityID, pendingID)
	}
	if err := env.db.QueryRowContext(env.ctx, `SELECT status FROM seeds WHERE id = ?`, pendingID).Scan(&seedStatus); err != nil {
		t.Fatalf("approved seed entity id %q: %v", pendingID, err)
	}
	if seedStatus != "candidate" {
		t.Fatalf("approved seed status = %q, want candidate", seedStatus)
	}
}

func TestMCPGeneratedTaskIDIsReusedAcrossCognitiveCalls(t *testing.T) {
	env := newTestEnv(t)
	const sessionID = "session-generated-task"
	const description = "generated task identifier cognitive chain"

	var initial cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"agent_id":         "agent-mcp",
		"session_id":       sessionID,
		"task_description": description,
	}, &initial)
	requireUUIDv4(t, initial.TaskID)
	taskID := initial.TaskID
	if taskID == sessionID {
		t.Fatalf("generated task_id incorrectly used session_id %q", sessionID)
	}

	var reused cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"agent_id":         "agent-mcp",
		"session_id":       sessionID,
		"task_id":          taskID,
		"task_description": description,
	}, &reused)
	if reused.TaskID != taskID {
		t.Fatalf("reused context task_id = %q, want %q", reused.TaskID, taskID)
	}

	var submitted eventOut
	env.callOK(mcpserver.ToolSubmitEvent, map[string]any{
		"event_type":      "task.started",
		"agent_id":        "agent-mcp",
		"session_id":      sessionID,
		"task_id":         taskID,
		"payload":         map[string]any{"title": "Generated Task ID chain", "description": description},
		"idempotency_key": "generated-task-id-chain-start",
	}, &submitted)
	eventID := submitted.Event.ID
	if eventID == "" || eventID == taskID || submitted.Event.TaskID != taskID || submitted.Correlation.TaskID != taskID {
		t.Fatalf("event identity = %+v", submitted)
	}

	var experience proposalOut
	env.callOK(mcpserver.ToolSubmitExperience, map[string]any{
		"task_id":          taskID,
		"summary":          "Generated task ID was reused across Event, Experience and Proposal",
		"source_event_ids": []any{eventID},
		"confidence":       0.9,
	}, &experience)
	if experience.Status != "accepted" || experience.SourceTaskID != taskID ||
		experience.ID == "" || experience.ID == taskID || experience.ID == eventID {
		t.Fatalf("experience = %+v", experience)
	}

	var memoryOut proposeLearningOut
	env.callOK(mcpserver.ToolProposeLearning, map[string]any{
		"task_id": taskID,
		"summary": "Generated task ID chain memory",
		"proposals": []any{
			memoryProposalPayload(
				"generated task identifier cognitive chain verified with one Task ID",
				experience.ID,
				eventID,
			),
		},
	}, &memoryOut)
	if memoryOut.Status != "accepted" || memoryOut.TaskID != taskID || len(memoryOut.Proposals) != 1 {
		t.Fatalf("memory proposal = %+v", memoryOut)
	}
	memory := memoryOut.Proposals[0]
	if memory.Status != "accepted" || memory.SourceTaskID != taskID || memory.ID == taskID || memory.ID == experience.ID {
		t.Fatalf("memory proposal identity = %+v", memory)
	}
	if got := env.countByID("tasks", taskID); got != 1 {
		t.Fatalf("task rows for %q = %d, want 1", taskID, got)
	}

	var followup cogcontext.CognitiveContext
	env.callOK(mcpserver.ToolGetContext, map[string]any{
		"agent_id":         "agent-mcp",
		"session_id":       sessionID,
		"task_id":          taskID,
		"task_description": description,
	}, &followup)
	if followup.TaskID != taskID {
		t.Fatalf("follow-up context task_id = %q, want %q", followup.TaskID, taskID)
	}
	foundMemory := false
	for _, item := range followup.Memories {
		if item.MemoryID == memory.ID {
			foundMemory = true
			break
		}
	}
	if !foundMemory {
		t.Fatalf("accepted memory %q missing from generated-task follow-up context", memory.ID)
	}
}

func (e *testEnv) countByID(table, id string) int {
	e.t.Helper()
	var count int
	if err := e.db.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM "+table+" WHERE id = ?", id).Scan(&count); err != nil {
		e.t.Fatalf("count %s by id %q: %v", table, id, err)
	}
	return count
}

func memoryProposalPayload(content, experienceID, eventID string) map[string]any {
	return map[string]any{
		"type": "memory",
		"payload": map[string]any{
			"memory_type":           "procedural",
			"content":               content,
			"summary":               content,
			"source_experience_ids": []any{experienceID},
			"source_event_ids":      []any{eventID},
			"tags":                  []any{"id-chain"},
		},
	}
}

func knowledgeProposalPayload(title, memoryID, eventID string) map[string]any {
	return map[string]any{
		"type": "knowledge",
		"payload": map[string]any{
			"title":             title,
			"claim":             title,
			"evidence_refs":     []any{"event:" + eventID},
			"source_memory_ids": []any{memoryID},
			"confidence":        0.9,
		},
	}
}

func seedProposalPayload(name, description, applicability string, strength, confidence, maturity float64, knowledgeIDs []any) map[string]any {
	return map[string]any{
		"type": "seed",
		"payload": map[string]any{
			"name":                 name,
			"description":          description,
			"disposition":          "Inspect existing wiring and tests before editing commands.",
			"applicability":        applicability,
			"expected_effect":      "Fewer regressions in command behavior",
			"origin_type":          "knowledge",
			"source_knowledge_ids": knowledgeIDs,
			"strength":             strength,
			"confidence":           confidence,
			"maturity":             maturity,
		},
	}
}
