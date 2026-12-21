package cognitive_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

func approveProposalForP7(t *testing.T, env *testEnv, p governance.CognitiveProposal, actor, note string) cognitive.ReviewResult {
	t.Helper()
	res, err := env.svc.ApproveProposal(context.Background(), p.ID, cognitive.ReviewOptions{Actor: actor, Note: note})
	if errors.Is(err, governance.ErrNotPending) {
		stored, getErr := env.svc.GetProposal(context.Background(), p.ID)
		if getErr != nil {
			t.Fatalf("get automatically accepted %s proposal %s: %v", p.ProposalType, p.ID, getErr)
		}
		if stored.Status == governance.ProposalAccepted {
			entityType, table := phase7EntityForProposal(stored.ProposalType)
			return cognitive.ReviewResult{
				Proposal:   *stored,
				EntityType: entityType,
				EntityID:   proposalEntityID(t, env, p.ID, table),
			}
		}
	}
	if err != nil {
		t.Fatalf("approve %s proposal %s: %v", p.ProposalType, p.ID, err)
	}
	return res
}

func phase7EntityForProposal(typ governance.ProposalType) (governance.EntityType, string) {
	switch typ {
	case governance.ProposalExperience:
		return governance.EntityExperience, "experience"
	case governance.ProposalMemory:
		return governance.EntityMemory, "memory"
	case governance.ProposalKnowledge:
		return governance.EntityKnowledge, "knowledge"
	case governance.ProposalSeed:
		return governance.EntitySeed, "seed"
	case governance.ProposalEvaluation:
		return governance.EntityEvaluation, "evaluation"
	default:
		return "", ""
	}
}

func createProposalWithRefsForP7(t *testing.T, env *testEnv, typ governance.ProposalType, payload any, sourceTaskID string, evidenceRefs []string) governance.CognitiveProposal {
	t.Helper()
	p, err := env.svc.CreateProposal(context.Background(), cognitive.CreateProposalInput{
		Type:         typ,
		Payload:      marshal(t, payload),
		SourceTaskID: sourceTaskID,
		EvidenceRefs: evidenceRefs,
		Actor:        "llm",
		Metadata:     map[string]string{"submitted_via": "test"},
	})
	if err != nil {
		t.Fatalf("create %s proposal: %v", typ, err)
	}
	return p
}

// seedLearningChainForP7 creates and approves the Phase 3 chain: Experience ->
// Memory -> Knowledge -> candidate Seed.
func seedLearningChainForP7(t *testing.T, env *testEnv, seeded seededTask) (string, string, string, string) {
	t.Helper()
	expRes := approveProposalForP7(t, env, env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID), "alice", "experience reviewed")
	memRes := approveProposalForP7(t, env, env.createProposal(governance.ProposalMemory, memoryPayload(expRes.EntityID, seeded.eventIDs[0]), ""), "alice", "memory reviewed")
	knPayload := knowledgePayload(memRes.EntityID)
	knPayload["status"] = "supported"
	knRes := approveProposalForP7(t, env, env.createProposal(governance.ProposalKnowledge, knPayload, ""), "alice", "knowledge reviewed")
	seedPayload := seedPayload(expRes.EntityID, knRes.EntityID)
	seedPayload["applicability"] = "global parser tasks"
	seedRes := approveProposalForP7(t, env, env.createProposal(governance.ProposalSeed, seedPayload, ""), "alice", "candidate reviewed")
	return expRes.EntityID, memRes.EntityID, knRes.EntityID, seedRes.EntityID
}

