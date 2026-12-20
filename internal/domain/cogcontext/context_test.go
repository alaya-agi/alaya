package cogcontext_test

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
)

func validContext() cogcontext.CognitiveContext {
	return cogcontext.CognitiveContext{
		TaskID:        "task-1",
		AgentID:       "agent-1",
		SessionID:     "session-1",
		Memories:      []cogcontext.MemoryReference{{MemoryID: "mem-1", MemoryType: "episodic", Content: "parser failed", Relevance: 0.8, SourceExperienceIDs: []string{"exp-1"}}},
		Knowledge:     []cogcontext.KnowledgeReference{{KnowledgeID: "kn-1", Title: "Quotes", Claim: "Escape quotes", Confidence: 0.7, Status: "supported", Relevance: 0.6, EvidenceRefs: []string{"event:evt-1"}}},
		Seeds:         []cogcontext.SeedActivation{{SeedID: "seed-1", Name: "Check quotes", Disposition: "verify", Relevance: 0.7, Activation: 0.4, Rationale: "matched", SourceExperienceIDs: []string{"exp-1"}}},
		Constraints:   []string{"seed activation does not override permissions"},
		Uncertainties: []string{"seed activation is contextual and does not establish causal contribution"},
		GeneratedAt:   time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC),
	}
}

