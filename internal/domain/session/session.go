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
// state transition for callers that own the session lifecycle; ingestion
// merges immutable lifecycle events by recomputing the projection from event
// history with ApplyProjection (see also ObserveStarted/ObserveEnded) because
// Start can reopen an ended session.
func (s *Session) Start(at time.Time) {
	at = at.UTC()
	s.Status = StatusActive
	s.StartedAt = at
	s.EndedAt = nil
}

// End marks the session ended at the given time. See ApplyProjection and
// ObserveEnded for the monotonic event-merging semantics.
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
// The terminal state is irreversible and tie-broken by occurrence time: the
// earliest recorded end wins, so later or duplicate ended events never move
// EndedAt forward. An end that occurred before StartedAt is a genuine
// lifecycle conflict and returns an error wrapping ErrLifecycleConflict.
func (s *Session) ObserveEnded(at time.Time) (bool, error) {
	at = at.UTC()
	if !s.StartedAt.IsZero() && at.Before(s.StartedAt) {
		return false, fmt.Errorf("%w: session %q started at %s, cannot end at %s",
			ErrLifecycleConflict, s.ID, s.StartedAt.Format(time.RFC3339Nano), at.Format(time.RFC3339Nano))
	}
	changed := false
	switch {
	case s.Status != StatusEnded || s.EndedAt == nil:
		s.Status = StatusEnded
		endCopy := at
		s.EndedAt = &endCopy
		changed = true
	case at.Before(*s.EndedAt):
		endCopy := at
		s.EndedAt = &endCopy
		changed = true
	}
	return changed, nil
}

// ProjectionInputs holds the occurrence times of immutable events that carry
// a session ID. All contains every accepted event for the session (including
// Starts and Ends); Starts and Ends additionally classify the accepted
// session lifecycle events.
type ProjectionInputs struct {
	Starts []time.Time
	Ends   []time.Time
	All    []time.Time
}

// ApplyProjection recomputes the derived lifecycle state from the complete
// set of accepted event occurrence times and reports whether the session
// changed.
//
// The projection is deterministic and independent of arrival order for any
// mutually consistent event set:
//
//   - StartedAt is the earliest occurrence time among all accepted session
//     events (All, plus Starts and Ends defensively) when any input is present;
//     otherwise the existing StartedAt is kept.
//   - EndedAt is the earliest occurrence time among Ends; it is nil when there
//     are no ended events.
//   - Status is ended when Ends is non-empty, active otherwise.
//   - Consistency invariant: every started event must occur at or before every
//     ended event (max(Starts) <= min(Ends)). Equal timestamps are allowed. An
//     input that violates the invariant returns an error wrapping
//     ErrLifecycleConflict and leaves the session unchanged.
func (s *Session) ApplyProjection(in ProjectionInputs) (bool, error) {
	var maxStart time.Time
	for i, at := range in.Starts {
		at = at.UTC()
		if i == 0 || at.After(maxStart) {
			maxStart = at
		}
	}
	var minEnd time.Time
	for i, at := range in.Ends {
		at = at.UTC()
		if i == 0 || at.Before(minEnd) {
			minEnd = at
		}
	}
	if len(in.Starts) > 0 && len(in.Ends) > 0 && maxStart.After(minEnd) {
		return false, fmt.Errorf("%w: session %q has session.started at %s after session.ended at %s",
			ErrLifecycleConflict, s.ID, maxStart.Format(time.RFC3339Nano), minEnd.Format(time.RFC3339Nano))
	}

	started := s.StartedAt.UTC()
	earliestSet := false
	for _, list := range [][]time.Time{in.All, in.Starts, in.Ends} {
		for _, at := range list {
			at = at.UTC()
			if !earliestSet || at.Before(started) {
				started = at
				earliestSet = true
			}
		}
	}
	if !earliestSet {
		started = s.StartedAt.UTC()
	}

	status := StatusActive
	var ended *time.Time
	if len(in.Ends) > 0 {
		status = StatusEnded
		endCopy := minEnd
		ended = &endCopy
	}

	changed := !s.StartedAt.Equal(started) ||
		s.Status != status ||
		!timePtrEqual(s.EndedAt, ended)
	if changed {
		s.StartedAt = started
		s.Status = status
		s.EndedAt = ended
	}
	return changed, nil
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
