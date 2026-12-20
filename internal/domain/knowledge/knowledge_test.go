package knowledge_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/knowledge"
)

func validKnowledge() knowledge.Knowledge {
	at := time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)
	return knowledge.Knowledge{
		ID:              "kn-1",
		Title:           "Escape quotes before parsing",
		Claim:           "Parser tests fail when escaped quotes are not handled.",
		Explanation:     "Observed in two tasks.",
		Context:         "Go JSON parser",
		EvidenceRefs:    []string{"event:evt-1", "experience:exp-1"},
		SourceMemoryIDs: []string{"mem-1"},
		Confidence:      0.7,
		Limitations:     "Only one parser tested",
		Status:          knowledge.StatusCandidate,
		CreatedAt:       at,
		UpdatedAt:       at,
	}
}

func TestKnowledgeValidate(t *testing.T) {
	if err := validKnowledge().Validate(); err != nil {
		t.Fatalf("valid knowledge rejected: %v", err)
	}
	for _, status := range []knowledge.Status{knowledge.StatusCandidate, knowledge.StatusSupported, knowledge.StatusValidated, knowledge.StatusRejected, knowledge.StatusDeprecated} {
		if !status.Valid() {
			t.Errorf("status %q should be valid", status)
		}
	}
	if knowledge.Status("active").Valid() {
		t.Error("active is not a knowledge status")
	}

	tests := []struct {
		name    string
		mutate  func(*knowledge.Knowledge)
		wantErr string
	}{
		{"missing id", func(k *knowledge.Knowledge) { k.ID = "" }, "id is required"},
		{"missing title", func(k *knowledge.Knowledge) { k.Title = "" }, "title is required"},
		{"missing claim", func(k *knowledge.Knowledge) { k.Claim = "" }, "claim is required"},
		{"invalid status", func(k *knowledge.Knowledge) { k.Status = "active" }, "unsupported status"},
		{"confidence too high", func(k *knowledge.Knowledge) { k.Confidence = 1.5 }, "confidence must be between 0 and 1"},
		{"confidence NaN", func(k *knowledge.Knowledge) { k.Confidence = math.NaN() }, "confidence must be between 0 and 1"},
		{"missing evidence", func(k *knowledge.Knowledge) { k.EvidenceRefs = nil }, "evidence_refs must contain at least one evidence reference"},
		{"empty evidence", func(k *knowledge.Knowledge) { k.EvidenceRefs = []string{" "} }, "evidence_refs must not contain empty values"},
		{"empty source memory", func(k *knowledge.Knowledge) { k.SourceMemoryIDs = []string{""} }, "source_memory_ids must not contain empty values"},
		{"missing created_at", func(k *knowledge.Knowledge) { k.CreatedAt = time.Time{} }, "created_at is required"},
		{"missing updated_at", func(k *knowledge.Knowledge) { k.UpdatedAt = time.Time{} }, "updated_at is required"},
		{"updated before created", func(k *knowledge.Knowledge) { k.UpdatedAt = k.CreatedAt.Add(-time.Second) }, "updated_at must not be before created_at"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			k := validKnowledge()
			tc.mutate(&k)
			err := k.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestKnowledgeNormalize(t *testing.T) {
	loc := time.FixedZone("UTC-5", -5*3600)
	k := knowledge.Knowledge{
		ID:              " kn-1 ",
		Title:           " title ",
		Claim:           " claim ",
		EvidenceRefs:    []string{" ref ", "ref", "other"},
		SourceMemoryIDs: []string{" mem-1 ", "mem-1"},
		Status:          " candidate ",
		CreatedAt:       time.Date(2026, 3, 3, 4, 0, 0, 0, loc),
		UpdatedAt:       time.Date(2026, 3, 3, 5, 0, 0, 0, loc),
	}
	k.Normalize()
	if k.ID != "kn-1" || k.Title != "title" || k.Claim != "claim" || k.Status != knowledge.StatusCandidate {
		t.Errorf("scalars not normalized: %+v", k)
	}
	if len(k.EvidenceRefs) != 2 || k.EvidenceRefs[0] != "ref" || k.EvidenceRefs[1] != "other" {
		t.Errorf("evidence = %#v", k.EvidenceRefs)
	}
	if len(k.SourceMemoryIDs) != 1 || k.SourceMemoryIDs[0] != "mem-1" {
		t.Errorf("source memories = %#v", k.SourceMemoryIDs)
	}
	if k.CreatedAt.Location() != time.UTC || k.UpdatedAt.Location() != time.UTC {
		t.Errorf("timestamps not UTC: %v %v", k.CreatedAt, k.UpdatedAt)
	}
}
