package governance_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/governance"
)

func validProposal() governance.CognitiveProposal {
	at := time.Date(2026, 3, 6, 9, 0, 0, 0, time.UTC)
	return governance.CognitiveProposal{
		ID:           "prop-1",
		ProposalType: governance.ProposalExperience,
		Payload:      json.RawMessage(`{"summary":"did work"}`),
		SourceTaskID: "task-1",
		EvidenceRefs: []string{"event:evt-1"},
		Status:       governance.ProposalPending,
		CreatedAt:    at,
		Metadata:     map[string]string{"k": "v"},
	}
}

func TestCognitiveProposalValidate(t *testing.T) {
	if err := validProposal().Validate(); err != nil {
		t.Fatalf("valid proposal rejected: %v", err)
	}
	for _, typ := range []governance.ProposalType{governance.ProposalExperience, governance.ProposalMemory, governance.ProposalKnowledge, governance.ProposalSeed, governance.ProposalEvaluation} {
		if !typ.Valid() {
			t.Errorf("proposal type %q should be valid", typ)
		}
	}
	if governance.ProposalType("other").Valid() {
		t.Error("other is not a proposal type")
	}

	at := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		mutate  func(*governance.CognitiveProposal)
		wantErr string
	}{
		{"missing id", func(p *governance.CognitiveProposal) { p.ID = "" }, "id is required"},
		{"invalid type", func(p *governance.CognitiveProposal) { p.ProposalType = "other" }, "unsupported proposal_type"},
		{"missing payload", func(p *governance.CognitiveProposal) { p.Payload = nil }, "payload is required"},
		{"invalid payload", func(p *governance.CognitiveProposal) { p.Payload = json.RawMessage(`{`) }, "payload must be valid JSON"},
		{"invalid status", func(p *governance.CognitiveProposal) { p.Status = "done" }, "unsupported status"},
		{"empty evidence", func(p *governance.CognitiveProposal) { p.EvidenceRefs = []string{""} }, "evidence_refs must not contain empty values"},
		{"missing created_at", func(p *governance.CognitiveProposal) { p.CreatedAt = time.Time{} }, "created_at is required"},
		{"pending with reviewed_at", func(p *governance.CognitiveProposal) { p.ReviewedAt = &at }, "reviewed_at must be empty"},
		{"accepted without reviewed_at", func(p *governance.CognitiveProposal) { p.Status = governance.ProposalAccepted }, "reviewed_at is required"},
		{"rejected without reviewed_at", func(p *governance.CognitiveProposal) { p.Status = governance.ProposalRejected }, "reviewed_at is required"},
		{"reviewed before created", func(p *governance.CognitiveProposal) {
			p.Status = governance.ProposalAccepted
			before := p.CreatedAt.Add(-time.Second)
			p.ReviewedAt = &before
		}, "reviewed_at must not be before created_at"},
		{"superseded with reviewed_at", func(p *governance.CognitiveProposal) {
			p.Status = governance.ProposalSuperseded
			p.ReviewedAt = &at
		}, "reviewed_at must be empty"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := validProposal()
			tc.mutate(&p)
			err := p.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestCognitiveProposalTransitions(t *testing.T) {
	at := time.Date(2026, 3, 6, 10, 0, 0, 0, time.UTC)

	p := validProposal()
	if err := p.Approve(at); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if p.Status != governance.ProposalAccepted || p.ReviewedAt == nil || !p.ReviewedAt.Equal(at) {
		t.Errorf("approved proposal = %+v", p)
	}
	if err := p.Validate(); err != nil {
		t.Errorf("approved proposal invalid: %v", err)
	}
	if err := p.Reject(at); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("reject accepted proposal error = %v", err)
	}
	if err := p.Approve(at); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("approve accepted proposal error = %v", err)
	}
	if err := p.Supersede(); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("supersede accepted proposal error = %v", err)
	}

	r := validProposal()
	if err := r.Reject(at); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if r.Status != governance.ProposalRejected || r.ReviewedAt == nil {
		t.Errorf("rejected proposal = %+v", r)
	}
	if err := r.Approve(at); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("approve rejected proposal error = %v", err)
	}

	s := validProposal()
	if err := s.Supersede(); err != nil {
		t.Fatalf("supersede: %v", err)
	}
	if s.Status != governance.ProposalSuperseded || s.ReviewedAt != nil {
		t.Errorf("superseded proposal = %+v", s)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("superseded proposal invalid: %v", err)
	}

	zero := validProposal()
	if err := zero.Approve(time.Time{}); err == nil {
		t.Fatal("approve with zero time accepted")
	}
	if zero.Status != governance.ProposalPending || zero.ReviewedAt != nil {
		t.Errorf("zero-time approval mutated proposal: %+v", zero)
	}
}

