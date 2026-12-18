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

	// Terminal state is irreversible: later ends never move EndedAt forward.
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
func TestSessionObserveEndedEarliestWins(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	zone := time.FixedZone("UTC+8", 8*60*60)
	s := session.Session{ID: "s", AgentID: "a", StartedAt: base, Status: session.StatusActive}
	late := base.Add(2 * time.Hour)
	earlier := base.Add(time.Hour)
	if changed, err := s.ObserveEnded(late.In(zone)); err != nil || !changed {
		t.Fatalf("ObserveEnded(late) = %v, %v; want true, nil", changed, err)
	}
	if s.EndedAt == nil || !s.EndedAt.Equal(late) || s.EndedAt.Location() != time.UTC {
		t.Fatalf("EndedAt after late end = %v, want UTC %v", s.EndedAt, late)
	}
	// An earlier end arriving later tightens EndedAt (earliest occurrence wins).
	if changed, err := s.ObserveEnded(earlier); err != nil || !changed {
		t.Fatalf("ObserveEnded(earlier) = %v, %v; want true, nil", changed, err)
	}
	if s.Status != session.StatusEnded || s.EndedAt == nil || !s.EndedAt.Equal(earlier) {
		t.Fatalf("EndedAt after earlier end = %v, want %v", s.EndedAt, earlier)
	}
	// Equal or later ends are no-ops.
	if changed, err := s.ObserveEnded(earlier); err != nil || changed {
		t.Errorf("duplicate ObserveEnded = %v, %v; want false, nil", changed, err)
	}
	if changed, err := s.ObserveEnded(late); err != nil || changed {
		t.Errorf("later ObserveEnded = %v, %v; want false, nil", changed, err)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestSessionApplyProjectionOrderIndependent(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	zone := time.FixedZone("UTC+8", 8*60*60)
	type projectionEvent struct {
		at    time.Time
		start bool
		end   bool
	}
	events := []projectionEvent{
		{at: base, start: true},
		{at: base.Add(30 * time.Minute), start: true},
		{at: base.Add(time.Hour), end: true},
		{at: base.Add(90 * time.Minute), end: true},
	}
	orderings := [][]int{
		{0, 1, 2, 3},
		{3, 2, 1, 0},
		{1, 3, 0, 2},
		{2, 0, 3, 1},
	}
	// The earliest session event is a non-lifecycle event before every
	// lifecycle event; StartedAt derives from it independent of arrival order.
	earliest := base.Add(-10 * time.Minute)
	var want session.Session
	for i, order := range orderings {
		in := session.ProjectionInputs{All: []time.Time{earliest}}
		for _, idx := range order {
			ev := events[idx]
			at := ev.at.In(zone)
			in.All = append(in.All, at)
			if ev.start {
				in.Starts = append(in.Starts, at)
			}
			if ev.end {
				in.Ends = append(in.Ends, at)
			}
		}
		s := session.Session{ID: "s", AgentID: "a"}
		changed, err := s.ApplyProjection(in)
		if err != nil || !changed {
			t.Fatalf("order %d: ApplyProjection = %v, %v; want true, nil", i, changed, err)
		}
		// Earliest session event, earliest end, terminal status; timestamps UTC.
		if !s.StartedAt.Equal(earliest) || s.StartedAt.Location() != time.UTC {
			t.Errorf("order %d: StartedAt = %v, want UTC %v", i, s.StartedAt, earliest)
		}
		if s.Status != session.StatusEnded || s.EndedAt == nil || !s.EndedAt.Equal(base.Add(time.Hour)) || s.EndedAt.Location() != time.UTC {
			t.Errorf("order %d: EndedAt/Status = %v/%v, want UTC %v/ended", i, s.EndedAt, s.Status, base.Add(time.Hour))
		}
		if err := s.Validate(); err != nil {
			t.Errorf("order %d: Validate: %v", i, err)
		}
		if changed, err := s.ApplyProjection(in); err != nil || changed {
			t.Errorf("order %d: reapply = %v, %v; want false, nil", i, changed, err)
		}
		if i == 0 {
			want = s
			continue
		}
		if s.Status != want.Status || !s.StartedAt.Equal(want.StartedAt) || (s.EndedAt == nil) != (want.EndedAt == nil) ||
			(s.EndedAt != nil && !s.EndedAt.Equal(*want.EndedAt)) {
			t.Errorf("order %d produced %+v, want %+v", i, s, want)
		}
	}
}

func TestSessionApplyProjectionEdgeCases(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)

	// Equal occurrence timestamps are allowed (zero-duration session).
	s := session.Session{ID: "s", AgentID: "a"}
	changed, err := s.ApplyProjection(session.ProjectionInputs{
		Starts: []time.Time{base},
		Ends:   []time.Time{base},
		All:    []time.Time{base, base},
	})
	if err != nil || !changed {
		t.Fatalf("equal timestamps ApplyProjection = %v, %v; want true, nil", changed, err)
	}
	if s.Status != session.StatusEnded || !s.StartedAt.Equal(base) || s.EndedAt == nil || !s.EndedAt.Equal(base) {
		t.Errorf("zero-duration projection = %+v", s)
	}
	if err := s.Validate(); err != nil {
		t.Errorf("Validate equal timestamps: %v", err)
	}

	// An ended-only session derives StartedAt from the earliest accepted event
	// and EndedAt from the earliest ended event (earliest end tie-break).
	endedOnly := session.Session{ID: "s", AgentID: "a"}
	changed, err = endedOnly.ApplyProjection(session.ProjectionInputs{
		Ends: []time.Time{base.Add(2 * time.Hour), base.Add(time.Hour)},
		All:  []time.Time{base.Add(2 * time.Hour), base.Add(time.Hour)},
	})
	if err != nil || !changed {
		t.Fatalf("ended-only ApplyProjection = %v, %v; want true, nil", changed, err)
	}
	if endedOnly.Status != session.StatusEnded || !endedOnly.StartedAt.Equal(base.Add(time.Hour)) ||
		endedOnly.EndedAt == nil || !endedOnly.EndedAt.Equal(base.Add(time.Hour)) {
		t.Errorf("ended-only projection = %+v", endedOnly)
	}

	// A non-lifecycle event earlier than the end acts as the earliest session
	// event and keeps an end-before-provisional-start pair consistent.
	nonLifecycle := session.Session{ID: "s", AgentID: "a"}
	changed, err = nonLifecycle.ApplyProjection(session.ProjectionInputs{
		Ends: []time.Time{base.Add(4 * time.Minute)},
		All:  []time.Time{base.Add(5 * time.Minute), base.Add(4 * time.Minute)},
	})
	if err != nil || !changed {
		t.Fatalf("non-lifecycle ApplyProjection = %v, %v; want true, nil", changed, err)
	}
	if nonLifecycle.Status != session.StatusEnded || !nonLifecycle.StartedAt.Equal(base.Add(4*time.Minute)) ||
		nonLifecycle.EndedAt == nil || !nonLifecycle.EndedAt.Equal(base.Add(4*time.Minute)) {
		t.Errorf("non-lifecycle projection = %+v", nonLifecycle)
	}
	if err := nonLifecycle.Validate(); err != nil {
		t.Errorf("Validate non-lifecycle projection: %v", err)
	}

	// No inputs keeps the existing projection.
	existing := session.Session{ID: "s", AgentID: "a", StartedAt: base, Status: session.StatusActive}
	changed, err = existing.ApplyProjection(session.ProjectionInputs{})
	if err != nil || changed || existing.Status != session.StatusActive || !existing.StartedAt.Equal(base) || existing.EndedAt != nil {
		t.Errorf("empty projection = %+v, changed=%v, err=%v; want unchanged active", existing, changed, err)
	}
}

func TestSessionApplyProjectionConflictLeavesSessionUnchanged(t *testing.T) {
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		in   session.ProjectionInputs
	}{
		{
			name: "start after end",
			in: session.ProjectionInputs{
				Starts: []time.Time{base.Add(2 * time.Hour)},
				Ends:   []time.Time{base.Add(time.Hour)},
				All:    []time.Time{base.Add(2 * time.Hour), base.Add(time.Hour)},
			},
		},
		{
			name: "any start after earliest end",
			in: session.ProjectionInputs{
				Starts: []time.Time{base, base.Add(2 * time.Hour)},
				Ends:   []time.Time{base.Add(3 * time.Hour), base.Add(time.Hour)},
				All: []time.Time{
					base, base.Add(2 * time.Hour), base.Add(3 * time.Hour), base.Add(time.Hour),
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			originalEnd := base.Add(30 * time.Minute)
			s := session.Session{
				ID: "s", AgentID: "a",
				StartedAt: base.Add(-time.Hour),
				EndedAt:   &originalEnd,
				Status:    session.StatusEnded,
			}
			before := s
			changed, err := s.ApplyProjection(tc.in)
			if !errors.Is(err, session.ErrLifecycleConflict) || changed {
				t.Fatalf("ApplyProjection = %v, %v; want ErrLifecycleConflict, false", changed, err)
			}
			if s.Status != before.Status || !s.StartedAt.Equal(before.StartedAt) ||
				(s.EndedAt == nil) != (before.EndedAt == nil) ||
				(s.EndedAt != nil && !s.EndedAt.Equal(*before.EndedAt)) {
				t.Errorf("conflicting projection mutated session: %+v, want %+v", s, before)
			}
		})
	}
}
