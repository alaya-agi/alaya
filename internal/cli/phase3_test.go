package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

func createProposalForCLITest(t *testing.T, sandbox, home string, typ governance.ProposalType, payload any, sourceTaskID string) governance.CognitiveProposal {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	loaded := testLoadConfig(t, sandbox, home)
	rt := app.New(loaded, nil)
	if err := rt.OpenDatabase(context.Background(), false); err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = rt.Close() }()
	svc, err := rt.Cognitive()
	if err != nil {
		t.Fatalf("cognitive service: %v", err)
	}
	p, err := svc.CreateProposal(context.Background(), cognitive.CreateProposalInput{
		Type: typ, Payload: raw, SourceTaskID: sourceTaskID, Actor: "cli-test",
	})
	if err != nil {
		t.Fatalf("create %s proposal: %v", typ, err)
	}
	return p
}

// reviewProposalForCLITest approves a proposal through the CLI. Runtime policy
// may already have accepted and applied a low-risk proposal at creation time,
// in which case the stored accepted proposal and created entity are returned.
func reviewProposalForCLITest(t *testing.T, sandbox, home, proposalID string) cognitive.ReviewResult {
	t.Helper()
	res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", proposalID, "--actor", "alice", "--note", "reviewed", "--json")
	if res.err == nil {
		return decodeJSON[cognitive.ReviewResult](t, "approve proposal", res.stdout)
	}
	if !strings.Contains(res.err.Error(), "not pending") {
		t.Fatalf("approve proposal %s: %v\nstderr: %s", proposalID, res.err, res.stderr)
	}
	return storedProposalReviewForCLITest(t, sandbox, home, proposalID)
}

func storedProposalReviewForCLITest(t *testing.T, sandbox, home, proposalID string) cognitive.ReviewResult {
	t.Helper()
	ctx := context.Background()
	loaded := testLoadConfig(t, sandbox, home)
	rt := app.New(loaded, nil)
	if err := rt.OpenDatabase(ctx, false); err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = rt.Close() }()
	svc, err := rt.Cognitive()
	if err != nil {
		t.Fatalf("cognitive service: %v", err)
	}
	p, err := svc.GetProposal(ctx, proposalID)
	if err != nil {
		t.Fatalf("get proposal %s: %v", proposalID, err)
	}
	var entityID, entityType string
	err = rt.DB().QueryRowContext(ctx, `
		SELECT entity_id, entity_type
		FROM cognitive_transitions
		WHERE metadata LIKE ? AND from_status = '' AND to_status != 'pending'
		ORDER BY created_at, id
		LIMIT 1`, `%"proposal_id":"`+proposalID+`"%`).Scan(&entityID, &entityType)
	if err != nil {
		t.Fatalf("find entity for proposal %s: %v", proposalID, err)
	}
	return cognitive.ReviewResult{Proposal: *p, EntityType: governance.EntityType(entityType), EntityID: entityID}
}

