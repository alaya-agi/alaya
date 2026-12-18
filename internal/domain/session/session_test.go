package session_test

import (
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
