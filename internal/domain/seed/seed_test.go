package seed_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/seed"
)

func validSeed() seed.Seed {
	at := time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)
	return seed.Seed{
		ID:                  "seed-1",
		Name:                "Verify edge cases first",
		Description:         "Check boundary inputs before implementing.",
		Disposition:         "Tend to inspect edge cases before coding.",
		Applicability:       "Implementation tasks with parsers",
		ExpectedEffect:      "Fewer follow-up defects",
		OriginType:          "experience",
		SourceExperienceIDs: []string{"exp-1", "exp-2"},
		SourceKnowledgeIDs:  []string{"kn-1"},
		Strength:            0.5,
		Confidence:          0.4,
		Maturity:            0.2,
		Status:              seed.StatusCandidate,
		Lineage:             []string{"seed-0"},
		CreatedAt:           at,
		UpdatedAt:           at,
	}
}

func TestSeedValidate(t *testing.T) {
	if err := validSeed().Validate(); err != nil {
		t.Fatalf("valid seed rejected: %v", err)
	}
	for _, status := range []seed.Status{seed.StatusCandidate, seed.StatusValidated, seed.StatusActive, seed.StatusDeprecated, seed.StatusRetired} {
		if !status.Valid() {
			t.Errorf("status %q should be valid", status)
		}
	}
	if seed.Status("pending").Valid() {
		t.Error("pending is not a seed status")
	}

	tests := []struct {
		name    string
		mutate  func(*seed.Seed)
		wantErr string
	}{
		{"missing id", func(s *seed.Seed) { s.ID = "" }, "id is required"},
		{"missing name", func(s *seed.Seed) { s.Name = "" }, "name is required"},
		{"missing description", func(s *seed.Seed) { s.Description = "" }, "description is required"},
		{"missing disposition", func(s *seed.Seed) { s.Disposition = "" }, "disposition is required"},
		{"missing origin", func(s *seed.Seed) { s.OriginType = "" }, "origin_type is required"},
		{"missing provenance", func(s *seed.Seed) { s.SourceExperienceIDs = nil; s.SourceKnowledgeIDs = nil }, "at least one of source_experience_ids or source_knowledge_ids is required"},
		{"empty source experience", func(s *seed.Seed) { s.SourceExperienceIDs = []string{""} }, "source_experience_ids must not contain empty values"},
		{"empty source knowledge", func(s *seed.Seed) { s.SourceKnowledgeIDs = []string{" "} }, "source_knowledge_ids must not contain empty values"},
		{"empty lineage", func(s *seed.Seed) { s.Lineage = []string{""} }, "lineage must not contain empty values"},
		{"strength too high", func(s *seed.Seed) { s.Strength = 1.2 }, "strength must be between 0 and 1"},
		{"confidence negative", func(s *seed.Seed) { s.Confidence = -0.1 }, "confidence must be between 0 and 1"},
		{"maturity NaN", func(s *seed.Seed) { s.Maturity = math.NaN() }, "maturity must be between 0 and 1"},
		{"invalid status", func(s *seed.Seed) { s.Status = "pending" }, "unsupported status"},
		{"missing created_at", func(s *seed.Seed) { s.CreatedAt = time.Time{} }, "created_at is required"},
		{"missing updated_at", func(s *seed.Seed) { s.UpdatedAt = time.Time{} }, "updated_at is required"},
		{"updated before created", func(s *seed.Seed) { s.UpdatedAt = s.CreatedAt.Add(-time.Second) }, "updated_at must not be before created_at"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := validSeed()
			tc.mutate(&s)
			err := s.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestSeedNormalize(t *testing.T) {
	loc := time.FixedZone("UTC+1", 3600)
	s := seed.Seed{
		ID:                  " seed-1 ",
		Name:                " name ",
		Description:         " desc ",
		Disposition:         " disp ",
		OriginType:          " experience ",
		SourceExperienceIDs: []string{" exp-1 ", "exp-1", "exp-2"},
		SourceKnowledgeIDs:  []string{" kn-1 ", "kn-1"},
		Lineage:             []string{" seed-0 ", "seed-0"},
		Status:              " candidate ",
		CreatedAt:           time.Date(2026, 3, 4, 10, 0, 0, 0, loc),
		UpdatedAt:           time.Date(2026, 3, 4, 11, 0, 0, 0, loc),
	}
	s.Normalize()
	if s.ID != "seed-1" || s.Name != "name" || s.Description != "desc" || s.Disposition != "disp" || s.OriginType != "experience" || s.Status != seed.StatusCandidate {
		t.Errorf("scalars not normalized: %+v", s)
	}
	if len(s.SourceExperienceIDs) != 2 || s.SourceExperienceIDs[0] != "exp-1" || s.SourceExperienceIDs[1] != "exp-2" {
		t.Errorf("source experiences = %#v", s.SourceExperienceIDs)
	}
	if len(s.SourceKnowledgeIDs) != 1 || len(s.Lineage) != 1 || s.Lineage[0] != "seed-0" {
		t.Errorf("knowledge = %#v lineage = %#v", s.SourceKnowledgeIDs, s.Lineage)
	}
	if s.CreatedAt.Location() != time.UTC || s.UpdatedAt.Location() != time.UTC {
		t.Errorf("timestamps not UTC: %v %v", s.CreatedAt, s.UpdatedAt)
	}
}

func TestSeedTransitionRules(t *testing.T) {
	at := time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)

	// Candidate must be validated before active.
	s := validSeed()
	if err := s.Transition(seed.StatusActive, at); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Fatalf("candidate -> active error = %v, want ErrInvalidTransition", err)
	}
	if s.Status != seed.StatusCandidate || !s.UpdatedAt.Equal(validSeed().UpdatedAt) {
		t.Errorf("failed transition mutated seed: %+v", s)
	}
	if err := s.Transition(seed.StatusValidated, at); err != nil {
		t.Fatalf("candidate -> validated: %v", err)
	}
	if s.Status != seed.StatusValidated || !s.UpdatedAt.Equal(at) {
		t.Errorf("after validation: %+v", s)
	}
	if err := s.Transition(seed.StatusActive, at.Add(time.Hour)); err != nil {
		t.Fatalf("validated -> active: %v", err)
	}
	if s.Status != seed.StatusActive {
		t.Errorf("status = %q", s.Status)
	}
	if err := s.Transition(seed.StatusRetired, at.Add(2*time.Hour)); err != nil {
		t.Fatalf("active -> retired: %v", err)
	}
	if err := s.Transition(seed.StatusValidated, at.Add(3*time.Hour)); !errors.Is(err, seed.ErrInvalidTransition) {
		t.Fatalf("retired -> validated error = %v, want ErrInvalidTransition", err)
	}

	// Every status transition matrix edge case.
	cases := []struct {
		from seed.Status
		to   seed.Status
		ok   bool
	}{
		{seed.StatusCandidate, seed.StatusValidated, true},
		{seed.StatusCandidate, seed.StatusDeprecated, true},
		{seed.StatusCandidate, seed.StatusRetired, true},
		{seed.StatusValidated, seed.StatusActive, true},
		{seed.StatusValidated, seed.StatusDeprecated, true},
		{seed.StatusValidated, seed.StatusRetired, true},
		{seed.StatusActive, seed.StatusDeprecated, true},
		{seed.StatusActive, seed.StatusRetired, true},
		{seed.StatusDeprecated, seed.StatusRetired, true},
		{seed.StatusCandidate, seed.StatusActive, false},
		{seed.StatusCandidate, seed.StatusRetired, true},
		{seed.StatusRetired, seed.StatusCandidate, false},
		{seed.StatusActive, seed.StatusValidated, false},
		{seed.StatusValidated, seed.StatusCandidate, false},
		{seed.StatusDeprecated, seed.StatusActive, false},
		{seed.StatusCandidate, seed.StatusCandidate, false},
	}
	for _, tc := range cases {
		if got := tc.from.CanTransition(tc.to); got != tc.ok {
			t.Errorf("CanTransition(%q -> %q) = %v, want %v", tc.from, tc.to, got, tc.ok)
		}
	}

	// Zero transition time is rejected without mutating state.
	s2 := validSeed()
	if err := s2.Transition(seed.StatusValidated, time.Time{}); err == nil {
		t.Fatal("zero transition time accepted")
	}
	if s2.Status != seed.StatusCandidate {
		t.Errorf("status mutated on zero time: %q", s2.Status)
	}
}
