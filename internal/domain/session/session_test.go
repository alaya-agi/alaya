package session_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/session"
)

func TestSessionValidate(t *testing.T) {
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	valid := session.Session{ID: "session-1", AgentID: "agent-1", StartedAt: start, Status: session.StatusActive}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid session rejected: %v", err)
	}
	ended := start.Add(time.Minute)
	valid.EndedAt = &ended
	valid.Status = session.StatusEnded
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid ended session rejected: %v", err)
	}
	beforeStart := start.Add(-time.Second)
	cases := []struct {
		name   string
		mutate func(*session.Session)
		want   string
	}{
		{"missing id", func(s *session.Session) { s.ID = "" }, "id is required"},
		{"missing agent", func(s *session.Session) { s.AgentID = "" }, "agent_id is required"},
		{"missing started_at", func(s *session.Session) { s.StartedAt = time.Time{} }, "started_at is required"},
		{"invalid status", func(s *session.Session) { s.Status = "paused" }, "unsupported status"},
		{"ended before started", func(s *session.Session) { s.EndedAt = &beforeStart; s.Status = session.StatusEnded }, "ended_at must not be before started_at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := valid
			tc.mutate(&s)
			err := s.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestSessionStartEnd(t *testing.T) {
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	s := session.Session{ID: "s", AgentID: "a", Status: session.StatusEnded}
	s.Start(start)
	if s.Status != session.StatusActive || !s.StartedAt.Equal(start) || s.EndedAt != nil {
		t.Errorf("Start produced %+v", s)
	}
	s.End(end)
	if s.Status != session.StatusEnded || s.EndedAt == nil || !s.EndedAt.Equal(end) {
		t.Errorf("End produced %+v", s)
	}
	// Normalize converts an offset ended_at to UTC.
	zone := time.FixedZone("UTC+8", 8*3600)
	offsetEnd := time.Date(2026, 2, 1, 20, 0, 0, 0, zone)
	s.EndedAt = &offsetEnd
	s.Normalize()
	if s.EndedAt.Location() != time.UTC || s.EndedAt.Hour() != 12 {
		t.Errorf("ended_at not normalized: %v", s.EndedAt)
	}
}

func TestSessionObserveLifecycleMonotonic(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)
	zone := time.FixedZone("UTC+8", 8*60*60)

	// A session first observed through session.ended starts ended at its end
	// time; a later-arriving earlier start refines StartedAt without reopening.
	s := session.Session{ID: "s", AgentID: "a", StartedAt: end, EndedAt: &end, Status: session.StatusEnded}
	changed, err := s.ObserveStarted(base.In(zone))
	if err != nil || !changed {
		t.Fatalf("ObserveStarted(10:00) = %v, %v; want true, nil", changed, err)
	}
	if s.Status != session.StatusEnded || s.EndedAt == nil || !s.EndedAt.Equal(end) {
		t.Errorf("ObserveStarted reopened or changed the end: %+v", s)
	}
	if !s.StartedAt.Equal(base) || s.StartedAt.Location() != time.UTC {
		t.Errorf("StartedAt = %v, want UTC %v", s.StartedAt, base)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate after out-of-order start: %v", err)
	}

	// Duplicate or later start does not move StartedAt forward.
	if changed, err := s.ObserveStarted(base); err != nil || changed {
		t.Errorf("duplicate ObserveStarted = %v, %v; want false, nil", changed, err)
	}
	if changed, err := s.ObserveStarted(base.Add(30 * time.Minute)); err != nil || changed {
		t.Errorf("later ObserveStarted = %v, %v; want false, nil", changed, err)
	}
	if !s.StartedAt.Equal(base) {
		t.Errorf("StartedAt moved forward to %v", s.StartedAt)
	}

	// An earlier start tightens StartedAt (earliest start wins).
	earlier := base.Add(-30 * time.Minute)
	if changed, err := s.ObserveStarted(earlier); err != nil || !changed {
		t.Errorf("earlier ObserveStarted = %v, %v; want true, nil", changed, err)
	}
	if !s.StartedAt.Equal(earlier) {
		t.Errorf("StartedAt = %v, want %v", s.StartedAt, earlier)
	}

	// A start that occurred after the recorded end is a genuine conflict.
	beforeConflict := s
	if changed, err := s.ObserveStarted(end.Add(time.Minute)); !errors.Is(err, session.ErrLifecycleConflict) || changed {
		t.Errorf("conflicting ObserveStarted = %v, %v; want ErrLifecycleConflict", changed, err)
	}
	if s.Status != beforeConflict.Status || !s.StartedAt.Equal(beforeConflict.StartedAt) || !s.EndedAt.Equal(*beforeConflict.EndedAt) {
		t.Errorf("conflicting ObserveStarted mutated session: %+v", s)
	}

	// Terminal state is irreversible: repeated ends keep the first EndedAt.
	if changed, err := s.ObserveEnded(end.Add(time.Hour)); err != nil || changed {
		t.Errorf("duplicate ObserveEnded = %v, %v; want false, nil", changed, err)
	}
	if s.EndedAt == nil || !s.EndedAt.Equal(end) {
		t.Errorf("duplicate ObserveEnded changed EndedAt: %v", s.EndedAt)
	}
}

func TestSessionObserveEndedValidation(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	end := base.Add(time.Hour)

	// An end that occurred before the start is a genuine conflict.
	s := session.Session{ID: "s", AgentID: "a", StartedAt: base, Status: session.StatusActive}
	if changed, err := s.ObserveEnded(base.Add(-time.Second)); !errors.Is(err, session.ErrLifecycleConflict) || changed {
		t.Fatalf("ObserveEnded before start = %v, %v; want ErrLifecycleConflict", changed, err)
	}
	if s.Status != session.StatusActive || s.EndedAt != nil {
		t.Errorf("conflicting ObserveEnded mutated session: %+v", s)
	}

	// A valid end sets the terminal state once; a later end keeps the first.
	if changed, err := s.ObserveEnded(end); err != nil || !changed {
		t.Fatalf("ObserveEnded = %v, %v; want true, nil", changed, err)
	}
	if s.Status != session.StatusEnded || s.EndedAt == nil || !s.EndedAt.Equal(end) {
		t.Errorf("ObserveEnded produced %+v", s)
	}
	zone := time.FixedZone("UTC+8", 8*60*60)
	if changed, err := s.ObserveEnded(end.Add(time.Hour).In(zone)); err != nil || changed {
		t.Errorf("second ObserveEnded = %v, %v; want false, nil", changed, err)
	}
	if !s.EndedAt.Equal(end) || s.EndedAt.Location() != time.UTC {
		t.Errorf("EndedAt = %v, want UTC %v", s.EndedAt, end)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}
