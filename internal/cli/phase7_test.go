package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// TestPhase7TaskAToTaskBLearningLoopEndToEnd is the Phase 7 acceptance test:
// Task A events -> Experience -> evaluation/memory/knowledge/seed proposals ->
// governed approvals -> human Seed adoption -> Task B in a new session
// retrieves history, receives the adopted Seed in its context, records an
// activation independently from a later contribution evaluation, and keeps
// every state change auditable.
func TestPhase7TaskAToTaskBLearningLoopEndToEnd(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase7-e2e")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	approveCLI := func(p governance.CognitiveProposal) cognitive.ReviewResult {
		t.Helper()
		res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", p.ID, "--actor", "alice", "--note", "reviewed", "--json")
		if res.err != nil {
			t.Fatalf("approve %s proposal %s: %v\nstderr: %s", p.ProposalType, p.ID, res.err, res.stderr)
		}
		return decodeJSON[cognitive.ReviewResult](t, "approve "+string(p.ProposalType), res.stdout)
	}

	// --- Task A in session-A -------------------------------------------------
	baseA := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	srcA := event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"}
	taskAEvents := ingestForTest(t, sandbox, home,
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-A", EventType: event.EventSessionStarted, OccurredAt: baseA, Payload: json.RawMessage(`{}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-A", EventType: event.EventTaskStarted, OccurredAt: baseA.Add(time.Minute), Payload: json.RawMessage(`{"title":"Fix JSON parser escaped quotes bug","description":"JSON parser escaped quotes bug in production"}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-A", EventType: event.EventPromptSubmitted, OccurredAt: baseA.Add(2 * time.Minute), Payload: json.RawMessage(`{"prompt":"fix JSON parser escaped quotes bug"}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-A", EventType: event.EventTaskCompleted, OccurredAt: baseA.Add(3 * time.Minute), Payload: json.RawMessage(`{}`)},
	)
	taskAID := taskAEvents[1].Event.TaskID
	eventAID := taskAEvents[2].Event.ID

	expA := approveCLI(createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
		"task_id":          taskAID,
		"summary":          "Fixed JSON parser escaped-quotes failure",
		"situation":        "JSON parser failed on escaped quotes",
		"actions":          []string{"reproduced with escaped quote input", "patched parser"},
		"outcome":          "Parser tests pass",
		"lessons":          []string{"escape quotes before parsing JSON"},
		"evidence_refs":    []string{"event:" + eventAID},
		"source_event_ids": []string{eventAID},
		"confidence":       0.85,
	}, taskAID))
	expAID := expA.EntityID

	// Experience evaluation (proposal -> human approval -> immutable record).
	evalAProposal := createProposalForCLITest(t, sandbox, home, governance.ProposalEvaluation, map[string]any{
		"kind":              "experience",
		"task_id":           taskAID,
		"task_description":  "JSON parser escaped quotes bug",
		"context":           "CI failing parser test",
		"experience_id":     expAID,
		"observed_behavior": "Reproduced the escaped quote failure before editing",
		"task_outcome":      "Parser tests pass",
		"evidence_refs":     []string{"event:" + eventAID, "experience:" + expAID},
	}, taskAID)
	if got := countCLIProposals(t, sandbox, home); got != 2 {
		t.Fatalf("proposals after experience + evaluation submissions = %d, want 2", got)
	}
	evalA := approveCLI(evalAProposal)
	if evalA.EntityType != governance.EntityEvaluation {
		t.Fatalf("evaluation approval = %+v", evalA)
	}
	evalAID := evalA.EntityID
	evalARec := decodeJSON[cognitive.EvaluationDetail](t, "evaluation a inspect",
		mustCLI(t, sandbox, home, "evaluation", "inspect", evalAID, "--json").stdout)
	if evalARec.Evaluation.Kind != evaluation.KindExperience || evalARec.Evaluation.ExperienceID != expAID ||
		evalARec.Evaluation.Conclusion != evaluation.ConclusionInconclusive ||
		evalARec.Evaluation.CausalStatus != evaluation.CausalNotEstablished {
		t.Errorf("task A evaluation = %+v", evalARec.Evaluation)
	}
	if len(evalARec.Transitions) != 1 || evalARec.Transitions[0].ToStatus != "created" ||
		len(evalARec.AuditLogs) != 1 || evalARec.AuditLogs[0].Action != "evaluation.created" {
		t.Errorf("task A evaluation history = %+v", evalARec)
	}
	listRes := mustCLI(t, sandbox, home, "evaluation", "list", "--task", taskAID)
	for _, want := range []string{"ID", "KIND", "CONCLUSION", evalAID, "experience", "inconclusive"} {
		requireContains(t, "evaluation list text", listRes.stdout, want)
	}
	inspectText := mustCLI(t, sandbox, home, "evaluation", "inspect", evalAID)
	for _, want := range []string{"Evaluation " + evalAID, "causal_status:", "not_established", "Transitions:", "evaluation.created"} {
		requireContains(t, "evaluation inspect text", inspectText.stdout, want)
	}

	// Memory, Knowledge and candidate Seed proposals derive from Task A.
	memA := approveCLI(createProposalForCLITest(t, sandbox, home, governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "JSON parser failed on escaped quotes in strings; escape quotes before parsing JSON.",
		"summary":               "Escaped quotes parser bug",
		"source_experience_ids": []string{expAID},
		"source_event_ids":      []string{eventAID},
		"tags":                  []string{"parser", "json", "bug"},
		"status":                "active",
	}, ""))
	memAID := memA.EntityID
	knA := approveCLI(createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Escape JSON quotes before parsing",
		"claim":             "JSON parser tests fail when escaped quotes are not handled.",
		"explanation":       "Observed while fixing the Task A parser failure.",
		"context":           "JSON parser tests",
		"evidence_refs":     []string{"event:" + eventAID},
		"source_memory_ids": []string{memAID},
		"confidence":        0.8,
		"limitations":       "Single observed task",
		"status":            "supported",
	}, ""))
	knAID := knA.EntityID
	seedProposal := createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, map[string]any{
		"name":                  "Verify parser escaping edge cases first",
		"description":           "Inspect escaped quotes and JSON edge cases before editing parser code.",
		"disposition":           "Tend to check escaping edge cases before parser changes.",
		"applicability":         "JSON parser escaped quotes tasks",
		"expected_effect":       "Fewer parser regressions",
		"origin_type":           "experience",
		"source_experience_ids": []string{expAID},
		"source_knowledge_ids":  []string{knAID},
		"strength":              0.6,
		"confidence":            0.5,
		"maturity":              0.3,
		"metadata":              map[string]string{"evaluation_id": evalAID},
	}, "")
	seedA := approveCLI(seedProposal)
	if seedA.EntityType != governance.EntitySeed {
		t.Fatalf("seed approval = %+v", seedA)
	}
	seedAID := seedA.EntityID
	candidateDetail := decodeJSON[cognitive.SeedDetail](t, "candidate seed inspect",
		mustCLI(t, sandbox, home, "seed", "inspect", seedAID, "--json").stdout)
	if candidateDetail.Seed.Status != seed.StatusCandidate {
		t.Fatalf("approved seed status = %q, want candidate", candidateDetail.Seed.Status)
	}
	originalScores := [3]float64{candidateDetail.Seed.Strength, candidateDetail.Seed.Confidence, candidateDetail.Seed.Maturity}

	// --- Task B in a new session -------------------------------------------
	baseB := time.Date(2026, 5, 1, 11, 0, 0, 0, time.UTC)
	taskBEvents := ingestForTest(t, sandbox, home,
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-B", EventType: event.EventSessionStarted, OccurredAt: baseB, Payload: json.RawMessage(`{}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-B", EventType: event.EventTaskStarted, OccurredAt: baseB.Add(time.Minute), Payload: json.RawMessage(`{"title":"Fix JSON parser escaped quotes regression","description":"JSON parser escaped quotes bug in a new module"}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-B", EventType: event.EventPromptSubmitted, OccurredAt: baseB.Add(2 * time.Minute), Payload: json.RawMessage(`{"prompt":"fix JSON parser escaped quotes bug again"}`)},
		event.LifecycleEvent{Source: srcA, AgentID: "agent-1", SessionID: "session-B", EventType: event.EventTaskCompleted, OccurredAt: baseB.Add(5 * time.Minute), Payload: json.RawMessage(`{}`)},
	)
	taskBID := taskBEvents[1].Event.TaskID
	eventBID := taskBEvents[2].Event.ID
	if taskBID == taskAID {
		t.Fatal("Task B reused Task A id")
	}

	// Historical retrieval works across sessions; search alone records no
	// Seed activation.
	memHits := decodeJSON[[]cognitive.MemoryHit](t, "memory search",
		mustCLI(t, sandbox, home, "memory", "search", "--query", "parser escaped quotes", "--json").stdout)
	if len(memHits) != 1 || memHits[0].Memory.ID != memAID || len(memHits[0].Memory.SourceExperienceIDs) != 1 ||
		memHits[0].Memory.SourceExperienceIDs[0] != expAID {
		t.Fatalf("memory search hits = %+v", memHits)
	}
	knHits := decodeJSON[[]cognitive.KnowledgeHit](t, "knowledge search",
		mustCLI(t, sandbox, home, "knowledge", "search", "--query", "escaped quotes parser", "--json").stdout)
	if len(knHits) != 1 || knHits[0].Knowledge.ID != knAID || len(knHits[0].Knowledge.SourceMemoryIDs) != 1 ||
		knHits[0].Knowledge.SourceMemoryIDs[0] != memAID {
		t.Fatalf("knowledge search hits = %+v", knHits)
	}

	// Baseline context BEFORE adoption: memories and knowledge are projected,
	// but the candidate Seed is not active, so no Seed is activated/recorded.
	before := decodeJSON[cogcontext.CognitiveContext](t, "baseline context",
		mustCLI(t, sandbox, home, "context", "build", "--task", taskBID, "--description", "JSON parser escaped quotes bug",
			"--context", "working on the parser regression in session-B", "--agent", "agent-1", "--session", "session-B", "--json").stdout)
	if len(before.Memories) != 1 || before.Memories[0].MemoryID != memAID ||
		len(before.Knowledge) != 1 || before.Knowledge[0].KnowledgeID != knAID {
		t.Fatalf("baseline projection missing Task A history: %+v", before)
	}
	if len(before.Seeds) != 0 {
		t.Fatalf("unadopted candidate Seed projected in baseline context: %+v", before.Seeds)
	}
	beforeActivationCount := len(decodeJSON[[]activation.Activation](t, "baseline activations",
		mustCLI(t, sandbox, home, "activation", "list", "--task", taskBID, "--json").stdout))
	if beforeActivationCount != 0 {
		t.Fatalf("baseline activations = %d, want 0", beforeActivationCount)
	}
	if activeSeeds := decodeJSON[[]seed.Seed](t, "active seeds before adoption",
		mustCLI(t, sandbox, home, "seed", "list", "--status", "active", "--json").stdout); len(activeSeeds) != 0 {
		t.Fatalf("active seeds before adoption = %+v", activeSeeds)
	}

	// --- Human adopts the candidate Seed through the CLI -------------------
	adoptRes := mustCLI(t, sandbox, home, "seed", "adopt", seedAID, "--actor", "alice", "--note", "evidence supports adoption", "--json")
	adopted := decodeJSON[cognitive.SeedDetail](t, "adopted seed", adoptRes.stdout)
	if adopted.Seed.Status != seed.StatusActive {
		t.Fatalf("adopted seed status = %q, want active", adopted.Seed.Status)
	}
	if len(adopted.Transitions) != 3 ||
		adopted.Transitions[1].FromStatus != "candidate" || adopted.Transitions[1].ToStatus != "validated" ||
		adopted.Transitions[2].FromStatus != "validated" || adopted.Transitions[2].ToStatus != "active" ||
		adopted.Transitions[2].Trigger != "seed.adopted" || adopted.Transitions[2].Actor != "alice" {
		t.Fatalf("adoption transitions = %+v", adopted.Transitions)
	}
	if len(adopted.AuditLogs) != 2 || adopted.AuditLogs[1].Action != "seed.adopted" || adopted.AuditLogs[1].Actor != "alice" {
		t.Fatalf("adoption audit logs = %+v", adopted.AuditLogs)
	}
	if got := [3]float64{adopted.Seed.Strength, adopted.Seed.Confidence, adopted.Seed.Maturity}; got != originalScores {
		t.Errorf("adoption changed Seed scores: %v -> %v", originalScores, got)
	}
	// Repeated adoption is refused explicitly and changes nothing.
	repeatAdopt := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "adopt", seedAID, "--actor", "bob")
	if repeatAdopt.err == nil || !strings.Contains(repeatAdopt.err.Error(), "only candidate seeds can be adopted") {
		t.Fatalf("repeated adoption error = %v", repeatAdopt.err)
	}
	afterRepeat := decodeJSON[cognitive.SeedDetail](t, "seed after repeat adopt",
		mustCLI(t, sandbox, home, "seed", "inspect", seedAID, "--json").stdout)
	if afterRepeat.Seed.Status != seed.StatusActive || len(afterRepeat.Transitions) != 3 || len(afterRepeat.AuditLogs) != 2 {
		t.Fatalf("repeat adoption mutated history: %+v", afterRepeat)
	}

	// --- Task B context AFTER adoption -------------------------------------
	after := decodeJSON[cogcontext.CognitiveContext](t, "after-adoption context",
		mustCLI(t, sandbox, home, "context", "build", "--task", taskBID, "--description", "JSON parser escaped quotes bug",
			"--context", "working on the parser regression in session-B", "--agent", "agent-1", "--session", "session-B", "--json").stdout)
	if len(after.Memories) != len(before.Memories) || after.Memories[0].MemoryID != before.Memories[0].MemoryID ||
		len(after.Knowledge) != len(before.Knowledge) || after.Knowledge[0].KnowledgeID != before.Knowledge[0].KnowledgeID {
		t.Fatalf("history projection changed unexpectedly: before=%+v after=%+v", before, after)
	}
	if len(after.Seeds) != 1 || after.Seeds[0].SeedID != seedAID || after.Seeds[0].ActivationID == "" {
		t.Fatalf("adopted Seed not projected/activated: %+v", after.Seeds)
	}
	activationID := after.Seeds[0].ActivationID
	// Observable/measurable difference between the two context conditions:
	// same history, zero vs one projected Seed and non-zero projected Seed text.
	beforeSeedRunes := projectedSeedRunes(before)
	afterSeedRunes := projectedSeedRunes(after)
	if beforeSeedRunes != 0 || afterSeedRunes == 0 {
		t.Errorf("projected Seed text before=%d after=%d runes, want 0 then >0", beforeSeedRunes, afterSeedRunes)
	}
	activations := decodeJSON[[]activation.Activation](t, "task B activations",
		mustCLI(t, sandbox, home, "activation", "list", "--task", taskBID, "--json").stdout)
	if len(activations) != 1 || activations[0].ID != activationID || activations[0].SeedID != seedAID ||
		activations[0].TaskID != taskBID || activations[0].AgentID != "agent-1" || activations[0].SessionID != "session-B" ||
		activations[0].Relevance <= 0 || activations[0].Activation <= 0 || activations[0].Activation > 1 ||
		activations[0].Rationale == "" {
		t.Fatalf("recorded activation = %+v", activations)
	}

	// Retrieving Memory/Knowledge again does not create activations; the
	// activation stays an independent record of contextual Seed activation.
	_ = mustCLI(t, sandbox, home, "memory", "search", "--query", "parser escaped quotes", "--json")
	_ = mustCLI(t, sandbox, home, "knowledge", "search", "--query", "escaped quotes parser", "--json")
	if again := decodeJSON[[]activation.Activation](t, "activations after searches",
		mustCLI(t, sandbox, home, "activation", "list", "--task", taskBID, "--json").stdout); len(again) != 1 || again[0].ID != activationID {
		t.Fatalf("search changed activations: %+v", again)
	}

	// --- Task B records a new Experience and contribution evaluation --------
	expB := decodeJSON[cognitive.ReviewResult](t, "approve task B experience",
		mustCLI(t, sandbox, home, "proposal", "approve",
			createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
				"task_id":          taskBID,
				"summary":          "Fixed parser regression using retrieved context",
				"situation":        "New session with the same JSON parser escaping failure",
				"actions":          []string{"retrieved Task A history", "checked escaped quotes first", "patched parser"},
				"outcome":          "Regression fixed and parser tests pass",
				"lessons":          []string{"check escaped quotes before editing"},
				"evidence_refs":    []string{"event:" + eventBID, "activation:" + activationID},
				"source_event_ids": []string{eventBID},
				"confidence":       0.8,
			}, taskBID).ID,
			"--actor", "alice", "--json").stdout)
	expBID := expB.EntityID

	evalB := approveCLI(createProposalForCLITest(t, sandbox, home, governance.ProposalEvaluation, map[string]any{
		"kind":               "seed_contribution",
		"task_id":            taskBID,
		"task_description":   "JSON parser escaped quotes bug",
		"context":            "New session after Seed adoption",
		"experience_id":      expBID,
		"seed_id":            seedAID,
		"seed_activation_id": activationID,
		"observed_behavior":  "Agent checked escaping edge cases before editing after context included the Seed",
		"task_outcome":       "Regression fixed and parser tests pass",
		"evidence_refs":      []string{"event:" + eventBID, "activation:" + activationID, "experience:" + expBID},
		"has_comparison":     true,
		"comparison":         "Task A ran in session-A without an adopted Seed; Task B ran in session-B after adoption",
		"comparison_task_id": taskAID,
		"conclusion":         "consistent_with_comparison",
	}, taskBID))
	evalBID := evalB.EntityID
	evalBDetail := decodeJSON[cognitive.EvaluationDetail](t, "task B evaluation inspect",
		mustCLI(t, sandbox, home, "evaluation", "inspect", evalBID, "--json").stdout)
	ev := evalBDetail.Evaluation
	if ev.Kind != evaluation.KindSeedContribution || ev.TaskID != taskBID || ev.ExperienceID != expBID ||
		ev.SeedID != seedAID || ev.SeedActivationID != activationID || !ev.HasComparison ||
		ev.ComparisonTaskID != taskAID || ev.Conclusion != evaluation.ConclusionConsistentWithComparison ||
		ev.CausalStatus != evaluation.CausalNotEstablished {
		t.Fatalf("task B evaluation = %+v", ev)
	}
	if len(evalBDetail.Transitions) != 1 || len(evalBDetail.AuditLogs) != 1 {
		t.Errorf("task B evaluation history = %+v", evalBDetail)
	}
	evalList := decodeJSON[[]evaluation.Record](t, "evaluation list for task B",
		mustCLI(t, sandbox, home, "evaluation", "list", "--task", taskBID, "--kind", "seed_contribution", "--activation", activationID, "--json").stdout)
	if len(evalList) != 1 || evalList[0].ID != evalBID {
		t.Errorf("filtered evaluations = %+v", evalList)
	}
	allEvals := decodeJSON[[]evaluation.Record](t, "all evaluations",
		mustCLI(t, sandbox, home, "evaluation", "list", "--json").stdout)
	if len(allEvals) != 2 {
		t.Errorf("evaluations = %d, want 2 (Task A experience + Task B seed contribution)", len(allEvals))
	}

	// The contribution evaluation is evidence linked to, but separate from,
	// the activation record: neither the activation nor the Seed changed.
	activationsAfterEval := decodeJSON[[]activation.Activation](t, "activations after evaluation",
		mustCLI(t, sandbox, home, "activation", "list", "--task", taskBID, "--json").stdout)
	if len(activationsAfterEval) != 1 || !reflect.DeepEqual(activationsAfterEval[0], activations[0]) {
		t.Errorf("evaluation mutated activation: before=%+v after=%+v", activations[0], activationsAfterEval)
	}
	seedAfterEval := decodeJSON[cognitive.SeedDetail](t, "seed after evaluation",
		mustCLI(t, sandbox, home, "seed", "inspect", seedAID, "--json").stdout)
	if seedAfterEval.Seed.Status != seed.StatusActive ||
		[3]float64{seedAfterEval.Seed.Strength, seedAfterEval.Seed.Confidence, seedAfterEval.Seed.Maturity} != originalScores ||
		!seedAfterEval.Seed.UpdatedAt.Equal(adopted.Seed.UpdatedAt) {
		t.Errorf("evaluation mutated seed: before=%+v after=%+v", adopted.Seed, seedAfterEval.Seed)
	}

	// Traceable governance history: proposals accepted, no pending leftovers.
	acceptedEvalProposals := decodeJSON[[]governance.CognitiveProposal](t, "accepted evaluation proposals",
		mustCLI(t, sandbox, home, "proposal", "list", "--type", "evaluation", "--status", "accepted", "--json").stdout)
	if len(acceptedEvalProposals) != 2 {
		t.Errorf("accepted evaluation proposals = %+v", acceptedEvalProposals)
	}
	pending := decodeJSON[[]governance.CognitiveProposal](t, "pending proposals",
		mustCLI(t, sandbox, home, "proposal", "list", "--status", "pending", "--json").stdout)
	if len(pending) != 0 {
		t.Errorf("pending proposals after approvals = %+v", pending)
	}

	// Withdrawing the adopted Seed through retire removes it from future
	// context but preserves activation and evaluation history.
	retired := decodeJSON[cognitive.SeedDetail](t, "retired seed",
		mustCLI(t, sandbox, home, "seed", "retire", seedAID, "--actor", "alice", "--note", "withdrawn after evaluation", "--json").stdout)
	if retired.Seed.Status != seed.StatusRetired || len(retired.Transitions) != 4 ||
		retired.Transitions[3].FromStatus != "active" || retired.Transitions[3].ToStatus != "retired" ||
		len(retired.AuditLogs) != 3 || retired.AuditLogs[2].Action != "seed.retired" {
		t.Fatalf("retired seed = %+v", retired)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "retire", seedAID); res.err == nil || !strings.Contains(res.err.Error(), "invalid status transition") {
		t.Fatalf("repeated retire error = %v", res.err)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "adopt", seedAID); res.err == nil || !strings.Contains(res.err.Error(), "only candidate seeds can be adopted") {
		t.Fatalf("adopt retired seed error = %v", res.err)
	}
	afterRetire := decodeJSON[cogcontext.CognitiveContext](t, "context after retire",
		mustCLI(t, sandbox, home, "context", "build", "--task", "task-after-retire", "--description", "JSON parser escaped quotes bug",
			"--agent", "agent-1", "--session", "session-C", "--json").stdout)
	if len(afterRetire.Seeds) != 0 {
		t.Fatalf("retired Seed still projected: %+v", afterRetire.Seeds)
	}
	if got := decodeJSON[[]activation.Activation](t, "activations after retire",
		mustCLI(t, sandbox, home, "activation", "list", "--seed", seedAID, "--json").stdout); len(got) != 1 || got[0].ID != activationID {
		t.Errorf("retiring changed activation history: %+v", got)
	}
}

func projectedSeedRunes(c cogcontext.CognitiveContext) int {
	total := 0
	for _, s := range c.Seeds {
		total += utf8.RuneCountInString(s.Name) + utf8.RuneCountInString(s.Disposition) + utf8.RuneCountInString(s.Rationale)
	}
	return total
}

func mustCLI(t *testing.T, sandbox, home string, args ...string) cliResult {
	t.Helper()
	res := runCLI(t, sandbox, nil, nil, append([]string{"--home", home}, args...)...)
	if res.err != nil {
		t.Fatalf("alaya %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), res.err, res.stdout, res.stderr)
	}
	return res
}

func countCLIProposals(t *testing.T, sandbox, home string) int {
	t.Helper()
	res := mustCLI(t, sandbox, home, "proposal", "list", "--json")
	return len(decodeJSON[[]governance.CognitiveProposal](t, "proposal list count", res.stdout))
}

// TestPhase7SeedReviewEvaluationCLIAndGuards exercises CLI text output, Seed
// rejection and uninitialized / pending-migration guards for the Phase 7
// commands.
func TestPhase7SeedReviewEvaluationCLIAndGuards(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase7-cli")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seeded := seedLifecycleEvents(t, sandbox, home)

	// Empty evaluation list.
	res := mustCLI(t, sandbox, home, "evaluation", "list")
	requireContains(t, "empty evaluation list", res.stdout, "No evaluations found.")
	if got := decodeJSON[[]evaluation.Record](t, "empty evaluation json",
		mustCLI(t, sandbox, home, "evaluation", "list", "--json").stdout); len(got) != 0 {
		t.Errorf("empty evaluation json = %+v", got)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "evaluation", "list", "--kind", "bogus"); res.err == nil || !strings.Contains(res.err.Error(), "unsupported evaluation kind") {
		t.Errorf("invalid evaluation kind filter error = %v", res.err)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "evaluation", "inspect", "missing"); res.err == nil || !strings.Contains(res.err.Error(), "not found") {
		t.Errorf("evaluation inspect missing error = %v", res.err)
	}

	// Build an Experience so Seed proposals have provenance.
	expRes := decodeJSON[cognitive.ReviewResult](t, "approve experience",
		mustCLI(t, sandbox, home, "proposal", "approve",
			createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
				"task_id":          seeded.completedTaskID,
				"summary":          "Reviewed parser outcome",
				"outcome":          "tests pass",
				"source_event_ids": []string{seeded.promptEventID},
				"confidence":       0.8,
			}, seeded.completedTaskID).ID,
			"--actor", "alice", "--json").stdout)
	expID := expRes.EntityID

	// Candidate Seed -> CLI reject -> deprecated, explicit boundaries.
	seedPayload := func(name string) map[string]any {
		return map[string]any{
			"name":                  name,
			"description":           "Description for " + name,
			"disposition":           "Disposition for " + name,
			"applicability":         "parser tasks",
			"origin_type":           "experience",
			"source_experience_ids": []string{expID},
			"strength":              0.4,
			"confidence":            0.4,
			"maturity":              0.2,
		}
	}
	seedRejected := decodeJSON[cognitive.ReviewResult](t, "approve seed 1",
		mustCLI(t, sandbox, home, "proposal", "approve",
			createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, seedPayload("Rejected candidate"), "").ID,
			"--actor", "alice", "--json").stdout)
	rejectRes := mustCLI(t, sandbox, home, "seed", "reject", seedRejected.EntityID, "--actor", "bob", "--note", "not convincing")
	for _, want := range []string{"Seed rejected", seedRejected.EntityID, "deprecated", "bob"} {
		requireContains(t, "seed reject text", rejectRes.stdout, want)
	}
	rejectedDetail := decodeJSON[cognitive.SeedDetail](t, "rejected seed inspect",
		mustCLI(t, sandbox, home, "seed", "inspect", seedRejected.EntityID, "--json").stdout)
	if rejectedDetail.Seed.Status != seed.StatusDeprecated || len(rejectedDetail.Transitions) != 2 ||
		rejectedDetail.Transitions[1].Trigger != "seed.rejected" || rejectedDetail.Transitions[1].Actor != "bob" {
		t.Errorf("rejected seed = %+v", rejectedDetail)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "adopt", seedRejected.EntityID); res.err == nil || !strings.Contains(res.err.Error(), "only candidate seeds can be adopted") {
		t.Errorf("adopt rejected seed error = %v", res.err)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "reject", seedRejected.EntityID); res.err == nil || !strings.Contains(res.err.Error(), "only candidate seeds can be rejected") {
		t.Errorf("repeat reject error = %v", res.err)
	}

	// Candidate Seed -> adopt text output -> repeated adopt error -> retire.
	seedAdopted := decodeJSON[cognitive.ReviewResult](t, "approve seed 2",
		mustCLI(t, sandbox, home, "proposal", "approve",
			createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, seedPayload("Adopted candidate"), "").ID,
			"--actor", "alice", "--json").stdout)
	adoptText := mustCLI(t, sandbox, home, "seed", "adopt", seedAdopted.EntityID, "--actor", "alice")
	for _, want := range []string{"Seed adopted", seedAdopted.EntityID, "active", "alice"} {
		requireContains(t, "seed adopt text", adoptText.stdout, want)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "adopt", seedAdopted.EntityID); res.err == nil || !strings.Contains(res.err.Error(), "only candidate seeds can be adopted") {
		t.Errorf("repeat adopt error = %v", res.err)
	}
	retireText := mustCLI(t, sandbox, home, "seed", "retire", seedAdopted.EntityID, "--actor", "carol")
	for _, want := range []string{"Seed retired", seedAdopted.EntityID, "retired", "carol"} {
		requireContains(t, "seed retire text", retireText.stdout, want)
	}
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "seed", "retire", seedAdopted.EntityID); res.err == nil || !strings.Contains(res.err.Error(), "invalid status transition") {
		t.Errorf("repeat retire error = %v", res.err)
	}
	for _, args := range [][]string{
		{"seed", "adopt", "missing"},
		{"seed", "reject", "missing"},
		{"seed", "retire", "missing"},
	} {
		res := runCLI(t, sandbox, nil, nil, append([]string{"--home", home}, args...)...)
		if res.err == nil || !strings.Contains(res.err.Error(), "not found") {
			t.Errorf("%v missing seed error = %v", args, res.err)
		}
	}

	// Uninitialized and pending-schema guards for Phase 7 commands.
	freshHome := filepath.Join(sandbox, "fresh")
	res = runCLI(t, sandbox, nil, nil, "--home", freshHome, "evaluation", "list")
	if res.err == nil || !strings.Contains(res.err.Error(), "not initialized") {
		t.Errorf("uninitialized evaluation list error = %v", res.err)
	}
	pendingFS := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	for _, args := range [][]string{
		{"evaluation", "list"},
		{"evaluation", "inspect", "some-id"},
		{"seed", "adopt", seedAdopted.EntityID},
		{"seed", "reject", seedAdopted.EntityID},
		{"seed", "retire", seedAdopted.EntityID},
	} {
		res = runCLI(t, sandbox, nil, pendingFS, append([]string{"--home", home}, args...)...)
		if res.err == nil {
			t.Fatalf("%v should fail with pending migrations", args)
		}
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "pending migration")
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "alaya init")
	}
}
