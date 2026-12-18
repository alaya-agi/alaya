// Package task defines the logical unit of work entity.
package task

import (
	"fmt"
	"strings"
	"time"
)

// Status is the lifecycle status of a task.
type Status string

const (
	StatusActive    Status = "active"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusAborted   Status = "aborted"
)

// Valid reports whether s is a known task status.
func (s Status) Valid() bool {
	switch s {
	case StatusActive, StatusCompleted, StatusFailed, StatusAborted:
		return true
	}
	return false
}

// Terminal reports whether s is a final task status.
func (s Status) Terminal() bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusAborted
}

// Task represents a logical unit of work. SessionID may be empty when partial
// lifecycle information did not identify a session; such a task is stored
// without a session association instead of inventing one.
type Task struct {
	ID          string            `json:"id"`
	SessionID   string            `json:"session_id,omitempty"`
	AgentID     string            `json:"agent_id"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Goal        string            `json:"goal,omitempty"`
	Status      Status            `json:"status"`
	StartedAt   time.Time         `json:"started_at"`
	CompletedAt *time.Time        `json:"completed_at,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// Normalize converts timestamps to UTC.
func (t *Task) Normalize() {
	t.StartedAt = t.StartedAt.UTC()
	if t.CompletedAt != nil {
		at := t.CompletedAt.UTC()
		t.CompletedAt = &at
	}
}

// Validate checks the Task invariants.
func (t Task) Validate() error {
	var problems []string
	if strings.TrimSpace(t.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(t.AgentID) == "" {
		problems = append(problems, "agent_id is required")
	}
	if strings.TrimSpace(t.Title) == "" {
		problems = append(problems, "title is required")
	}
	if !t.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: active, completed, failed, aborted)", t.Status))
	}
	if t.StartedAt.IsZero() {
		problems = append(problems, "started_at is required")
	}
	if t.CompletedAt != nil && !t.StartedAt.IsZero() && t.CompletedAt.Before(t.StartedAt) {
		problems = append(problems, "completed_at must not be before started_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid task: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Finish moves an active task to a terminal status at the given time. It
// returns false when the task is already terminal or status is not terminal;
// the first terminal state is preserved.
func (t *Task) Finish(status Status, at time.Time) bool {
	if t.Status.Terminal() || !status.Terminal() {
		return false
	}
	at = at.UTC()
	t.Status = status
	t.CompletedAt = &at
	return true
}