func ingestP7Task(t *testing.T, env *testEnv, agentID, sessionID string, base time.Time, title, description, prompt string) seededTask {
	t.Helper()
	src := event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"}
	results := make([]lifecycle.IngestResult, 0, 4)
	events := []event.LifecycleEvent{
		{Source: src, AgentID: agentID, SessionID: sessionID, EventType: event.EventSessionStarted, OccurredAt: base, Payload: json.RawMessage(`{}`)},
		{Source: src, AgentID: agentID, SessionID: sessionID, EventType: event.EventTaskStarted, OccurredAt: base.Add(time.Minute), Payload: json.RawMessage(marshal(t, map[string]string{"title": title, "description": description}))},
		{Source: src, AgentID: agentID, SessionID: sessionID, EventType: event.EventPromptSubmitted, OccurredAt: base.Add(2 * time.Minute), Payload: json.RawMessage(marshal(t, map[string]string{"prompt": prompt}))},
	}
	for _, evt := range events {
		res, err := env.ingest.Ingest(context.Background(), evt)
		if err != nil {
			t.Fatalf("ingest %s: %v", evt.EventType, err)
		}
		results = append(results, res)
	}
	taskID := results[1].Event.TaskID
	completed, err := env.ingest.Ingest(context.Background(), event.LifecycleEvent{
		Source: src, AgentID: agentID, SessionID: sessionID, TaskID: taskID,
		EventType: event.EventTaskCompleted, OccurredAt: base.Add(3 * time.Minute),
		Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("ingest task.completed: %v", err)
	}
	return seededTask{taskID: taskID, eventIDs: []string{results[1].Event.ID, results[2].Event.ID, completed.Event.ID}}
}

func TestPhase7EvaluationProposalApprovalAndQueries(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()

	expRes := approveProposalForP7(t, env, env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID), "alice", "ok")
	evalProposal := createProposalWithRefsForP7(t, env, governance.ProposalEvaluation, map[string]any{
		"kind":              "experience",
		"task_id":           seeded.taskID,
		"task_description":  "Investigate issue",
		"context":           "CI parser failure",
		"experience_id":     expRes.EntityID,
		"observed_behavior": "Reproduced the failure before editing",
		"task_outcome":      "Parser tests pass",
		"evidence_refs":     []string{"event:" + seeded.eventIDs[0], "event:" + seeded.eventIDs[0], "experience:" + expRes.EntityID},
		"metadata":          map[string]string{"area": "parser"},
	}, seeded.taskID, []string{"proposal-review:alice"})
	if evalProposal.Status != governance.ProposalAccepted {
		t.Fatalf("evaluation proposal status = %q, want accepted", evalProposal.Status)
	}
	if got := env.count("evaluations"); got != 1 {
		t.Fatalf("evaluations after proposal creation = %d, want 1", got)
	}

	review := approveProposalForP7(t, env, evalProposal, "alice", "evidence reviewed")
	if review.Proposal.Status != governance.ProposalAccepted || review.EntityType != governance.EntityEvaluation || review.EntityID == "" {
		t.Fatalf("review result = %+v", review)
	}
	if got := env.count("evaluations"); got != 1 {
		t.Fatalf("evaluations after approval = %d, want 1", got)
	}

	rec, err := env.svc.GetEvaluation(ctx, review.EntityID)
	if err != nil {
		t.Fatalf("GetEvaluation: %v", err)
	}
	if rec.Kind != evaluation.KindExperience || rec.TaskID != seeded.taskID || rec.ExperienceID != expRes.EntityID {
		t.Errorf("evaluation links = %+v", rec)
	}
	if rec.Conclusion != evaluation.ConclusionInconclusive || rec.CausalStatus != evaluation.CausalNotEstablished {
		t.Errorf("evaluation conservative defaults = %q/%q", rec.Conclusion, rec.CausalStatus)
	}
	if rec.TaskOutcome != "Parser tests pass" || rec.ObservedBehavior != "Reproduced the failure before editing" ||
		rec.TaskDescription != "Investigate issue" || rec.Context != "CI parser failure" {
		t.Errorf("evaluation content = %+v", rec)
	}
	if rec.HasComparison || rec.Comparison != "" || rec.ComparisonTaskID != "" {
		t.Errorf("evaluation comparison fields = %+v", rec)
	}
	if len(rec.EvidenceRefs) != 3 || rec.EvidenceRefs[0] != "event:"+seeded.eventIDs[0] ||
		rec.EvidenceRefs[1] != "experience:"+expRes.EntityID || rec.EvidenceRefs[2] != "proposal-review:alice" {
		t.Errorf("evaluation evidence_refs = %#v", rec.EvidenceRefs)
	}
	if rec.Metadata["area"] != "parser" || rec.CreatedAt.IsZero() {
		t.Errorf("evaluation metadata/created_at = %+v", rec)
	}

	detail, err := env.svc.InspectEvaluation(ctx, review.EntityID)
	if err != nil {
		t.Fatalf("InspectEvaluation: %v", err)
	}
	if len(detail.Transitions) != 1 || detail.Transitions[0].EntityType != governance.EntityEvaluation ||
		detail.Transitions[0].FromStatus != "" || detail.Transitions[0].ToStatus != "created" ||
		detail.Transitions[0].Actor != "runtime" {
		t.Errorf("evaluation transitions = %+v", detail.Transitions)
	}
	if len(detail.AuditLogs) != 1 || detail.AuditLogs[0].Action != "evaluation.created" || detail.AuditLogs[0].Actor != "runtime" {
		t.Errorf("evaluation audit logs = %+v", detail.AuditLogs)
	}

	// Listing and exact filters.
	all, err := env.svc.ListEvaluations(ctx, cognitive.EvaluationFilter{})
	if err != nil || len(all) != 1 || all[0].ID != review.EntityID {
		t.Errorf("ListEvaluations all = %+v, err = %v", all, err)
	}
	for name, filter := range map[string]cognitive.EvaluationFilter{
		"task":       {TaskID: seeded.taskID},
		"experience": {ExperienceID: expRes.EntityID},
		"kind":       {Kind: evaluation.KindExperience},
	} {
		items, err := env.svc.ListEvaluations(ctx, filter)
		if err != nil || len(items) != 1 || items[0].ID != review.EntityID {
			t.Errorf("ListEvaluations %s = %+v, err = %v", name, items, err)
		}
	}
	for name, filter := range map[string]cognitive.EvaluationFilter{
		"other task":  {TaskID: "task-other"},
		"other exp":   {ExperienceID: "exp-other"},
		"other seed":  {SeedID: "seed-other"},
		"other act":   {SeedActivationID: "act-other"},
		"other kind":  {Kind: evaluation.KindSeedContribution},
		"zero limit":  {Limit: -1},
		"large limit": {Limit: 10000},
	} {
		items, err := env.svc.ListEvaluations(ctx, filter)
		if err != nil {
			t.Errorf("ListEvaluations %s error: %v", name, err)
		}
		if name == "zero limit" || name == "large limit" {
			if len(items) != 1 {
				t.Errorf("ListEvaluations %s = %d items, want 1", name, len(items))
			}
			continue
		}
		if len(items) != 0 {
			t.Errorf("ListEvaluations %s = %+v, want none", name, items)
		}
	}
	if _, err := env.svc.ListEvaluations(ctx, cognitive.EvaluationFilter{Kind: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported evaluation kind") {
		t.Errorf("invalid kind filter error = %v", err)
	}
	if _, err := env.svc.GetEvaluation(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("GetEvaluation missing error = %v, want ErrNotFound", err)
	}
	if _, err := env.svc.GetEvaluation(ctx, " "); err == nil || !strings.Contains(err.Error(), "evaluation id is required") {
		t.Errorf("GetEvaluation empty id error = %v", err)
	}
	if _, err := env.svc.InspectEvaluation(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("InspectEvaluation missing error = %v, want ErrNotFound", err)
	}
}

func TestPhase7EvaluationValidationAndReferenceRollback(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()

	base := map[string]any{
		"kind":          "experience",
		"task_id":       seeded.taskID,
		"experience_id": "exp-x",
		"task_outcome":  "done",
		"evidence_refs": []string{"event:evt-1"},
	}
	with := func(mutate func(map[string]any)) map[string]any {
		m := make(map[string]any, len(base))
		for k, v := range base {
			m[k] = v
		}
		mutate(m)
		return m
	}
	cases := []struct {
		name    string
		payload any
		source  string
		want    string
	}{
		{"missing kind", with(func(m map[string]any) { delete(m, "kind") }), seeded.taskID, "unsupported kind"},
		{"invalid kind", with(func(m map[string]any) { m["kind"] = "bogus" }), seeded.taskID, "unsupported kind"},
		{"experience missing id", with(func(m map[string]any) { m["experience_id"] = "" }), seeded.taskID, "experience_id is required"},
		{"seed kind missing activation", map[string]any{"kind": "seed_contribution", "task_id": seeded.taskID, "seed_id": "seed-x", "task_outcome": "done", "evidence_refs": []string{"e"}}, seeded.taskID, "seed_activation_id is required"},
		{"missing outcome", with(func(m map[string]any) { m["task_outcome"] = "" }), seeded.taskID, "task_outcome is required"},
		{"missing evidence", with(func(m map[string]any) { m["evidence_refs"] = []string{} }), seeded.taskID, "evidence_refs must contain"},
		{"comparison conclusion without comparison", with(func(m map[string]any) { m["conclusion"] = "consistent_with_comparison" }), seeded.taskID, "requires a meaningful comparison"},
		{"causal claim rejected", with(func(m map[string]any) { m["causal_status"] = "proven" }), seeded.taskID, "unknown field"},
		{"task mismatch", with(func(m map[string]any) { m["task_id"] = "other-task" }), seeded.taskID, "does not match source_task_id"},
		{"comparison fields without flag", with(func(m map[string]any) { m["comparison"] = "text" }), seeded.taskID, "must be empty when has_comparison is false"},
	}
	beforeProposals := env.count("proposals")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
				Type: governance.ProposalEvaluation, Payload: marshal(t, tc.payload), SourceTaskID: tc.source, Actor: "llm",
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CreateProposal error = %v, want containing %q", err, tc.want)
			}
		})
	}
	if got := env.count("proposals"); got != beforeProposals {
		t.Fatalf("proposals after invalid payloads = %d, want %d", got, beforeProposals)
	}
	if got := env.count("evaluations"); got != 0 {
		t.Fatalf("evaluations after invalid payloads = %d, want 0", got)
	}

	// Rejecting an evaluation proposal records only the review outcome.
	rejectedProposal := createProposalWithRefsForP7(t, env, governance.ProposalEvaluation, base, seeded.taskID, nil)
	rejected, err := env.svc.RejectProposal(ctx, rejectedProposal.ID, cognitive.ReviewOptions{Actor: "alice", Note: "insufficient evidence"})
	if err != nil || rejected.Proposal.Status != governance.ProposalRejected || rejected.Proposal.ReviewedAt == nil {
		t.Fatalf("reject evaluation proposal = %+v, err = %v", rejected, err)
	}
	if got := env.count("evaluations"); got != 0 {
		t.Fatalf("evaluations after rejecting proposal = %d, want 0", got)
	}

	// References are checked only at approval; a missing Experience rolls the
	// whole approval back, leaving the proposal pending and creating nothing.
	missingExp := createProposalWithRefsForP7(t, env, governance.ProposalEvaluation, base, seeded.taskID, nil)
	if _, err := env.svc.ApproveProposal(ctx, missingExp.ID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Fatalf("approve missing experience error = %v, want ErrNotFound", err)
	}
	stored, err := env.svc.GetProposal(ctx, missingExp.ID)
	if err != nil || stored.Status != governance.ProposalPending || stored.ReviewedAt != nil {
		t.Errorf("proposal after rolled-back approval = %+v, err = %v", stored, err)
	}
	if got := env.count("evaluations"); got != 0 {
		t.Errorf("evaluations after rolled-back approval = %d, want 0", got)
	}
	if got := countTransitionsForEvaluationPlaceholder(t, env); got != 0 {
		t.Errorf("evaluation transitions after rollback attempted approval = %d, want 0", got)
	}
	if got := countAuditForEvaluationPlaceholder(t, env); got != 0 {
		t.Errorf("evaluation audits after rollback attempted approval = %d, want 0", got)
	}
}

