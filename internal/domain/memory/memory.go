// Package memory defines the Memory entity: useful historical information
// preserved with explicit provenance to the Experiences (and optionally the
// Events) it was derived from.
//
// Memory is not Knowledge, Seed or Event. The package depends only on the
// standard library.
package memory

import (
	"fmt"
	"strings"
	"time"
)

// Type classifies a Memory. The MVP supports episodic, semantic and
// procedural memory.
type Type string

const (
	TypeEpisodic   Type = "episodic"
	TypeSemantic   Type = "semantic"
	TypeProcedural Type = "procedural"
)

// Valid reports whether t is a supported memory type.
func (t Type) Valid() bool {
	switch t {
	case TypeEpisodic, TypeSemantic, TypeProcedural:
		return true
	}
	return false
}

// Status is the lifecycle status of a Memory.
type Status string

const (
	StatusActive     Status = "active"
	StatusSuperseded Status = "superseded"
	StatusArchived   Status = "archived"
)

// Valid reports whether s is a known memory status.
func (s Status) Valid() bool {
	return s == StatusActive || s == StatusSuperseded || s == StatusArchived
}

// Memory preserves useful historical information with provenance.
type Memory struct {
	ID                  string            `json:"id"`
	Type                Type              `json:"memory_type"`
	Content             string            `json:"content"`
	Summary             string            `json:"summary,omitempty"`
	SourceExperienceIDs []string          `json:"source_experience_ids"`
	SourceEventIDs      []string          `json:"source_event_ids,omitempty"`
	Tags                []string          `json:"tags,omitempty"`
	Status              Status            `json:"status"`
	CreatedAt           time.Time         `json:"created_at"`
	UpdatedAt           time.Time         `json:"updated_at"`
	Metadata            map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes string slices (trimmed, unique,
// first-seen order) and converts timestamps to UTC.
func (m *Memory) Normalize() {
	m.ID = strings.TrimSpace(m.ID)
	m.Type = Type(strings.TrimSpace(string(m.Type)))
	m.Content = strings.TrimSpace(m.Content)
	m.Summary = strings.TrimSpace(m.Summary)
	m.Status = Status(strings.TrimSpace(string(m.Status)))
	m.SourceExperienceIDs = normalizeStrings(m.SourceExperienceIDs)
	m.SourceEventIDs = normalizeStrings(m.SourceEventIDs)
	m.Tags = normalizeStrings(m.Tags)
	m.CreatedAt = m.CreatedAt.UTC()
	m.UpdatedAt = m.UpdatedAt.UTC()
}

// Validate checks the Memory invariants and reports every problem at once.
func (m Memory) Validate() error {
	var problems []string
	if strings.TrimSpace(m.ID) == "" {
		problems = append(problems, "id is required")
	}
	if !m.Type.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported memory_type %q (supported: episodic, semantic, procedural)", m.Type))
	}
	if strings.TrimSpace(m.Content) == "" {
		problems = append(problems, "content is required")
	}
	if !m.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: active, superseded, archived)", m.Status))
	}
	if len(m.SourceExperienceIDs) == 0 {
		problems = append(problems, "source_experience_ids must contain at least one experience id")
	}
	if hasEmpty(m.SourceExperienceIDs) {
		problems = append(problems, "source_experience_ids must not contain empty values")
	}
	if hasEmpty(m.SourceEventIDs) {
		problems = append(problems, "source_event_ids must not contain empty values")
	}
	if hasEmpty(m.Tags) {
		problems = append(problems, "tags must not contain empty values")
	}
	if m.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if m.UpdatedAt.IsZero() {
		problems = append(problems, "updated_at is required")
	}
	if !m.CreatedAt.IsZero() && !m.UpdatedAt.IsZero() && m.UpdatedAt.Before(m.CreatedAt) {
		problems = append(problems, "updated_at must not be before created_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid memory: %s", strings.Join(problems, "; "))
	}
	return nil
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