func TestProposalReviewAndSeedInspectionCLI(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase3")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seeded := seedLifecycleEvents(t, sandbox, home)

	// Empty lists.
	res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list")
	if res.err != nil {
		t.Fatalf("proposal list: %v", res.err)
	}
	requireContains(t, "empty proposal list", res.stdout, "No proposals found.")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "list", "--json")
	if res.err != nil {
		t.Fatalf("empty seed list: %v", res.err)
	}
	if seeds := decodeJSON[[]seed.Seed](t, "empty seed list", res.stdout); len(seeds) != 0 {
		t.Errorf("empty seeds = %+v", seeds)
	}

	// Experience proposal -> automatically accepted by Runtime policy.
	pExp := createProposalForCLITest(t, sandbox, home, governance.ProposalExperience, map[string]any{
		"summary":          "Fixed the failing parser test",
		"situation":        "CI failed",
		"actions":          []string{"reproduced", "patched"},
		"outcome":          "tests pass",
		"lessons":          []string{"check escaped quotes"},
		"source_event_ids": []string{seeded.promptEventID},
		"confidence":       0.8,
	}, seeded.completedTaskID)

	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list")
	if res.err != nil {
		t.Fatalf("proposal list: %v", res.err)
	}
	for _, want := range []string{"ID", "TYPE", "STATUS", "SOURCE_TASK", pExp.ID, "experience", "accepted", seeded.completedTaskID} {
		requireContains(t, "proposal list stdout", res.stdout, want)
	}

	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list", "--status", "accepted", "--type", "experience", "--json")
	if res.err != nil {
		t.Fatalf("proposal list filter: %v", res.err)
	}
	listed := decodeJSON[[]governance.CognitiveProposal](t, "proposal list json", res.stdout)
	if len(listed) != 1 || listed[0].ID != pExp.ID || listed[0].Status != governance.ProposalAccepted ||
		listed[0].Metadata["governance_level"] != cognitive.GovernanceL0 {
		t.Errorf("listed proposals = %+v", listed)
	}

	expReview := reviewProposalForCLITest(t, sandbox, home, pExp.ID)
	if expReview.Proposal.Status != governance.ProposalAccepted || expReview.EntityType != governance.EntityExperience || expReview.EntityID == "" {
		t.Fatalf("approve result = %+v", expReview)
	}
	expID := expReview.EntityID

	// Memory proposal referencing the Experience -> approve.
	pMem := createProposalForCLITest(t, sandbox, home, governance.ProposalMemory, map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser failures came from unescaped quotes.",
		"source_experience_ids": []string{expID},
		"source_event_ids":      []string{seeded.promptEventID},
		"tags":                  []string{"parser"},
	}, "")
	memReview := reviewProposalForCLITest(t, sandbox, home, pMem.ID)
	if memReview.EntityType != governance.EntityMemory || memReview.EntityID == "" {
		t.Fatalf("memory review = %+v", memReview)
	}
	memID := memReview.EntityID

	// Knowledge proposal referencing the Memory -> approve.
	pKn := createProposalForCLITest(t, sandbox, home, governance.ProposalKnowledge, map[string]any{
		"title":             "Escape quotes before parsing",
		"claim":             "Parser tests fail when escaped quotes are not handled.",
		"evidence_refs":     []string{"event:" + seeded.promptEventID},
		"source_memory_ids": []string{memID},
		"confidence":        0.7,
	}, "")
	knReview := reviewProposalForCLITest(t, sandbox, home, pKn.ID)
	if knReview.EntityType != governance.EntityKnowledge || knReview.EntityID == "" {
		t.Fatalf("knowledge review = %+v", knReview)
	}
	knID := knReview.EntityID

	// High-impact (L3) Seed proposal referencing Experience and Knowledge stays
	// pending until a human approves it; approval creates a candidate only.
	pSeed := createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, map[string]any{
		"name":                  "Verify edge cases first",
		"description":           "Inspect boundary inputs before implementing.",
		"disposition":           "Tend to test edge cases before coding.",
		"applicability":         "global parser tasks",
		"expected_effect":       "Fewer defects",
		"origin_type":           "experience",
		"source_experience_ids": []string{expID},
		"source_knowledge_ids":  []string{knID},
		"strength":              0.5,
		"confidence":            0.4,
		"maturity":              0.2,
	}, "")
	if pSeed.Status != governance.ProposalPending || pSeed.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("pending L3 seed proposal = %+v", pSeed)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", pSeed.ID, "--actor", "alice", "--note", "promote candidate", "--json")
	if res.err != nil {
		t.Fatalf("approve seed: %v", res.err)
	}
	requireContains(t, "approve result json", res.stdout, `"status": "accepted"`)
	seedReview := decodeJSON[cognitive.ReviewResult](t, "approve seed result", res.stdout)
	if seedReview.EntityType != governance.EntitySeed || seedReview.EntityID == "" || seedReview.Proposal.Status != governance.ProposalAccepted {
		t.Fatalf("seed review = %+v", seedReview)
	}
	seedID := seedReview.EntityID

	// A separate proposal rejected through the CLI creates nothing.
	pReject := createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, map[string]any{
		"name":                  "Rejected seed",
		"description":           "Should never exist.",
		"disposition":           "Disposition",
		"origin_type":           "experience",
		"source_experience_ids": []string{expID},
		"strength":              0.1,
		"confidence":            0.1,
		"maturity":              0.1,
	}, "")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "reject", pReject.ID, "--actor", "bob", "--note", "not convincing")
	if res.err != nil {
		t.Fatalf("proposal reject: %v", res.err)
	}
	requireContains(t, "reject stdout", res.stdout, "Proposal rejected")
	requireContains(t, "reject stdout", res.stdout, pReject.ID)
	requireContains(t, "reject stdout", res.stdout, "rejected")

	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list", "--status", "rejected", "--json")
	if res.err != nil {
		t.Fatalf("rejected proposal list: %v", res.err)
	}
	rejected := decodeJSON[[]governance.CognitiveProposal](t, "rejected proposals", res.stdout)
	if len(rejected) != 1 || rejected[0].ID != pReject.ID || rejected[0].ReviewedAt == nil {
		t.Errorf("rejected proposals = %+v", rejected)
	}

	// Seed list and filters.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "list")
	if res.err != nil {
		t.Fatalf("seed list: %v", res.err)
	}
	for _, want := range []string{"ID", "NAME", "STATUS", "ORIGIN", "STRENGTH", "CONFIDENCE", "MATURITY", seedID, "Verify edge cases first", "candidate", "experience"} {
		requireContains(t, "seed list stdout", res.stdout, want)
	}
	if strings.Contains(res.stdout, "Rejected seed") {
		t.Errorf("seed list includes rejected proposal:\n%s", res.stdout)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "list", "--status", "candidate", "--origin", "experience", "--json")
	if res.err != nil {
		t.Fatalf("seed list filter: %v", res.err)
	}
	seeds := decodeJSON[[]seed.Seed](t, "seed list json", res.stdout)
	if len(seeds) != 1 || seeds[0].ID != seedID || seeds[0].Status != seed.StatusCandidate {
		t.Fatalf("seeds = %+v", seeds)
	}
	if len(seeds[0].SourceExperienceIDs) != 1 || seeds[0].SourceExperienceIDs[0] != expID ||
		len(seeds[0].SourceKnowledgeIDs) != 1 || seeds[0].SourceKnowledgeIDs[0] != knID {
		t.Errorf("seed provenance = %+v", seeds[0])
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "list", "--status", "active")
	if res.err != nil {
		t.Fatalf("active seed list: %v", res.err)
	}
	requireContains(t, "active seed list", res.stdout, "No seeds found.")

	// Seed inspect (table + JSON).
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "inspect", seedID)
	if res.err != nil {
		t.Fatalf("seed inspect: %v", res.err)
	}
	for _, want := range []string{
		"Seed " + seedID, "Verify edge cases first", "candidate", "source_experience_ids:", expID,
		"source_knowledge_ids:", knID, "Transitions:", "proposal.approved", "Audit log:", "seed.created", "alice",
	} {
		requireContains(t, "seed inspect stdout", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "inspect", seedID, "--json")
	if res.err != nil {
		t.Fatalf("seed inspect json: %v", res.err)
	}
	detail := decodeJSON[cognitive.SeedDetail](t, "seed inspect json", res.stdout)
	if detail.Seed.ID != seedID || detail.Seed.Status != seed.StatusCandidate || len(detail.Transitions) != 1 || len(detail.AuditLogs) != 1 {
		t.Errorf("seed detail = %+v", detail)
	}
	if detail.Transitions[0].ToStatus != "candidate" || detail.AuditLogs[0].Action != "seed.created" {
		t.Errorf("seed history = %+v / %+v", detail.Transitions, detail.AuditLogs)
	}

	// Proposal list limit/text after reviews.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list", "--limit", "1", "--json")
	if res.err != nil {
		t.Fatalf("limited proposal list: %v", res.err)
	}
	if got := decodeJSON[[]governance.CognitiveProposal](t, "limited proposals", res.stdout); len(got) != 1 {
		t.Errorf("limited proposals = %d, want 1", len(got))
	}
}

