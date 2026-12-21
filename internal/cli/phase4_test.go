package cli

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/governance"
)

func TestRetrievalContextAndActivationCLI(t *testing.T) {
	ctx := context.Background()
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase4")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seeded := seedLifecycleEvents(t, sandbox, home)

	approve := func(p governance.CognitiveProposal) cognitive.ReviewResult {
		t.Helper()
		res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", p.ID, "--actor", "alice", "--json")
		if res.err != nil {
			t.Fatalf("approve %s proposal: %v\nstderr: %s", p.ProposalType, res.err, res.stderr)
		}
		return decodeJSON[cognitive.ReviewResult](t, "approve "+string(p.ProposalType), res.stdout)
	}

	// Empty search and context states.
	res := runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser")
	if res.err != nil || !strings.Contains(res.stdout, "No memories found.") {
		t.Fatalf("empty memory search: err=%v stdout=%s", res.err, res.stdout)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser")
	if res.err != nil || !strings.Contains(res.stdout, "No knowledge found.") {
		t.Fatalf("empty knowledge search: err=%v stdout=%s", res.err, res.stdout)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list")
	if res.err != nil || !strings.Contains(res.stdout, "No seed activations found.") {
		t.Fatalf("empty activation list: err=%v stdout=%s", res.err, res.stdout)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser", "--json")
	if res.err != nil {
		t.Fatalf("empty memory search json: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.MemoryHit](t, "empty memory json", res.stdout); len(hits) != 0 {
		t.Errorf("empty memory search json = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--json")
	if res.err != nil {
		t.Fatalf("empty knowledge search json: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.KnowledgeHit](t, "empty knowledge json", res.stdout); len(hits) != 0 {
		t.Errorf("empty knowledge search json = %+v", hits)
	}

	// Seed cognitive state through the governed proposal workflow.
	expReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
		"summary":          "Fixed the parser bug",
		"situation":        "CI failed",
		"actions":          []string{"reproduced", "patched"},
		"outcome":          "tests pass",
		"lessons":          []string{"escape quotes"},
		"source_event_ids": []string{seeded.promptEventID},
		"confidence":       0.8,
	}, seeded.completedTaskID))
	expID := expReview.EntityID

	memParserReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser failures came from unescaped quotes in JSON payload",
		"summary":               "Quote escaping bug",
		"source_experience_ids": []string{expID},
		"source_event_ids":      []string{seeded.promptEventID},
		"tags":                  []string{"parser", "json"},
		"metadata":              map[string]string{"area": "parser"},
	}, ""))
	memParserID := memParserReview.EntityID

	memChineseReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "数据库迁移失败时应先备份再恢复",
		"summary":               "迁移与备份",
		"source_experience_ids": []string{expID},
		"tags":                  []string{"数据库"},
		"metadata":              map[string]string{"area": "db"},
	}, ""))
	memChineseID := memChineseReview.EntityID

	knValidatedReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Escape quotes before parsing",
		"claim":             "Parser tests pass when quotes are escaped",
		"explanation":       "Validated in a parser task",
		"context":           "JSON parser",
		"evidence_refs":     []string{"event:" + seeded.promptEventID},
		"source_memory_ids": []string{memParserID},
		"confidence":        0.9,
		"limitations":       "Single run",
		"status":            "validated",
		"metadata":          map[string]string{"domain": "parser"},
	}, ""))
	knValidatedID := knValidatedReview.EntityID

	knCandidateReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Parser candidate",
		"claim":             "Parser candidate claim",
		"evidence_refs":     []string{"event:" + seeded.promptEventID},
		"source_memory_ids": []string{memParserID},
		"confidence":        0.5,
	}, ""))
	knCandidateID := knCandidateReview.EntityID

	seedReview := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, map[string]any{
		"name":                  "Verify parser edge cases",
		"description":           "Inspect boundary inputs before implementing parser fixes",
		"disposition":           "Test parser edge cases before coding",
		"applicability":         "parser, JSON",
		"expected_effect":       "Fewer parser bugs",
		"origin_type":           "experience",
		"source_experience_ids": []string{expID},
		"source_knowledge_ids":  []string{knValidatedID},
		"strength":              0.8,
		"confidence":            0.6,
		"maturity":              0.4,
	}, ""))
	seedID := seedReview.EntityID

	// A Seed proposal only creates a candidate; simulate explicit adoption to
	// active so the runtime may consider it for contextual activation.
	loaded := testLoadConfig(t, sandbox, home)
	rt := app.New(loaded, nil)
	if err := rt.OpenDatabase(ctx, false); err != nil {
		t.Fatalf("open database: %v", err)
	}
	if _, err := rt.DB().ExecContext(ctx, `UPDATE seeds SET status = 'active' WHERE id = ?`, seedID); err != nil {
		_ = rt.Close()
		t.Fatalf("activate seed: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("close runtime: %v", err)
	}

	// Memory search: text, tag, metadata, Chinese, provenance.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser", "--json")
	if res.err != nil {
		t.Fatalf("memory search parser: %v", res.err)
	}
	memHits := decodeJSON[[]cognitive.MemoryHit](t, "memory search json", res.stdout)
	if len(memHits) != 1 || memHits[0].Memory.ID != memParserID || math.Abs(memHits[0].Relevance-1.0) > 0.0001 {
		t.Fatalf("memory search hits = %+v", memHits)
	}
	if got := memHits[0].Memory.SourceExperienceIDs; len(got) != 1 || got[0] != expID {
		t.Errorf("memory provenance = %v, want [%s]", got, expID)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser", "--tag", "parser", "--meta", "area=parser", "--json")
	if res.err != nil {
		t.Fatalf("memory filtered search: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.MemoryHit](t, "filtered memory json", res.stdout); len(hits) != 1 || hits[0].Memory.ID != memParserID {
		t.Errorf("filtered memory hits = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "数据库迁移", "--json")
	if res.err != nil {
		t.Fatalf("memory chinese search: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.MemoryHit](t, "chinese memory json", res.stdout); len(hits) != 1 || hits[0].Memory.ID != memChineseID {
		t.Errorf("chinese memory hits = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser")
	if res.err != nil {
		t.Fatalf("memory search text: %v", res.err)
	}
	for _, want := range []string{"RELEVANCE", "ID", "TYPE", memParserID, "Quote escaping bug", expID} {
		requireContains(t, "memory search text", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser", "--tag", "missing")
	if res.err != nil || !strings.Contains(res.stdout, "No memories found.") {
		t.Errorf("no memory match: err=%v stdout=%s", res.err, res.stdout)
	}

	// Knowledge search default excludes candidate; explicit status includes it.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--json")
	if res.err != nil {
		t.Fatalf("knowledge search parser: %v", res.err)
	}
	knHits := decodeJSON[[]cognitive.KnowledgeHit](t, "knowledge search json", res.stdout)
	if len(knHits) != 1 || knHits[0].Knowledge.ID != knValidatedID || math.Abs(knHits[0].Relevance-1.0) > 0.0001 {
		t.Fatalf("knowledge search hits = %+v", knHits)
	}
	if got := knHits[0].Knowledge.SourceMemoryIDs; len(got) != 1 || got[0] != memParserID {
		t.Errorf("knowledge provenance = %v", got)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--status", "candidate", "--json")
	if res.err != nil {
		t.Fatalf("knowledge candidate search: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.KnowledgeHit](t, "knowledge candidate json", res.stdout); len(hits) != 1 || hits[0].Knowledge.ID != knCandidateID {
		t.Errorf("knowledge candidate hits = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser")
	if res.err != nil {
		t.Fatalf("knowledge search text: %v", res.err)
	}
	for _, want := range []string{"RELEVANCE", "STATUS", knValidatedID, "Escape quotes before parsing"} {
		requireContains(t, "knowledge search text", res.stdout, want)
	}

	// Validation and filter errors.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "memory", "search", "--query", "parser", "--meta", "bad")
	if res.err == nil {
		t.Fatal("invalid meta flag should fail")
	}
	requireContains(t, "invalid meta error", res.err.Error(), "expected key=value")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--status", "bogus")
	if res.err == nil {
		t.Fatal("invalid knowledge status should fail")
	}
	requireContains(t, "invalid knowledge status", res.err.Error(), "unsupported knowledge status")

	// Searches must not record Seed activations.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list", "--json")
	if res.err != nil {
		t.Fatalf("activation list after searches: %v", res.err)
	}
	if acts := decodeJSON[[]activation.Activation](t, "activations after searches", res.stdout); len(acts) != 0 {
		t.Fatalf("searches recorded activations: %+v", acts)
	}

	// Build context (JSON) and verify all sections, provenance and activation.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build",
		"--task", "task-cli", "--description", "Fix parser bug in JSON handling",
		"--context", "runner", "--agent", "agent-1", "--session", "session-1", "--json")
	if res.err != nil {
		t.Fatalf("context build json: %v\nstderr: %s", res.err, res.stderr)
	}
	proj := decodeJSON[cogcontext.CognitiveContext](t, "context build json", res.stdout)
	if proj.TaskID != "task-cli" || proj.AgentID != "agent-1" || proj.SessionID != "session-1" {
		t.Errorf("projection header = %+v", proj)
	}
	if len(proj.Memories) != 1 || proj.Memories[0].MemoryID != memParserID {
		t.Fatalf("projection memories = %+v", proj.Memories)
	}
	if len(proj.Knowledge) != 1 || proj.Knowledge[0].KnowledgeID != knValidatedID {
		t.Fatalf("projection knowledge = %+v", proj.Knowledge)
	}
	if len(proj.Seeds) != 1 || proj.Seeds[0].SeedID != seedID || proj.Seeds[0].ActivationID == "" {
		t.Fatalf("projection seeds = %+v", proj.Seeds)
	}
	if proj.Seeds[0].Activation <= 0 || proj.Seeds[0].Relevance < proj.Seeds[0].Activation {
		t.Errorf("seed scores = %+v", proj.Seeds[0])
	}
	if len(proj.Constraints) != 0 {
		t.Errorf("constraints = %v, want empty", proj.Constraints)
	}
	joinedUncertainties := strings.Join(proj.Uncertainties, "|")
	for _, want := range []string{
		"seed activation is contextual and does not establish causal contribution",
		"seed " + seedID + " has low maturity (0.40)",
	} {
		if !strings.Contains(joinedUncertainties, want) {
			t.Errorf("uncertainties %v missing %q", proj.Uncertainties, want)
		}
	}
	activationID := proj.Seeds[0].ActivationID

	// Activation listing by task and by seed.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list", "--task", "task-cli", "--json")
	if res.err != nil {
		t.Fatalf("activation list task: %v", res.err)
	}
	acts := decodeJSON[[]activation.Activation](t, "activation list task json", res.stdout)
	if len(acts) != 1 || acts[0].ID != activationID || acts[0].SeedID != seedID || acts[0].TaskID != "task-cli" ||
		acts[0].AgentID != "agent-1" || acts[0].SessionID != "session-1" ||
		acts[0].TaskDescription != "Fix parser bug in JSON handling" || acts[0].Context != "runner" {
		t.Fatalf("task activations = %+v", acts)
	}
	if math.Abs(acts[0].Relevance-proj.Seeds[0].Relevance) > 0.0001 || math.Abs(acts[0].Activation-proj.Seeds[0].Activation) > 0.0001 {
		t.Errorf("recorded activation scores = %+v, projection = %+v", acts[0], proj.Seeds[0])
	}

	// Text context output plus a second activation for the same Seed.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "task-cli-text", "--description", "parser")
	if res.err != nil {
		t.Fatalf("context build text: %v", res.err)
	}
	for _, want := range []string{"Context for task task-cli-text", "Memories (1):", "Seeds activated (1):", "activation_id:", "rationale:"} {
		requireContains(t, "context build text", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list", "--seed", seedID, "--json")
	if res.err != nil {
		t.Fatalf("activation list seed: %v", res.err)
	}
	if seededActs := decodeJSON[[]activation.Activation](t, "activation list seed json", res.stdout); len(seededActs) != 2 {
		t.Errorf("seed activations = %+v", seededActs)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list")
	if res.err != nil {
		t.Fatalf("activation list text: %v", res.err)
	}
	for _, want := range []string{"ID", "SEED", "TASK", seedID, "task-cli"} {
		requireContains(t, "activation list text", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list", "--task", "missing", "--json")
	if res.err != nil {
		t.Fatalf("activation list missing task: %v", res.err)
	}
	if none := decodeJSON[[]activation.Activation](t, "missing task activations", res.stdout); len(none) != 0 {
		t.Errorf("missing task activations = %+v", none)
	}

	// Empty context (no matching units) still succeeds and records nothing.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "task-empty", "--description", "zzzznomatch", "--json")
	if res.err != nil {
		t.Fatalf("empty context build: %v", res.err)
	}
	emptyProj := decodeJSON[cogcontext.CognitiveContext](t, "empty context json", res.stdout)
	if len(emptyProj.Memories) != 0 || len(emptyProj.Knowledge) != 0 || len(emptyProj.Seeds) != 0 {
		t.Errorf("empty projection = %+v", emptyProj)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "activation", "list", "--task", "task-empty", "--json")
	if res.err != nil {
		t.Fatalf("empty task activations: %v", res.err)
	}
	if none := decodeJSON[[]activation.Activation](t, "empty task activations", res.stdout); len(none) != 0 {
		t.Errorf("empty task activations = %+v", none)
	}

	// Missing required flags surface explicit validation errors.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "only-task")
	if res.err == nil || !strings.Contains(res.err.Error(), "task_description is required") {
		t.Errorf("missing description error = %v", res.err)
	}

	// Uninitialized and pending-schema guards.
	freshHome := filepath.Join(sandbox, "fresh")
	res = runCLI(t, sandbox, nil, nil, "--home", freshHome, "memory", "search", "--query", "parser")
	if res.err == nil {
		t.Fatal("memory search on uninitialized home should fail")
	}
	requireContains(t, "uninitialized error", res.err.Error(), "not initialized")
	requireContains(t, "uninitialized error", res.err.Error(), "alaya init")

	pendingFS := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	for _, args := range [][]string{
		{"--home", home, "memory", "search", "--query", "parser"},
		{"--home", home, "knowledge", "search", "--query", "parser"},
		{"--home", home, "context", "build", "--task", "t", "--description", "parser"},
		{"--home", home, "activation", "list"},
	} {
		res = runCLI(t, sandbox, nil, pendingFS, args...)
		if res.err == nil {
			t.Fatalf("%v should fail with pending migrations", args)
		}
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "pending migration")
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "alaya init")
	}
}

func TestContextBuildAppliesRuntimeAndGovernanceConfig(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase4cfg")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seeded := seedLifecycleEvents(t, sandbox, home)
	approve := func(p governance.CognitiveProposal) cognitive.ReviewResult {
		t.Helper()
		res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", p.ID, "--actor", "alice", "--json")
		if res.err != nil {
			t.Fatalf("approve %s proposal: %v\nstderr: %s", p.ProposalType, res.err, res.stderr)
		}
		return decodeJSON[cognitive.ReviewResult](t, "approve "+string(p.ProposalType), res.stdout)
	}
	expID := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
		"summary":          "Fixed parser bug",
		"source_event_ids": []string{seeded.promptEventID},
		"confidence":       0.8,
	}, seeded.completedTaskID)).EntityID
	memID := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser failures came from unescaped quotes",
		"summary":               "Parser quote bug",
		"source_experience_ids": []string{expID},
		"source_event_ids":      []string{seeded.promptEventID},
	}, "")).EntityID
	approve(createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Parser supported note",
		"claim":             "parser supported claim",
		"evidence_refs":     []string{"event:" + seeded.promptEventID},
		"source_memory_ids": []string{memID},
		"confidence":        0.6,
		"status":            "supported",
	}, ""))
	validatedID := approve(createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Parser validated note",
		"claim":             "parser validated claim",
		"evidence_refs":     []string{"event:" + seeded.promptEventID},
		"source_memory_ids": []string{memID},
		"confidence":        0.8,
		"status":            "validated",
	}, "")).EntityID

	// runtime.max_context_items caps the projected items across sections.
	rewriteHookConfig(t, home, "max_context_items: 20", "max_context_items: 1")
	res := runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "cfg-cap", "--description", "parser", "--json")
	if res.err != nil {
		t.Fatalf("context build with item cap: %v\nstderr: %s", res.err, res.stderr)
	}
	proj := decodeJSON[cogcontext.CognitiveContext](t, "item cap context", res.stdout)
	if len(proj.Memories) != 1 || len(proj.Knowledge) != 0 || len(proj.Seeds) != 0 {
		t.Fatalf("item-capped projection = memories %d, knowledge %d, seeds %d", len(proj.Memories), len(proj.Knowledge), len(proj.Seeds))
	}
	if !strings.Contains(strings.Join(proj.Uncertainties, "|"), "context size limit omitted") {
		t.Errorf("item-capped uncertainties = %v", proj.Uncertainties)
	}
	rewriteHookConfig(t, home, "max_context_items: 1", "max_context_items: 20")

	// governance.require_knowledge_review restricts default Knowledge results
	// (search and projection) to validated records; explicit filters still win.
	rewriteHookConfig(t, home, "require_knowledge_review: false", "require_knowledge_review: true")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--json")
	if res.err != nil {
		t.Fatalf("knowledge search with review policy: %v", res.err)
	}
	hits := decodeJSON[[]cognitive.KnowledgeHit](t, "reviewed knowledge search", res.stdout)
	if len(hits) != 1 || hits[0].Knowledge.ID != validatedID {
		t.Errorf("reviewed knowledge search hits = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "knowledge", "search", "--query", "parser", "--status", "supported", "--json")
	if res.err != nil {
		t.Fatalf("explicit supported search: %v", res.err)
	}
	if hits := decodeJSON[[]cognitive.KnowledgeHit](t, "explicit supported search", res.stdout); len(hits) != 1 || hits[0].Knowledge.Status != "supported" {
		t.Errorf("explicit supported search hits = %+v", hits)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "cfg-review", "--description", "parser", "--json")
	if res.err != nil {
		t.Fatalf("context build with review policy: %v", res.err)
	}
	proj = decodeJSON[cogcontext.CognitiveContext](t, "reviewed context", res.stdout)
	if len(proj.Knowledge) != 1 || proj.Knowledge[0].KnowledgeID != validatedID {
		t.Errorf("reviewed projection knowledge = %+v", proj.Knowledge)
	}
	rewriteHookConfig(t, home, "require_knowledge_review: true", "require_knowledge_review: false")

	// runtime.max_context_tokens is the default projected text budget; an
	// explicit --max-chars overrides it.
	rewriteHookConfig(t, home, "max_context_tokens: 8000", "max_context_tokens: 1")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "cfg-budget", "--description", "parser", "--json")
	if res.err != nil {
		t.Fatalf("context build with token budget: %v", res.err)
	}
	proj = decodeJSON[cogcontext.CognitiveContext](t, "budget context", res.stdout)
	if len(proj.Memories) != 0 || len(proj.Knowledge) != 0 {
		t.Errorf("tight configured budget projection = %+v", proj)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "context", "build", "--task", "cfg-budget-override", "--description", "parser", "--max-chars", "1000", "--json")
	if res.err != nil {
		t.Fatalf("context build with max-chars override: %v", res.err)
	}
	proj = decodeJSON[cogcontext.CognitiveContext](t, "override context", res.stdout)
	if len(proj.Memories) != 1 || len(proj.Knowledge) != 2 {
		t.Errorf("explicit budget override projection = memories %d, knowledge %d", len(proj.Memories), len(proj.Knowledge))
	}

	// A config rejecting automatic adoption is refused at load time.
	rewriteHookConfig(t, home, "require_seed_approval: true", "require_seed_approval: false")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "status")
	if res.err == nil {
		t.Fatal("config with require_seed_approval=false should be rejected")
	}
	requireContains(t, "seed approval config error", res.err.Error(), "governance.require_seed_approval")
}