func TestContextValidateAndJSONRoundTrip(t *testing.T) {
	ctx := validContext()
	if err := ctx.Validate(); err != nil {
		t.Fatalf("valid context rejected: %v", err)
	}
	raw, err := json.Marshal(ctx)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"task_id":"task-1"`, `"memories":[`, `"memory_id":"mem-1"`, `"knowledge":[`, `"seeds":[`, `"seed_id":"seed-1"`, `"activation":0.4`, `"relevance":0.7`, `"uncertainties":[`, `"generated_at":"2026-07-01T10:00:00Z"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("JSON %s missing %s", raw, want)
		}
	}
	var decoded cogcontext.CognitiveContext
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := decoded.Validate(); err != nil {
		t.Errorf("decoded context invalid: %v", err)
	}
	if !decoded.GeneratedAt.Equal(ctx.GeneratedAt) || len(decoded.Seeds) != 1 || decoded.Seeds[0].Activation != 0.4 {
		t.Errorf("decoded = %+v", decoded)
	}

	// Empty optional sections are omitted from JSON.
	minimal := cogcontext.CognitiveContext{TaskID: "task-2", GeneratedAt: ctx.GeneratedAt}
	raw, err = json.Marshal(minimal)
	if err != nil {
		t.Fatalf("marshal minimal: %v", err)
	}
	for _, absent := range []string{`"memories"`, `"knowledge"`, `"seeds"`, `"uncertainties"`, `"constraints"`, `"agent_id"`} {
		if strings.Contains(string(raw), absent) {
			t.Errorf("minimal JSON includes %s: %s", absent, raw)
		}
	}
}

func TestContextNormalize(t *testing.T) {
	ctx := cogcontext.CognitiveContext{
		TaskID:        " task-1 ",
		AgentID:       " agent-1 ",
		SessionID:     " session-1 ",
		Memories:      []cogcontext.MemoryReference{{MemoryID: " mem-1 ", MemoryType: " episodic ", Content: " content ", Tags: []string{" a ", "a", "b"}, SourceExperienceIDs: []string{" exp-1 ", "exp-1"}, Relevance: 0.5}},
		Knowledge:     []cogcontext.KnowledgeReference{{KnowledgeID: " kn-1 ", Title: " title ", Claim: " claim ", Status: " supported ", EvidenceRefs: []string{" ev-1 ", "ev-1", "ev-2"}, Relevance: 0.5}},
		Seeds:         []cogcontext.SeedActivation{{SeedID: " seed-1 ", Name: " name ", Disposition: " disp ", Rationale: " why ", ActivationID: " act-1 ", SourceKnowledgeIDs: []string{" kn-1 ", "kn-1"}, Relevance: 0.5, Activation: 0.2}},
		Constraints:   []string{" c1 ", "c2"},
		Uncertainties: []string{" u1 ", "u1", "u2"},
		GeneratedAt:   time.Date(2026, 7, 1, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600)),
	}
	ctx.Normalize()
	if ctx.TaskID != "task-1" || ctx.AgentID != "agent-1" || ctx.SessionID != "session-1" {
		t.Errorf("top-level fields = %+v", ctx)
	}
	if ctx.GeneratedAt.Location() != time.UTC || ctx.GeneratedAt.Hour() != 2 {
		t.Errorf("generated_at = %v", ctx.GeneratedAt)
	}
	m := ctx.Memories[0]
	if m.MemoryID != "mem-1" || m.MemoryType != "episodic" || m.Content != "content" || len(m.Tags) != 2 || len(m.SourceExperienceIDs) != 1 {
		t.Errorf("memory = %+v", m)
	}
	k := ctx.Knowledge[0]
	if k.KnowledgeID != "kn-1" || k.Title != "title" || len(k.EvidenceRefs) != 2 {
		t.Errorf("knowledge = %+v", k)
	}
	s := ctx.Seeds[0]
	if s.SeedID != "seed-1" || s.ActivationID != "act-1" || len(s.SourceKnowledgeIDs) != 1 {
		t.Errorf("seed = %+v", s)
	}
	if len(ctx.Constraints) != 2 || len(ctx.Uncertainties) != 2 {
		t.Errorf("constraints/uncertainties = %v / %v", ctx.Constraints, ctx.Uncertainties)
	}
	if err := ctx.Validate(); err != nil {
		t.Errorf("normalized context invalid: %v", err)
	}
}

func TestContextValidateReportsAllProblems(t *testing.T) {
	ctx := cogcontext.CognitiveContext{
		Memories: []cogcontext.MemoryReference{
			{MemoryID: "dup", MemoryType: "episodic", Relevance: -1, SourceExperienceIDs: []string{""}},
			{MemoryID: "dup", MemoryType: "", Relevance: 2},
		},
		Knowledge: []cogcontext.KnowledgeReference{
			{KnowledgeID: "kn", Title: "", Confidence: math.NaN(), Status: "", Relevance: 1.5},
			{KnowledgeID: "kn", Title: "t", Confidence: 0.5, Status: "supported", Relevance: 0.5, EvidenceRefs: []string{"e"}},
		},
		Seeds: []cogcontext.SeedActivation{
			{SeedID: "seed", Relevance: 1.1, Activation: -0.1},
			{SeedID: "seed", Relevance: 0.5, Activation: 0.5, SourceExperienceIDs: []string{"exp"}},
		},
		Constraints:   []string{""},
		Uncertainties: []string{" "},
	}
	err := ctx.Validate()
	if err == nil {
		t.Fatal("expected validation error")
	}
	for _, want := range []string{
		"task_id is required",
		"generated_at is required",
		"constraints must not contain empty values",
		"uncertainties must not contain empty values",
		"memories[0]: relevance must be between 0 and 1",
		"memories[0]: slices must not contain empty values",
		"memories[1]: duplicate memory_id",
		"memories[1]: memory_type is required",
		"memories[1]: source_experience_ids must contain at least one experience id",
		"knowledge[0]: title is required",
		"knowledge[0]: confidence must be between 0 and 1",
		"knowledge[0]: status is required",
		"knowledge[0]: relevance must be between 0 and 1",
		"knowledge[0]: evidence_refs must contain at least one evidence reference",
		"knowledge[1]: duplicate knowledge_id",
		"seeds[0]: relevance must be between 0 and 1",
		"seeds[0]: activation must be between 0 and 1",
		"seeds[0]: at least one of source_experience_ids or source_knowledge_ids is required",
		"seeds[1]: duplicate seed_id",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}