func TestProposalNormalize(t *testing.T) {
	loc := time.FixedZone("UTC+2", 7200)
	p := governance.CognitiveProposal{
		ID:           " prop-1 ",
		ProposalType: " seed ",
		Payload:      json.RawMessage(" {\"a\": 1} "),
		SourceTaskID: " task-1 ",
		EvidenceRefs: []string{" ref ", "ref", "other"},
		Status:       " pending ",
		CreatedAt:    time.Date(2026, 3, 6, 11, 0, 0, 0, loc),
	}
	p.Normalize()
	if p.ID != "prop-1" || p.ProposalType != governance.ProposalSeed || p.SourceTaskID != "task-1" || p.Status != governance.ProposalPending {
		t.Errorf("scalars not normalized: %+v", p)
	}
	if string(p.Payload) != " {\"a\": 1} " {
		t.Errorf("payload mutated: %q", p.Payload)
	}
	if len(p.EvidenceRefs) != 2 || p.EvidenceRefs[0] != "ref" || p.EvidenceRefs[1] != "other" {
		t.Errorf("evidence refs = %#v", p.EvidenceRefs)
	}
	if p.CreatedAt.Location() != time.UTC {
		t.Errorf("created_at not UTC: %v", p.CreatedAt)
	}
}

func TestTransitionAndAuditValidation(t *testing.T) {
	at := time.Date(2026, 3, 6, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	tr := governance.CognitiveTransition{
		ID: "tr-1", EntityType: governance.EntityProposal, EntityID: "prop-1",
		ToStatus: "pending", CreatedAt: at,
	}
	tr.Normalize()
	if err := tr.Validate(); err != nil {
		t.Fatalf("valid transition rejected: %v", err)
	}
	if tr.CreatedAt.Location() != time.UTC {
		t.Errorf("transition time not UTC: %v", tr.CreatedAt)
	}
	badTr := governance.CognitiveTransition{ID: "tr-1", EntityType: "other", CreatedAt: at}
	if err := badTr.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported entity_type") || !strings.Contains(err.Error(), "entity_id is required") || !strings.Contains(err.Error(), "to_status is required") {
		t.Errorf("bad transition error = %v", err)
	}

	au := governance.AuditLog{
		ID: "au-1", EntityType: governance.EntitySeed, EntityID: "seed-1",
		Action: "seed.created", CreatedAt: at,
	}
	au.Normalize()
	if err := au.Validate(); err != nil {
		t.Fatalf("valid audit rejected: %v", err)
	}
	badAu := governance.AuditLog{ID: "au-1", EntityType: "other", CreatedAt: at}
	if err := badAu.Validate(); err == nil || !strings.Contains(err.Error(), "unsupported entity_type") || !strings.Contains(err.Error(), "entity_id is required") || !strings.Contains(err.Error(), "action is required") {
		t.Errorf("bad audit error = %v", err)
	}

	// Evaluation records are a governed entity type and can be referenced by
	// transition and audit records.
	if !governance.EntityEvaluation.Valid() {
		t.Error("evaluation entity type should be valid")
	}
	evTr := governance.CognitiveTransition{
		ID: "tr-eval", EntityType: governance.EntityEvaluation, EntityID: "eval-1",
		ToStatus: "created", CreatedAt: at,
	}
	evTr.Normalize()
	if err := evTr.Validate(); err != nil {
		t.Errorf("evaluation transition rejected: %v", err)
	}
	evAu := governance.AuditLog{
		ID: "au-eval", EntityType: governance.EntityEvaluation, EntityID: "eval-1",
		Action: "evaluation.created", CreatedAt: at,
	}
	evAu.Normalize()
	if err := evAu.Validate(); err != nil {
		t.Errorf("evaluation audit rejected: %v", err)
	}
	if err := (validProposal()).Validate(); err != nil {
		t.Errorf("baseline proposal invalid: %v", err)
	}
	evalProposal := validProposal()
	evalProposal.ProposalType = governance.ProposalEvaluation
	if err := evalProposal.Validate(); err != nil {
		t.Errorf("evaluation proposal rejected: %v", err)
	}
}