func TestCognitiveCLIErrors(t *testing.T) {
	sandbox := t.TempDir()
	freshHome := filepath.Join(sandbox, "fresh")
	res := runCLI(t, sandbox, nil, nil, "--home", freshHome, "proposal", "list")
	if res.err == nil {
		t.Fatal("proposal list before init should fail")
	}
	requireContains(t, "proposal list uninitialized", res.err.Error(), "not initialized")
	requireContains(t, "proposal list uninitialized", res.err.Error(), "alaya init")

	home := filepath.Join(sandbox, "phase3-errors")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}

	// Unknown IDs and invalid filters.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", "missing-id")
	if res.err == nil {
		t.Fatal("approve missing proposal succeeded")
	}
	requireContains(t, "approve missing", res.err.Error(), "not found")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "inspect", "missing-id")
	if res.err == nil {
		t.Fatal("inspect missing seed succeeded")
	}
	requireContains(t, "inspect missing", res.err.Error(), "not found")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list", "--status", "bogus")
	if res.err == nil {
		t.Fatal("proposal list accepted invalid status")
	}
	requireContains(t, "proposal invalid status", res.err.Error(), "unsupported proposal status")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "list", "--type", "bogus")
	if res.err == nil {
		t.Fatal("proposal list accepted invalid type")
	}
	requireContains(t, "proposal invalid type", res.err.Error(), "unsupported proposal type")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "seed", "list", "--status", "bogus")
	if res.err == nil {
		t.Fatal("seed list accepted invalid status")
	}
	requireContains(t, "seed invalid status", res.err.Error(), "unsupported seed status")

	// Approving a non-pending proposal fails explicitly.
	p := createProposalForCLITest(t, sandbox, home, governance.ProposalSeed, map[string]any{
		"name":                  "Rejected candidate",
		"description":           "desc",
		"disposition":           "disp",
		"origin_type":           "experience",
		"source_experience_ids": []string{"exp-placeholder"},
		"strength":              0.2,
		"confidence":            0.2,
		"maturity":              0.2,
	}, "")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "reject", p.ID); res.err != nil {
		t.Fatalf("reject: %v", res.err)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "proposal", "approve", p.ID)
	if res.err == nil {
		t.Fatal("approving a rejected proposal succeeded")
	}
	requireContains(t, "double review", res.err.Error(), "not pending")

	// Pending schema blocks proposal and seed commands.
	pendingFS := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	for _, args := range [][]string{
		{"--home", home, "proposal", "list"},
		{"--home", home, "seed", "list"},
	} {
		res = runCLI(t, sandbox, nil, pendingFS, args...)
		if res.err == nil {
			t.Fatalf("%v should fail with pending migrations", args)
		}
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "pending migration")
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "alaya init")
	}
}
