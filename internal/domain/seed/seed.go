// Package seed defines the Seed entity: a historically formed latent causal
// disposition of an intelligent system. A Seed is not a Memory, Knowledge
// item, Skill, Policy, model parameter or activation counter.
//
// Strength, Confidence and Maturity are separate dimensions. A Seed candidate
// is never promoted to active automatically; lifecycle transitions are explicit
// and guarded (see Status.CanTransition and Seed.Transition).
//
// The package depends only on the standard library.
package seed

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// ErrInvalidTransition is returned when a Seed lifecycle transition is not
// allowed (for example a candidate jumping directly to active).
var ErrInvalidTransition = errors.New("seed: invalid status transition")

// Status is the lifecycle status of a Seed.
type Status string

const (
	StatusCandidate  Status = "candidate"
	StatusValidated  Status = "validated"
	StatusActive     Status = "active"
	StatusDeprecated Status = "deprecated"
	StatusRetired    Status = "retired"
)

// Valid reports whether s is a known Seed status.
func (s Status) Valid() bool {
	switch s {
	case StatusCandidate, StatusValidated, StatusActive, StatusDeprecated, StatusRetired:
		return true
	}
	return false
}

// CanTransition reports whether a Seed may move from s to next. A candidate
// must be validated before it can become active; deprecated and retired are
// reachable from any non-terminal state; retired is terminal.
func (s Status) CanTransition(next Status) bool {
	switch s {
	case StatusCandidate:
		return next == StatusValidated || next == StatusDeprecated || next == StatusRetired
	case StatusValidated:
		return next == StatusActive || next == StatusDeprecated || next == StatusRetired
	case StatusActive:
		return next == StatusDeprecated || next == StatusRetired
	case StatusDeprecated:
		return next == StatusRetired
	}
	return false
}

// Seed is a historically formed latent causal disposition with applicability,
// causal direction and scope of action.
type Seed struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Description         string            `json:"description"`
	Disposition         string            `json:"disposition"`
	Applicability       string            `json:"applicability,omitempty"`
	ExpectedEffect      string            `json:"expected_effect,omitempty"`
	OriginType          string            `json:"origin_type"`
	SourceExperienceIDs []string          `json:"source_experience_ids,omitempty"`
	SourceKnowledgeIDs  []string          `json:"source_knowledge_ids,omitempty"`
	Strength            float64           `json:"strength"`
	Confidence          float64           `json:"confidence"`
	Maturity            float64           `json:"maturity"`
	Status              Status            `json:"status"`
	Lineage             []string          `json:"lineage,omitempty"`
	CreatedAt           time.Time         `json:"created_at"`
	UpdatedAt           time.Time         `json:"updated_at"`
	Metadata            map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes string slices (trimmed, unique,
// first-seen order) and converts timestamps to UTC.
func (s *Seed) Normalize() {
	s.ID = strings.TrimSpace(s.ID)
	s.Name = strings.TrimSpace(s.Name)
	s.Description = strings.TrimSpace(s.Description)
	s.Disposition = strings.TrimSpace(s.Disposition)
	s.Applicability = strings.TrimSpace(s.Applicability)
	s.ExpectedEffect = strings.TrimSpace(s.ExpectedEffect)
	s.OriginType = strings.TrimSpace(s.OriginType)
	s.Status = Status(strings.TrimSpace(string(s.Status)))
	s.SourceExperienceIDs = normalizeStrings(s.SourceExperienceIDs)
	s.SourceKnowledgeIDs = normalizeStrings(s.SourceKnowledgeIDs)
	s.Lineage = normalizeStrings(s.Lineage)
	s.CreatedAt = s.CreatedAt.UTC()
	s.UpdatedAt = s.UpdatedAt.UTC()
}

// Validate checks the Seed invariants and reports every problem at once.
func (s Seed) Validate() error {
	var problems []string
	if strings.TrimSpace(s.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(s.Name) == "" {
		problems = append(problems, "name is required")
	}
	if strings.TrimSpace(s.Description) == "" {
		problems = append(problems, "description is required")
	}
	if strings.TrimSpace(s.Disposition) == "" {
		problems = append(problems, "disposition is required")
	}
	if strings.TrimSpace(s.OriginType) == "" {
		problems = append(problems, "origin_type is required")
	}
	if len(s.SourceExperienceIDs) == 0 && len(s.SourceKnowledgeIDs) == 0 {
		problems = append(problems, "at least one of source_experience_ids or source_knowledge_ids is required")
	}
	if hasEmpty(s.SourceExperienceIDs) {
		problems = append(problems, "source_experience_ids must not contain empty values")
	}
	if hasEmpty(s.SourceKnowledgeIDs) {
		problems = append(problems, "source_knowledge_ids must not contain empty values")
	}
	if hasEmpty(s.Lineage) {
		problems = append(problems, "lineage must not contain empty values")
	}
	if !validScore(s.Strength) {
		problems = append(problems, "strength must be between 0 and 1")
	}
	if !validScore(s.Confidence) {
		problems = append(problems, "confidence must be between 0 and 1")
	}
	if !validScore(s.Maturity) {
		problems = append(problems, "maturity must be between 0 and 1")
	}
	if !s.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: candidate, validated, active, deprecated, retired)", s.Status))
	}
	if s.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if s.UpdatedAt.IsZero() {
		problems = append(problems, "updated_at is required")
	}
	if !s.CreatedAt.IsZero() && !s.UpdatedAt.IsZero() && s.UpdatedAt.Before(s.CreatedAt) {
		problems = append(problems, "updated_at must not be before created_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid seed: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Transition moves the Seed to next at the given time when the lifecycle
// allows it. Candidate → active is rejected; the Seed is left unchanged on
// error.
func (s *Seed) Transition(next Status, at time.Time) error {
	if !s.Status.CanTransition(next) {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, s.Status, next)
	}
	if at.IsZero() {
		return errors.New("seed: transition time is required")
	}
	s.Status = next
	s.UpdatedAt = at.UTC()
	return nil
}

func validScore(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

func normalizeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func hasEmpty(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return true
		}
	}
	return false
}