func countTransitionsForEvaluationPlaceholder(t *testing.T, env *testEnv) int {
	t.Helper()
	var n int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM cognitive_transitions WHERE entity_type = 'evaluation'`).Scan(&n); err != nil {
		t.Fatalf("count evaluation transitions: %v", err)
	}
	return n
}

func countAuditForEvaluationPlaceholder(t *testing.T, env *testEnv) int {
	t.Helper()
	var n int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE entity_type = 'evaluation'`).Scan(&n); err != nil {
		t.Fatalf("count evaluation audits: %v", err)
	}
	return n
}

func TestPhase7SeedAdoptionRejectRetireAndGovernance(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	expID, _, knID, seedID := seedLearningChainForP7(t, env, seeded)

	// The approved Seed proposal creates a candidate only.
	candidateDetail, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("InspectSeed candidate: %v", err)
	}
	candidate := candidateDetail.Seed
	if candidate.Status != seed.StatusCandidate {
		t.Fatalf("seed status = %q, want candidate", candidate.Status)
	}
	originalStrength, originalConfidence, originalMaturity := candidate.Strength, candidate.Confidence, candidate.Maturity

	// A candidate Seed is never active: context projection ignores it and
	// records no activation.
	beforeCtx, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID: seeded.taskID, TaskDescription: "Parser implementation tasks: parser tests fail escaped quotes",
		AgentID: "agent-1", SessionID: "session-1",
	})
	if err != nil {
		t.Fatalf("BuildContext before adoption: %v", err)
	}
	if len(beforeCtx.Seeds) != 0 {
		t.Fatalf("candidate seed projected before adoption: %+v", beforeCtx.Seeds)
	}
	if got := env.count("seed_activations"); got != 0 {
		t.Fatalf("activations before adoption = %d, want 0", got)
	}
	if len(beforeCtx.Memories) == 0 || len(beforeCtx.Knowledge) == 0 {
		t.Fatalf("pre-adoption context missing memory/knowledge: %+v", beforeCtx)
	}

	// Adoption moves candidate -> validated -> active in one transaction.
	detail, err := env.svc.AdoptSeed(ctx, seedID, cognitive.ReviewOptions{Actor: "alice", Note: "evidence supports adoption"})
	if err != nil {
		t.Fatalf("AdoptSeed: %v", err)
	}
	if detail.Seed.Status != seed.StatusActive || !detail.Seed.UpdatedAt.After(candidate.UpdatedAt) {
		t.Errorf("adopted seed = %+v", detail.Seed)
	}
	if detail.Seed.Strength != originalStrength || detail.Seed.Confidence != originalConfidence || detail.Seed.Maturity != originalMaturity {
		t.Errorf("adoption changed seed scores: %+v", detail.Seed)
	}
	if len(detail.Seed.SourceExperienceIDs) != 1 || detail.Seed.SourceExperienceIDs[0] != expID ||
		len(detail.Seed.SourceKnowledgeIDs) != 1 || detail.Seed.SourceKnowledgeIDs[0] != knID {
		t.Errorf("adoption changed seed provenance: %+v", detail.Seed)
	}
	if len(detail.Transitions) != 3 ||
		detail.Transitions[0].ToStatus != "candidate" || detail.Transitions[0].Trigger != "proposal.approved" ||
		detail.Transitions[1].FromStatus != "candidate" || detail.Transitions[1].ToStatus != "validated" ||
		detail.Transitions[2].FromStatus != "validated" || detail.Transitions[2].ToStatus != "active" ||
		detail.Transitions[1].Trigger != "seed.adopted" || detail.Transitions[2].Trigger != "seed.adopted" ||
		detail.Transitions[1].Actor != "alice" || detail.Transitions[2].Actor != "alice" {
		t.Errorf("adoption transitions = %+v", detail.Transitions)
	}
	if len(detail.AuditLogs) != 2 || detail.AuditLogs[0].Action != "seed.created" ||
		detail.AuditLogs[1].Action != "seed.adopted" || detail.AuditLogs[1].Actor != "alice" {
		t.Errorf("adoption audit logs = %+v", detail.AuditLogs)
	}

	// Repeated adoption is rejected explicitly and leaves everything unchanged.
	if _, err := env.svc.AdoptSeed(ctx, seedID, cognitive.ReviewOptions{Actor: "bob"}); !errors.Is(err, seed.ErrInvalidTransition) || !strings.Contains(err.Error(), "only candidate seeds can be adopted") {
		t.Errorf("repeated adoption error = %v, want invalid transition", err)
	}
	afterRepeat, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("InspectSeed after repeat: %v", err)
	}
	if afterRepeat.Seed.Status != seed.StatusActive || len(afterRepeat.Transitions) != 3 || len(afterRepeat.AuditLogs) != 2 {
		t.Errorf("repeat adoption changed history: %+v", afterRepeat)
	}
	if _, err := env.svc.AdoptSeed(ctx, "missing-seed", cognitive.ReviewOptions{}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("adopt missing error = %v, want ErrNotFound", err)
	}
	if _, err := env.svc.AdoptSeed(ctx, " ", cognitive.ReviewOptions{}); err == nil || !strings.Contains(err.Error(), "seed id is required") {
		t.Errorf("adopt empty id error = %v", err)
	}

	// Now the active Seed is projected and its activation recorded independently.
	afterCtx, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID: seeded.taskID, TaskDescription: "Parser implementation tasks: parser tests fail escaped quotes",
		AgentID: "agent-1", SessionID: "session-1",
	})
	if err != nil {
		t.Fatalf("BuildContext after adoption: %v", err)
	}
	if len(afterCtx.Seeds) != 1 || afterCtx.Seeds[0].SeedID != seedID || afterCtx.Seeds[0].ActivationID == "" {
		t.Fatalf("active seed not projected after adoption: %+v", afterCtx.Seeds)
	}
	activations, err := env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: seedID, TaskID: seeded.taskID})
	if err != nil || len(activations) != 1 || activations[0].ID != afterCtx.Seeds[0].ActivationID {
		t.Errorf("activations after adoption = %+v, err = %v", activations, err)
	}
	storedActiveDetail, err := env.svc.InspectSeed(ctx, seedID)
	storedActive := storedActiveDetail.Seed
	if err != nil || storedActive.Status != seed.StatusActive || storedActive.Strength != originalStrength ||
		storedActive.Confidence != originalConfidence || storedActive.Maturity != originalMaturity {
		t.Errorf("seed mutated by activation: %+v, err = %v", storedActive, err)
	}

	// Rejecting a candidate Seed deprecates it without activation; only
	// candidate Seeds can be rejected.
	seed2 := approveProposalForP7(t, env, env.createProposal(governance.ProposalSeed, map[string]any{
		"name": "Second candidate", "description": "Second candidate description",
		"disposition": "Second disposition", "applicability": "parser",
		"origin_type": "experience", "source_experience_ids": []string{expID},
		"strength": 0.4, "confidence": 0.4, "maturity": 0.2,
	}, ""), "alice", "second candidate")
	rejected, err := env.svc.RejectSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "bob", Note: "not supported enough"})
	if err != nil {
		t.Fatalf("RejectSeed: %v", err)
	}
	if rejected.Seed.Status != seed.StatusDeprecated || len(rejected.Transitions) != 2 ||
		rejected.Transitions[1].FromStatus != "candidate" || rejected.Transitions[1].ToStatus != "deprecated" ||
		rejected.Transitions[1].Trigger != "seed.rejected" || len(rejected.AuditLogs) != 2 ||
		rejected.AuditLogs[1].Action != "seed.rejected" {
		t.Errorf("rejected seed detail = %+v", rejected)
	}
	if _, err := env.svc.AdoptSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Errorf("adopting rejected seed error = %v, want invalid transition", err)
	}
	if _, err := env.svc.RejectSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, seed.ErrInvalidTransition) || !strings.Contains(err.Error(), "only candidate seeds can be rejected") {
		t.Errorf("repeated rejection error = %v, want invalid transition", err)
	}
	if _, err := env.svc.RejectSeed(ctx, seedID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Errorf("rejecting active seed error = %v, want invalid transition", err)
	}
	retired2, err := env.svc.RetireSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "bob", Note: "withdrawn"})
	if err != nil || retired2.Seed.Status != seed.StatusRetired || len(retired2.Transitions) != 3 ||
		retired2.Transitions[2].FromStatus != "deprecated" || retired2.Transitions[2].ToStatus != "retired" ||
		len(retired2.AuditLogs) != 3 || retired2.AuditLogs[2].Action != "seed.retired" {
		t.Errorf("retired rejected seed = %+v, err = %v", retired2, err)
	}
	if _, err := env.svc.RetireSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "bob"}); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Fatalf("repeated retire error = %v, want invalid transition", err)
	}
	if _, err := env.svc.AdoptSeed(ctx, seed2.EntityID, cognitive.ReviewOptions{Actor: "alice"}); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Errorf("adopting retired seed error = %v, want invalid transition", err)
	}

	// Retiring the active Seed withdraws it from later context projection;
	// previously recorded activations remain untouched history.
	if _, err := env.svc.RetireSeed(ctx, seedID, cognitive.ReviewOptions{Actor: "carol", Note: "superseded"}); err != nil {
		t.Fatalf("RetireSeed active: %v", err)
	}
	activationsBefore, err := env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: seedID})
	if err != nil {
		t.Fatalf("ListActivations: %v", err)
	}
	retiredCtx, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID: seeded.taskID, TaskDescription: "Parser implementation tasks: parser tests fail escaped quotes",
	})
	if err != nil {
		t.Fatalf("BuildContext after retire: %v", err)
	}
	if len(retiredCtx.Seeds) != 0 {
		t.Errorf("retired seed still projected: %+v", retiredCtx.Seeds)
	}
	activationsAfter, err := env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: seedID})
	if err != nil || len(activationsAfter) != len(activationsBefore) {
		t.Errorf("retiring changed activation history: before=%d after=%d err=%v", len(activationsBefore), len(activationsAfter), err)
	}
	if _, err := env.svc.RetireSeed(ctx, seedID, cognitive.ReviewOptions{}); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Errorf("repeated retire active seed error = %v, want invalid transition", err)
	}
	if _, err := env.svc.RejectSeed(ctx, "missing-seed", cognitive.ReviewOptions{}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("reject missing seed error = %v, want ErrNotFound", err)
	}
	if _, err := env.svc.RetireSeed(ctx, "missing-seed", cognitive.ReviewOptions{}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("retire missing seed error = %v, want ErrNotFound", err)
	}

	// Concurrent adoption of the same candidate: exactly one wins.
	seed3 := approveProposalForP7(t, env, env.createProposal(governance.ProposalSeed, map[string]any{
		"name": "Concurrent candidate", "description": "Concurrent adoption",
		"disposition": "Concurrent disposition", "origin_type": "experience",
		"source_experience_ids": []string{expID}, "strength": 0.3, "confidence": 0.3, "maturity": 0.3,
	}, ""), "alice", "candidate")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.svc.AdoptSeed(ctx, seed3.EntityID, cognitive.ReviewOptions{Actor: "alice"})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	var successes, failures int
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		failures++
		if !errors.Is(err, seed.ErrInvalidTransition) {
			t.Errorf("concurrent adoption error = %v, want invalid transition", err)
		}
	}
	if successes != 1 || failures != 1 {
		t.Errorf("concurrent adoption results: successes=%d failures=%d, want 1/1", successes, failures)
	}
	concurrentDetail, err := env.svc.InspectSeed(ctx, seed3.EntityID)
	if err != nil {
		t.Fatalf("InspectSeed concurrent: %v", err)
	}
	if concurrentDetail.Seed.Status != seed.StatusActive || len(concurrentDetail.Transitions) != 3 || len(concurrentDetail.AuditLogs) != 2 {
		t.Errorf("concurrent adoption history = %+v", concurrentDetail)
	}
}

