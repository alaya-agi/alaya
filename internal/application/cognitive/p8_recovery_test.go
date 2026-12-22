package cognitive_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
)

func TestWrongIDTypesStayPendingWithTypedValidationErrors(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()

	// A Task ID is not an Event ID.
	wrongEvent := env.createProposal(governance.ProposalExperience, map[string]any{
		"task_id":          seeded.taskID,
		"summary":          "Task ID used as an Event ID",
		"source_event_ids": []string{seeded.taskID},
		"confidence":       0.8,
	}, seeded.taskID)
	if wrongEvent.Status != governance.ProposalPending ||
		wrongEvent.Metadata["decision_status"] != "deferred" ||
		!strings.Contains(wrongEvent.Metadata["decision_reason"], "expected an Event ID") ||
		!strings.Contains(wrongEvent.Metadata["decision_reason"], "Task IDs") {
		t.Fatalf("wrong Event ID proposal = %+v", wrongEvent)
	}
	if got := env.count("experiences"); got != 0 {
		t.Fatalf("wrong Event ID created %d Experience rows, want 0", got)
	}
	if _, err := env.svc.ApproveProposal(ctx, wrongEvent.ID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, cognitive.ErrNotFound) ||
		!strings.Contains(err.Error(), "expected an Event ID") {
		t.Fatalf("approve wrong Event ID error = %v, want ErrNotFound with Event ID expectation", err)
	}

	// An Event ID is not an Experience ID.
	wrongExperience := env.createProposal(governance.ProposalMemory, memoryPayload(seeded.eventIDs[0], seeded.eventIDs[0]), seeded.taskID)
	if wrongExperience.Status != governance.ProposalPending ||
		wrongExperience.Metadata["decision_status"] != "deferred" ||
		!strings.Contains(wrongExperience.Metadata["decision_reason"], "expected an Experience ID") ||
		!strings.Contains(wrongExperience.Metadata["decision_reason"], "Event IDs") {
		t.Fatalf("wrong Experience ID proposal = %+v", wrongExperience)
	}
	if got := env.count("memories"); got != 0 {
		t.Fatalf("wrong Experience ID created %d Memory rows, want 0", got)
	}
	if _, err := env.svc.ApproveProposal(ctx, wrongExperience.ID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, cognitive.ErrNotFound) ||
		!strings.Contains(err.Error(), "expected an Experience ID") {
		t.Fatalf("approve wrong Experience ID error = %v, want ErrNotFound with Experience ID expectation", err)
	}
}
