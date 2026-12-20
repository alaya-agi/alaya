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
	for i, p := range created {
		if p.Status != governance.ProposalPending || p.ProposalType != wantTypes[i] || p.SourceTaskID != f.seeded.taskID {
			t.Errorf("created[%d] = %+v", i, p)
		}
	}
	if created[0].Metadata["submitted_via"] != "mcp" {
		t.Errorf("proposal metadata = %v", created[0].Metadata)
	}
	if got := f.env.count("proposals"); got != 3 {
		t.Errorf("proposals = %d, want 3", got)
	}
	if got := f.env.count("cognitive_transitions"); got != 3 {
		t.Errorf("transitions = %d, want 3", got)
	}
	if got := f.env.count("audit_logs"); got != 3 {
		t.Errorf("audit_logs = %d, want 3", got)
	}
	for _, table := range []string{"memories", "knowledge", "seeds"} {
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
	if got := f.env.count("cognitive_transitions"); got != 3 {
		t.Errorf("transitions after failed batches = %d, want 3", got)
	}
	if got := f.env.count("audit_logs"); got != 3 {
		t.Errorf("audit_logs after failed batches = %d, want 3", got)
	}
}
