package governance

import (
	"fmt"
	"strings"
	"time"
)

// EntityType identifies the cognitive entity a transition or audit record
// belongs to.
type EntityType string

const (
	EntityProposal   EntityType = "proposal"
	EntityExperience EntityType = "experience"
	EntityMemory     EntityType = "memory"
	EntityKnowledge  EntityType = "knowledge"
	EntitySeed       EntityType = "seed"
	EntityEvaluation EntityType = "evaluation"
)

// Valid reports whether e is a known entity type.
func (e EntityType) Valid() bool {
	switch e {
	case EntityProposal, EntityExperience, EntityMemory, EntityKnowledge, EntitySeed, EntityEvaluation:
		return true
	}
	return false
}

// CognitiveTransition records an explicit state transition of a cognitive
// entity. Empty FromStatus denotes creation of a new entity.
type CognitiveTransition struct {
	ID         string            `json:"id"`
	EntityType EntityType        `json:"entity_type"`
	EntityID   string            `json:"entity_id"`
	FromStatus string            `json:"from_status,omitempty"`
	ToStatus   string            `json:"to_status"`
	Reason     string            `json:"reason,omitempty"`
	Trigger    string            `json:"trigger,omitempty"`
	Actor      string            `json:"actor,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields and converts timestamps to UTC.
func (t *CognitiveTransition) Normalize() {
	t.ID = strings.TrimSpace(t.ID)
	t.EntityType = EntityType(strings.TrimSpace(string(t.EntityType)))
	t.EntityID = strings.TrimSpace(t.EntityID)
	t.FromStatus = strings.TrimSpace(t.FromStatus)
	t.ToStatus = strings.TrimSpace(t.ToStatus)
	t.Reason = strings.TrimSpace(t.Reason)
	t.Trigger = strings.TrimSpace(t.Trigger)
	t.Actor = strings.TrimSpace(t.Actor)
	t.CreatedAt = t.CreatedAt.UTC()
}

// Validate checks the transition invariants and reports every problem at once.
func (t CognitiveTransition) Validate() error {
	var problems []string
	if strings.TrimSpace(t.ID) == "" {
		problems = append(problems, "id is required")
	}
	if !t.EntityType.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported entity_type %q", t.EntityType))
	}
	if strings.TrimSpace(t.EntityID) == "" {
		problems = append(problems, "entity_id is required")
	}
	if strings.TrimSpace(t.ToStatus) == "" {
		problems = append(problems, "to_status is required")
	}
	if t.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid cognitive transition: %s", strings.Join(problems, "; "))
	}
	return nil
}

// AuditLog records what happened to a cognitive entity, who caused it and when.
type AuditLog struct {
	ID         string            `json:"id"`
	EntityType EntityType        `json:"entity_type"`
	EntityID   string            `json:"entity_id"`
	Action     string            `json:"action"`
	Actor      string            `json:"actor,omitempty"`
	Details    string            `json:"details,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	Metadata   map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields and converts timestamps to UTC.
func (a *AuditLog) Normalize() {
	a.ID = strings.TrimSpace(a.ID)
	a.EntityType = EntityType(strings.TrimSpace(string(a.EntityType)))
	a.EntityID = strings.TrimSpace(a.EntityID)
	a.Action = strings.TrimSpace(a.Action)
	a.Actor = strings.TrimSpace(a.Actor)
	a.Details = strings.TrimSpace(a.Details)
	a.CreatedAt = a.CreatedAt.UTC()
}

// Validate checks the audit record invariants and reports every problem at once.
func (a AuditLog) Validate() error {
	var problems []string
	if strings.TrimSpace(a.ID) == "" {
		problems = append(problems, "id is required")
	}
	if !a.EntityType.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported entity_type %q", a.EntityType))
	}
	if strings.TrimSpace(a.EntityID) == "" {
		problems = append(problems, "entity_id is required")
	}
	if strings.TrimSpace(a.Action) == "" {
		problems = append(problems, "action is required")
	}
	if a.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid audit log: %s", strings.Join(problems, "; "))
	}
	return nil
}
