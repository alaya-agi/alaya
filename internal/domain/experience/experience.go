// Package experience defines the Experience entity: an interpreted record of
// an Agent's participation in, or observation of, one or more lifecycle events
// and their outcome. Experience is not identical to Event; an Event does not
// automatically become an Experience.
//
// The package depends only on the standard library.
package experience

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Experience is an interpreted, provenance-backed record derived from Events.
type Experience struct {
	ID             string            `json:"id"`
	TaskID         string            `json:"task_id"`
	Summary        string            `json:"summary"`
	Situation      string            `json:"situation,omitempty"`
	Actions        []string          `json:"actions,omitempty"`
	Outcome        string            `json:"outcome,omitempty"`
	Lessons        []string          `json:"lessons,omitempty"`
	EvidenceRefs   []string          `json:"evidence_refs,omitempty"`
	SourceEventIDs []string          `json:"source_event_ids"`
	Confidence     float64           `json:"confidence"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
	Metadata       map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes string slices (trimmed, unique,
// first-seen order) and converts timestamps to UTC. It never changes Scores.
func (e *Experience) Normalize() {
	e.ID = strings.TrimSpace(e.ID)
	e.TaskID = strings.TrimSpace(e.TaskID)
	e.Summary = strings.TrimSpace(e.Summary)
	e.Situation = strings.TrimSpace(e.Situation)
	e.Outcome = strings.TrimSpace(e.Outcome)
	e.Actions = normalizeStrings(e.Actions)
	e.Lessons = normalizeStrings(e.Lessons)
	e.EvidenceRefs = normalizeStrings(e.EvidenceRefs)
	e.SourceEventIDs = normalizeStrings(e.SourceEventIDs)
	e.CreatedAt = e.CreatedAt.UTC()
	e.UpdatedAt = e.UpdatedAt.UTC()
}

// Validate checks the Experience invariants and reports every problem at once.
func (e Experience) Validate() error {
	var problems []string
	if strings.TrimSpace(e.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(e.TaskID) == "" {
		problems = append(problems, "task_id is required")
	}
	if strings.TrimSpace(e.Summary) == "" {
		problems = append(problems, "summary is required")
	}
	if !validScore(e.Confidence) {
		problems = append(problems, "confidence must be between 0 and 1")
	}
	if len(e.SourceEventIDs) == 0 {
		problems = append(problems, "source_event_ids must contain at least one event id")
	}
	if hasEmpty(e.SourceEventIDs) {
		problems = append(problems, "source_event_ids must not contain empty values")
	}
	if hasEmpty(e.EvidenceRefs) {
		problems = append(problems, "evidence_refs must not contain empty values")
	}
	if hasEmpty(e.Actions) {
		problems = append(problems, "actions must not contain empty values")
	}
	if hasEmpty(e.Lessons) {
		problems = append(problems, "lessons must not contain empty values")
	}
	if e.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if e.UpdatedAt.IsZero() {
		problems = append(problems, "updated_at is required")
	}
	if !e.CreatedAt.IsZero() && !e.UpdatedAt.IsZero() && e.UpdatedAt.Before(e.CreatedAt) {
		problems = append(problems, "updated_at must not be before created_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid experience: %s", strings.Join(problems, "; "))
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
