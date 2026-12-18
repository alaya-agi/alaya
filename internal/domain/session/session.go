// Package session defines the Agent execution session entity.
package session

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrLifecycleConflict reports lifecycle events whose occurrence times
// contradict the derived session state (for example a start that occurred
// after the recorded end, or an end that occurred before the start).
var ErrLifecycleConflict = errors.New("session: conflicting lifecycle timestamps")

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

// Start marks the session active with the given start time. It is a direct
// state transition for callers that own the session lifecycle; merging
// immutable lifecycle events (which may arrive out of order) must use
// ObserveStarted and ObserveEnded instead because Start can reopen an ended
// session.
func (s *Session) Start(at time.Time) {
	at = at.UTC()
	s.Status = StatusActive
	s.StartedAt = at
	s.EndedAt = nil
}

// End marks the session ended at the given time. See ObserveEnded for the
// monotonic event-merging semantics.
func (s *Session) End(at time.Time) {
	at = at.UTC()
	s.Status = StatusEnded
	s.EndedAt = &at
}

// ObserveStarted merges a session.started event occurrence time into the
// derived session state and reports whether the session changed.
//
// It never reopens an ended session. A stale start that occurred at or before
// the recorded end can only refine StartedAt earlier (the earliest observed
// start wins); a start that occurred after EndedAt is a genuine lifecycle
// conflict and returns an error wrapping ErrLifecycleConflict.
func (s *Session) ObserveStarted(at time.Time) (bool, error) {
	at = at.UTC()
	if s.EndedAt != nil && at.After(*s.EndedAt) {
		return false, fmt.Errorf("%w: session %q ended at %s, cannot start at %s",
			ErrLifecycleConflict, s.ID, s.EndedAt.Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
	}
	if s.StartedAt.IsZero() || at.Before(s.StartedAt) {
		s.StartedAt = at
		return true, nil
	}
	return false, nil
}

// ObserveEnded merges a session.ended event occurrence time into the derived
// session state and reports whether the session changed.
//
// The terminal state is irreversible: the first recorded end (status and
// EndedAt) is preserved and later ended events do not overwrite it, matching
// Task.Finish terminal semantics. An end that occurred before StartedAt is a
// genuine lifecycle conflict and returns an error wrapping ErrLifecycleConflict.
func (s *Session) ObserveEnded(at time.Time) (bool, error) {
	at = at.UTC()
	if s.Status == StatusEnded && s.EndedAt != nil {
		return false, nil
	}
	if !s.StartedAt.IsZero() && at.Before(s.StartedAt) {
		return false, fmt.Errorf("%w: session %q started at %s, cannot end at %s",
			ErrLifecycleConflict, s.ID, s.StartedAt.Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
	}
	s.Status = StatusEnded
	s.EndedAt = &at
	return true, nil
}
