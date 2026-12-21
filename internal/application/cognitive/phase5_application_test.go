package cognitive_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

func TestListSeedsQueryFilter(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()

	f.addSeed(seedFixture{ID: "seed-parser", Name: "Verify parser edge cases", Description: "Inspect boundary inputs", Disposition: "Test first", Applicability: "parser, JSON", ExpectedEffect: "Fewer parser bugs", Status: "active"})
	f.addSeed(seedFixture{ID: "seed-plan", Name: "Plan before coding", Description: "Decide approach", Disposition: "Prepare", Applicability: "", ExpectedEffect: "", Status: "candidate"})
	f.addSeed(seedFixture{ID: "seed-cn", Name: "数据库迁移前备份", Description: "先备份再迁移", Disposition: "备份", Applicability: "数据库", Status: "active"})

	ids := func(items []seed.Seed) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.ID)
		}
		return out
	}

	cases := []struct {
		name   string
		filter cognitive.SeedFilter
		want   []string
	}{
		{"single term in name", cognitive.SeedFilter{Query: "parser"}, []string{"seed-parser"}},
		{"all terms across fields", cognitive.SeedFilter{Query: "parser json"}, []string{"seed-parser"}},
		{"term missing", cognitive.SeedFilter{Query: "parser missing"}, nil},
		{"chinese bigrams", cognitive.SeedFilter{Query: "数据库"}, []string{"seed-cn"}},
		{"status combined with query", cognitive.SeedFilter{Query: "plan", Status: seed.StatusCandidate}, []string{"seed-plan"}},
		{"status excludes match", cognitive.SeedFilter{Query: "plan", Status: seed.StatusActive}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			items, err := f.env.svc.ListSeeds(ctx, tc.filter)
			if err != nil {
				t.Fatalf("ListSeeds: %v", err)
			}
			got := ids(items)
			if len(got) != len(tc.want) {
				t.Fatalf("ids = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("ids[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}

	// Limit applies after filtering.
	limited, err := f.env.svc.ListSeeds(ctx, cognitive.SeedFilter{Query: "parser", Limit: 1})
	if err != nil || len(limited) != 1 || limited[0].ID != "seed-parser" {
		t.Errorf("limited query result = %+v, err = %v", limited, err)
	}

	// Unsearchable query and invalid status are explicit errors.
	if _, err := f.env.svc.ListSeeds(ctx, cognitive.SeedFilter{Query: "!!!"}); err == nil || !strings.Contains(err.Error(), "seed query has no searchable terms") {
		t.Errorf("punctuation query error = %v", err)
	}
	if _, err := f.env.svc.ListSeeds(ctx, cognitive.SeedFilter{Status: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported seed status") {
		t.Errorf("invalid status error = %v", err)
	}
}

func TestCreateProposalsBatch(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	eventID := f.seeded.eventIDs[0]

	validMemory := func() cognitive.CreateProposalInput {
		return cognitive.CreateProposalInput{
			Type:         governance.ProposalMemory,
			Payload:      marshal(t, memoryPayload("exp-1", eventID)),
			SourceTaskID: f.seeded.taskID,
			Actor:        "mcp",
			Metadata:     map[string]string{"submitted_via": "mcp"},
		}
	}
	validKnowledge := func() cognitive.CreateProposalInput {
		return cognitive.CreateProposalInput{
			Type:         governance.ProposalKnowledge,
			Payload:      marshal(t, knowledgePayload("mem-1")),
			SourceTaskID: f.seeded.taskID,
			Actor:        "mcp",
		}
	}
	validSeed := func() cognitive.CreateProposalInput {
		return cognitive.CreateProposalInput{
			Type:         governance.ProposalSeed,
			Payload:      marshal(t, seedPayload("exp-1", "kn-1")),
			SourceTaskID: f.seeded.taskID,
			Actor:        "mcp",
		}
	}

	created, err := f.env.svc.CreateProposals(ctx, []cognitive.CreateProposalInput{validMemory(), validKnowledge(), validSeed()})
	if err != nil {
		t.Fatalf("CreateProposals: %v", err)
	}
	if len(created) != 3 {
		t.Fatalf("created = %d, want 3", len(created))
	}
	wantTypes := []governance.ProposalType{governance.ProposalMemory, governance.ProposalKnowledge, governance.ProposalSeed}
	// The fixture seeds exp-1, so the Memory proposal is applied; mem-1 and
	// kn-1 do not exist, so Knowledge and Seed validation is deferred.
	wantStatuses := []governance.ProposalStatus{governance.ProposalAccepted, governance.ProposalPending, governance.ProposalPending}
	for i, p := range created {
		if p.Status != wantStatuses[i] || p.ProposalType != wantTypes[i] || p.SourceTaskID != f.seeded.taskID {
			t.Errorf("created[%d] = %+v", i, p)
		}
	}
	wantLevels := []string{"L0", "L1", "L2"}
	wantDecisionStatuses := []string{"auto_applied", "deferred", "deferred"}
	for i, p := range created {
		if p.Metadata["governance_level"] != wantLevels[i] || p.Metadata["decision_status"] != wantDecisionStatuses[i] || p.Metadata["policy_version"] == "" {
			t.Errorf("created[%d] metadata = %v", i, p.Metadata)
		}
	}
	if created[0].Metadata["submitted_via"] != "mcp" {
		t.Errorf("proposal metadata = %v", created[0].Metadata)
	}
	if got := f.env.count("proposals"); got != 3 {
		t.Errorf("proposals = %d, want 3", got)
	}
	if got := f.env.count("cognitive_transitions"); got != 5 {
		t.Errorf("transitions = %d, want 5", got)
	}
	if got := f.env.count("audit_logs"); got != 7 {
		t.Errorf("audit_logs = %d, want 7", got)
	}
	if got := f.env.count("memories"); got != 1 {
		t.Errorf("memories rows = %d, want 1", got)
	}
	for _, table := range []string{"knowledge", "seeds"} {
		if got := f.env.count(table); got != 0 {
			t.Errorf("%s rows = %d, want 0", table, got)
		}
	}

	// Empty batch is rejected.
	if _, err := f.env.svc.CreateProposals(ctx, nil); err == nil || !strings.Contains(err.Error(), "at least one proposal is required") {
		t.Errorf("empty batch error = %v", err)
	}

	// Validation failure of any item rejects the whole batch.
	bad := validKnowledge()
	bad.Payload = []byte(`{"title":"only title"}`)
	if _, err := f.env.svc.CreateProposals(ctx, []cognitive.CreateProposalInput{validMemory(), bad}); err == nil {
		t.Fatal("invalid batch unexpectedly succeeded")
	}
	// Transaction failure (missing source task) rolls back earlier items.
	missingTask := validKnowledge()
	missingTask.SourceTaskID = "missing-task"
	if _, err := f.env.svc.CreateProposals(ctx, []cognitive.CreateProposalInput{validMemory(), missingTask}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Fatalf("missing task error = %v, want ErrNotFound", err)
	}
	if got := f.env.count("proposals"); got != 3 {
		t.Errorf("proposals after failed batches = %d, want 3", got)
	}
	if got := f.env.count("cognitive_transitions"); got != 5 {
		t.Errorf("transitions after failed batches = %d, want 5", got)
	}
	if got := f.env.count("audit_logs"); got != 7 {
		t.Errorf("audit_logs after failed batches = %d, want 7", got)
	}
}

func TestCreateProposalsBatchAppliesWithProvenance(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	seeded := f.seeded

	exp := f.env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, f.env, exp.ID, "experience")
	mem := f.env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, f.env, mem.ID, "memory")
	kn := f.env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), seeded.taskID)
	knID := proposalEntityID(t, f.env, kn.ID, "knowledge")

	before := map[string]int{}
	for _, table := range []string{"proposals", "memories", "knowledge", "seeds", "cognitive_transitions", "audit_logs"} {
		before[table] = f.env.count(table)
	}
	created, err := f.env.svc.CreateProposals(ctx, []cognitive.CreateProposalInput{
		{
			Type:         governance.ProposalMemory,
			Payload:      marshal(t, memoryPayload(expID, seeded.eventIDs[1])),
			SourceTaskID: seeded.taskID,
			Actor:        "mcp",
			EvidenceRefs: []string{"event:" + seeded.eventIDs[1]},
		},
		{
			Type:         governance.ProposalKnowledge,
			Payload:      marshal(t, knowledgePayload(memID)),
			SourceTaskID: seeded.taskID,
			Actor:        "mcp",
		},
		{
			Type:         governance.ProposalSeed,
			Payload:      marshal(t, seedPayload(expID, knID)),
			SourceTaskID: seeded.taskID,
			Actor:        "mcp",
			EvidenceRefs: []string{"experience:" + expID},
		},
	})
	if err != nil {
		t.Fatalf("CreateProposals: %v", err)
	}
	wantLevels := []string{"L0", "L1", "L2"}
	for i, p := range created {
		if p.Status != governance.ProposalAccepted || p.ReviewedAt == nil {
			t.Errorf("created[%d] = %+v, want accepted", i, p)
		}
		if p.Metadata["governance_level"] != wantLevels[i] || p.Metadata["decision_status"] != "auto_applied" {
			t.Errorf("created[%d] metadata = %v", i, p.Metadata)
		}
	}
	deltas := map[string]int{
		"proposals":             3,
		"memories":              1,
		"knowledge":             1,
		"seeds":                 1,
		"cognitive_transitions": 11,
		"audit_logs":            10,
	}
	for table, want := range deltas {
		if got := f.env.count(table) - before[table]; got != want {
			t.Errorf("%s delta = %d, want %d", table, got, want)
		}
	}
	seedID := proposalEntityID(t, f.env, created[2].ID, "seed")
	detail, err := f.env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("InspectSeed: %v", err)
	}
	if detail.Seed.Status != seed.StatusActive {
		t.Errorf("seed status = %q, want active", detail.Seed.Status)
	}
	for _, tr := range detail.Transitions {
		if tr.Metadata["governance_level"] == "" || tr.Metadata["policy_version"] == "" || tr.Metadata["decision_reason"] == "" {
			t.Errorf("transition governance metadata = %+v", tr)
		}
	}
	for _, a := range detail.AuditLogs {
		if a.Metadata["governance_level"] == "" || a.Metadata["policy_version"] == "" || a.Metadata["decision_reason"] == "" {
			t.Errorf("audit governance metadata = %+v", a)
		}
	}
}
