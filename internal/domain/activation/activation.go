// Package activation defines the persisted Seed activation record: evidence
// that a Seed was activated for a particular task/context.
//
// An activation is recorded independently from any causal contribution claim.
// It is not a Seed field, not an activation counter on the Seed and never
// modifies the Seed's state. The package depends only on the standard library.
package activation

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Activation records one contextual activation of a Seed for a task.
type Activation struct {
	ID              string            `json:"id"`
	SeedID          string            `json:"seed_id"`
	TaskID          string            `json:"task_id"`
	AgentID         string            `json:"agent_id,omitempty"`
	SessionID       string            `json:"session_id,omitempty"`
	Relevance       float64           `json:"relevance"`
	Activation      float64           `json:"activation"`
	Rationale       string            `json:"rationale,omitempty"`
	TaskDescription string            `json:"task_description,omitempty"`
	Context         string            `json:"context,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	Metadata        map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, converts the timestamp to UTC and copies
// metadata so the normalized record does not share the caller's map.
func (a *Activation) Normalize() {
	a.ID = strings.TrimSpace(a.ID)
	a.SeedID = strings.TrimSpace(a.SeedID)
	a.TaskID = strings.TrimSpace(a.TaskID)
	a.AgentID = strings.TrimSpace(a.AgentID)
	a.SessionID = strings.TrimSpace(a.SessionID)
	a.Rationale = strings.TrimSpace(a.Rationale)
	a.TaskDescription = strings.TrimSpace(a.TaskDescription)
	a.Context = strings.TrimSpace(a.Context)
	a.CreatedAt = a.CreatedAt.UTC()
	if a.Metadata != nil {
		metadata := make(map[string]string, len(a.Metadata))
		for k, v := range a.Metadata {
			metadata[k] = v
		}
		a.Metadata = metadata
	}
}

// Validate checks the activation invariants and reports every problem at once.
func (a Activation) Validate() error {
	var problems []string
	if strings.TrimSpace(a.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(a.SeedID) == "" {
		problems = append(problems, "seed_id is required")
	}
	if strings.TrimSpace(a.TaskID) == "" {
		problems = append(problems, "task_id is required")
	}
	if !validScore(a.Relevance) {
		problems = append(problems, "relevance must be between 0 and 1")
	}
	if !validScore(a.Activation) {
		problems = append(problems, "activation must be between 0 and 1")
	}
	if a.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid seed activation: %s", strings.Join(problems, "; "))
	}
	return nil
}

func validScore(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}
