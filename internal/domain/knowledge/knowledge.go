// Package knowledge defines the Knowledge entity: a structured claim or
// understanding supported by explicit evidence. Knowledge is not treated as
// automatically true merely because an LLM generated it; its status records
// the review and validation progress separately.
//
// The package depends only on the standard library.
package knowledge

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Status is the review/validation status of a Knowledge item.
type Status string

const (
	StatusCandidate  Status = "candidate"
	StatusSupported  Status = "supported"
	StatusValidated  Status = "validated"
	StatusRejected   Status = "rejected"
	StatusDeprecated Status = "deprecated"
)

// Valid reports whether s is a known knowledge status.
func (s Status) Valid() bool {
	switch s {
	case StatusCandidate, StatusSupported, StatusValidated, StatusRejected, StatusDeprecated:
		return true
	}
	return false
}

// Knowledge is a structured claim supported by evidence references and
// optionally by source Memories.
type Knowledge struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Claim           string            `json:"claim"`
	Explanation     string            `json:"explanation,omitempty"`
	Context         string            `json:"context,omitempty"`
	EvidenceRefs    []string          `json:"evidence_refs"`
	SourceMemoryIDs []string          `json:"source_memory_ids,omitempty"`
	Confidence      float64           `json:"confidence"`
	Limitations     string            `json:"limitations,omitempty"`
	Status          Status            `json:"status"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes string slices (trimmed, unique,
// first-seen order) and converts timestamps to UTC.
func (k *Knowledge) Normalize() {
	k.ID = strings.TrimSpace(k.ID)
	k.Title = strings.TrimSpace(k.Title)
	k.Claim = strings.TrimSpace(k.Claim)
	k.Explanation = strings.TrimSpace(k.Explanation)
	k.Context = strings.TrimSpace(k.Context)
	k.Limitations = strings.TrimSpace(k.Limitations)
	k.Status = Status(strings.TrimSpace(string(k.Status)))
	k.EvidenceRefs = normalizeStrings(k.EvidenceRefs)
	k.SourceMemoryIDs = normalizeStrings(k.SourceMemoryIDs)
	k.CreatedAt = k.CreatedAt.UTC()
	k.UpdatedAt = k.UpdatedAt.UTC()
}

// Validate checks the Knowledge invariants and reports every problem at once.
func (k Knowledge) Validate() error {
	var problems []string
	if strings.TrimSpace(k.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(k.Title) == "" {
		problems = append(problems, "title is required")
	}
	if strings.TrimSpace(k.Claim) == "" {
		problems = append(problems, "claim is required")
	}
	if !k.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: candidate, supported, validated, rejected, deprecated)", k.Status))
	}
	if !validScore(k.Confidence) {
		problems = append(problems, "confidence must be between 0 and 1")
	}
	if len(k.EvidenceRefs) == 0 {
		problems = append(problems, "evidence_refs must contain at least one evidence reference")
	}
	if hasEmpty(k.EvidenceRefs) {
		problems = append(problems, "evidence_refs must not contain empty values")
	}
	if hasEmpty(k.SourceMemoryIDs) {
		problems = append(problems, "source_memory_ids must not contain empty values")
	}
	if k.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if k.UpdatedAt.IsZero() {
		problems = append(problems, "updated_at is required")
	}
	if !k.CreatedAt.IsZero() && !k.UpdatedAt.IsZero() && k.UpdatedAt.Before(k.CreatedAt) {
		problems = append(problems, "updated_at must not be before created_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid knowledge: %s", strings.Join(problems, "; "))
	}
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
	for _, s := range in {
		s = strings.TrimSpace(s)
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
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
