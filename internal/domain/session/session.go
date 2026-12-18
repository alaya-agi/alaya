// Package session defines the Agent execution session entity.
package session

import (
	"fmt"
	"strings"
	"time"
)

// Status is the lifecycle status of a session.
type Status string

const (
	StatusActive Status = "active"
	StatusEnded  Status = "ended"
)

// Valid reports whether s is a known session status.
func (s Status) Valid() bool {
	return s == StatusActive || s == StatusEnded
}

// Session represents an Agent execution session. A session may contain
// multiple tasks.
type Session struct {
	ID        string            `json:"id"`
	AgentID   string            `json:"agent_id"`
	StartedAt time.Time         `json:"started_at"`
	EndedAt   *time.Time        `json:"ended_at,omitempty"`
	Status    Status            `json:"status"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// Normalize converts timestamps to UTC.
func (s *Session) Normalize() {
	s.StartedAt = s.StartedAt.UTC()
	if s.EndedAt != nil {
		t := s.EndedAt.UTC()
		s.EndedAt = &t
	}
}

// Validate checks the Session invariants.
func (s Session) Validate() error {
	var problems []string
	if strings.TrimSpace(s.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(s.AgentID) == "" {
		problems = append(problems, "agent_id is required")
	}
	if s.StartedAt.IsZero() {
		problems = append(problems, "started_at is required")
	}
	if !s.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: active, ended)", s.Status))
	}
	if s.EndedAt != nil && !s.StartedAt.IsZero() && s.EndedAt.Before(s.StartedAt) {
		problems = append(problems, "ended_at must not be before started_at")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid session: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Start marks the session active with the given start time.
func (s *Session) Start(at time.Time) {
	at = at.UTC()
	s.Status = StatusActive
	s.StartedAt = at
	s.EndedAt = nil
}

// End marks the session ended at the given time.
func (s *Session) End(at time.Time) {
	at = at.UTC()
	s.Status = StatusEnded
	s.EndedAt = &at
}