func TestPhase7SeedContributionEvaluationRequiresMatchingActivation(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	taskA := env.seedTask()
	expID, _, _, seedID := seedLearningChainForP7(t, env, taskA)
	if _, err := env.svc.AdoptSeed(ctx, seedID, cognitive.ReviewOptions{Actor: "alice"}); err != nil {
		t.Fatalf("AdoptSeed: %v", err)
	}

	baseB := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	taskB := ingestP7Task(t, env, "agent-1", "session-2", baseB, "Fix parser regression", "Parser implementation tasks regression", "fix parser regression")
	if taskB.taskID == taskA.taskID || len(taskB.eventIDs) == 0 {
		t.Fatalf("task B not distinct: %+v", taskB)
	}
	ctxB, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID: taskB.taskID, TaskDescription: "Parser implementation tasks regression: parser tests fail escaped quotes",
		AgentID: "agent-1", SessionID: "session-2",
	})
	if err != nil {
		t.Fatalf("BuildContext task B: %v", err)
	}
	if len(ctxB.Seeds) != 1 || ctxB.Seeds[0].SeedID != seedID || ctxB.Seeds[0].ActivationID == "" {
		t.Fatalf("task B seed projection = %+v", ctxB.Seeds)
	}
	activationID := ctxB.Seeds[0].ActivationID
	seedBeforeDetail, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("InspectSeed before evaluation: %v", err)
	}
	seedBefore := seedBeforeDetail.Seed
	activationsBefore, err := env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: seedID})
	if err != nil || len(activationsBefore) != 1 {
		t.Fatalf("activations before evaluation = %+v, err = %v", activationsBefore, err)
	}

	// A Seed contribution evaluation with a comparison against Task A (run
	// before adoption) links the independent activation record.
	payload := map[string]any{
		"kind":               "seed_contribution",
		"task_id":            taskB.taskID,
		"task_description":   "Fix parser regression",
		"context":            "New session after Seed adoption",
		"experience_id":      expID,
		"seed_id":            seedID,
		"seed_activation_id": activationID,
		"observed_behavior":  "Agent inspected parser edge cases before editing",
		"task_outcome":       "Regression fixed and parser tests pass",
		"evidence_refs":      []string{"event:" + taskB.eventIDs[0], "activation:" + activationID},
		"has_comparison":     true,
		"comparison":         "Task A ran before Seed adoption; Task B ran after adoption in a new session",
		"comparison_task_id": taskA.taskID,
		"conclusion":         "consistent_with_comparison",
	}
	evalProposal := createProposalWithRefsForP7(t, env, governance.ProposalEvaluation, payload, taskB.taskID, nil)
	review := approveProposalForP7(t, env, evalProposal, "alice", "comparison reviewed")
	rec, err := env.svc.GetEvaluation(ctx, review.EntityID)
	if err != nil {
		t.Fatalf("GetEvaluation: %v", err)
	}
	if rec.Kind != evaluation.KindSeedContribution || rec.SeedID != seedID || rec.SeedActivationID != activationID ||
		rec.TaskID != taskB.taskID || !rec.HasComparison || rec.ComparisonTaskID != taskA.taskID ||
		rec.Conclusion != evaluation.ConclusionConsistentWithComparison || rec.CausalStatus != evaluation.CausalNotEstablished {
		t.Errorf("seed contribution evaluation = %+v", rec)
	}
	if !strings.Contains(rec.Comparison, "Task A ran before Seed adoption") {
		t.Errorf("comparison detail = %q", rec.Comparison)
	}

	// Evaluation never mutates the activation record or the Seed row.
	activationsAfter, err := env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: seedID})
	if err != nil || len(activationsAfter) != 1 {
		t.Fatalf("activations after evaluation = %+v, err = %v", activationsAfter, err)
	}
	if activationsAfter[0].ID != activationsBefore[0].ID || activationsAfter[0].Relevance != activationsBefore[0].Relevance ||
		activationsAfter[0].Activation != activationsBefore[0].Activation || activationsAfter[0].TaskID != taskB.taskID {
		t.Errorf("evaluation mutated activation: before=%+v after=%+v", activationsBefore[0], activationsAfter[0])
	}
	seedAfterDetail, err := env.svc.InspectSeed(ctx, seedID)
	seedAfter := seedAfterDetail.Seed
	if err != nil || seedAfter.Status != seedBefore.Status || seedAfter.Strength != seedBefore.Strength ||
		seedAfter.Confidence != seedBefore.Confidence || seedAfter.Maturity != seedBefore.Maturity ||
		!seedAfter.UpdatedAt.Equal(seedBefore.UpdatedAt) {
		t.Errorf("evaluation mutated seed: before=%+v after=%+v err=%v", seedBefore, seedAfter, err)
	}

	// Activation/task/seed mismatches and missing references are rejected at
	// approval and roll back completely.
	seed2 := approveProposalForP7(t, env, env.createProposal(governance.ProposalSeed, map[string]any{
		"name": "Another seed", "description": "Another seed description",
		"disposition": "Another disposition", "origin_type": "experience",
		"source_experience_ids": []string{expID}, "strength": 0.3, "confidence": 0.3, "maturity": 0.3,
	}, ""), "alice", "seed2")

	beforeEvals := env.count("evaluations")
	badCases := []struct {
		name    string
		payload map[string]any
		source  string
		wantErr error
		wantSub string
	}{
		{
			name: "activation belongs to another task",
			payload: func() map[string]any {
				m := cloneMap(payload)
				m["task_id"] = taskA.taskID
				m["comparison_task_id"] = taskB.taskID
				return m
			}(),
			source: taskA.taskID, wantErr: cognitive.ErrInvalidReference, wantSub: "belongs to task",
		},
		{
			name: "activation belongs to another seed",
			payload: func() map[string]any {
				m := cloneMap(payload)
				m["seed_id"] = seed2.EntityID
				return m
			}(),
			source: taskB.taskID, wantErr: cognitive.ErrInvalidReference, wantSub: "belongs to seed",
		},
		{
			name: "missing activation",
			payload: func() map[string]any {
				m := cloneMap(payload)
				m["seed_activation_id"] = "missing-activation"
				return m
			}(),
			source: taskB.taskID, wantErr: cognitive.ErrNotFound,
		},
		{
			name: "missing comparison task",
			payload: func() map[string]any {
				m := cloneMap(payload)
				m["comparison_task_id"] = "missing-task"
				return m
			}(),
			source: taskB.taskID, wantErr: cognitive.ErrNotFound,
		},
		{
			name: "missing seed",
			payload: func() map[string]any {
				m := cloneMap(payload)
				m["seed_id"] = "missing-seed"
				return m
			}(),
			source: taskB.taskID, wantErr: cognitive.ErrNotFound,
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			p := createProposalWithRefsForP7(t, env, governance.ProposalEvaluation, tc.payload, tc.source, nil)
			_, err := env.svc.ApproveProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "alice"})
			if !errors.Is(err, tc.wantErr) || (tc.wantSub != "" && !strings.Contains(err.Error(), tc.wantSub)) {
				t.Fatalf("approval error = %v, want %v containing %q", err, tc.wantErr, tc.wantSub)
			}
			stored, gerr := env.svc.GetProposal(ctx, p.ID)
			if gerr != nil || stored.Status != governance.ProposalPending {
				t.Errorf("proposal after rejected approval = %+v, err = %v", stored, gerr)
			}
		})
	}
	if got := env.count("evaluations"); got != beforeEvals {
		t.Errorf("evaluations after rejected approvals = %d, want %d", got, beforeEvals)
	}
	if got := env.count("seed_activations"); got != 1 {
		t.Errorf("activations after rejected approvals = %d, want 1", got)
	}
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		if slice, ok := v.([]string); ok {
			out[k] = append([]string(nil), slice...)
			continue
		}
		out[k] = v
	}
	return out
}
