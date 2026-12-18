package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
	"github.com/alaya-agi/alaya/migrations"
)

func TestLifecycleStoreRoundTripAndErrors(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := NewLifecycleStore(db)
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)

	err := store.Transaction(ctx, func(tx lifecycle.Tx) error {
		if err := tx.CreateAgent(ctx, agent.Agent{
			ID: "agent-a", Name: "Agent A", Provider: "claude-code", Version: "1.2",
			CreatedAt: base, Metadata: map[string]string{"env": "test"},
		}); err != nil {
			return err
		}
		if err := tx.CreateSession(ctx, session.Session{
			ID: "session-1", AgentID: "agent-a", StartedAt: base.Add(time.Minute),
			Status: session.StatusActive, Metadata: map[string]string{"m": "v"},
		}); err != nil {
			return err
		}
		if err := tx.CreateTask(ctx, task.Task{
			ID: "task-early", SessionID: "session-1", AgentID: "agent-a", Title: "Early",
			Status: task.StatusActive, StartedAt: base.Add(2 * time.Minute),
			Metadata: map[string]string{"k": "1"},
		}); err != nil {
			return err
		}
		if err := tx.CreateTask(ctx, task.Task{
			ID: "task-late", SessionID: "", AgentID: "agent-a", Title: "Late without session",
			Status: task.StatusActive, StartedAt: base.Add(3 * time.Minute),
		}); err != nil {
			return err
		}
		return tx.InsertEvent(ctx, event.LifecycleEvent{
			ID: "evt-1", ProtocolVersion: "1",
			Source:  event.EventSource{Provider: "claude-code", Adapter: "jsonl", ProviderVersion: "1.2"},
			AgentID: "agent-a", SessionID: "session-1", TaskID: "task-early",
			EventType:  event.EventPromptSubmitted,
			OccurredAt: base, ObservedAt: base.Add(time.Second),
			Payload:        json.RawMessage(`{"p":1}`),
			Metadata:       map[string]string{"mk": "mv"},
			CorrelationID:  "corr-1",
			IdempotencyKey: "idem-1",
			Reliability:    event.ReliabilityObserved,
		})
	})
	if err != nil {
		t.Fatalf("seed transaction: %v", err)
	}

	agents, err := store.ListAgents(ctx, 10)
	if err != nil || len(agents) != 1 {
		t.Fatalf("ListAgents = %+v, err = %v", agents, err)
	}
	if agents[0].Metadata["env"] != "test" || !agents[0].CreatedAt.Equal(base) || agents[0].CreatedAt.Location() != time.UTC {
		t.Errorf("agent round trip = %+v", agents[0])
	}

	sessions, err := store.ListSessions(ctx, lifecycle.SessionFilter{Limit: 10})
	if err != nil || len(sessions) != 1 {
		t.Fatalf("ListSessions = %+v, err = %v", sessions, err)
	}
	if sessions[0].Metadata["m"] != "v" || sessions[0].EndedAt != nil || !sessions[0].StartedAt.Equal(base.Add(time.Minute)) {
		t.Errorf("session round trip = %+v", sessions[0])
	}

	tasks, err := store.ListTasks(ctx, lifecycle.TaskFilter{Limit: 10})
	if err != nil || len(tasks) != 2 {
		t.Fatalf("ListTasks = %+v, err = %v", tasks, err)
	}
	if tasks[0].ID != "task-late" || tasks[1].ID != "task-early" {
		t.Errorf("tasks not ordered by started_at desc: %+v", tasks)
	}
	if tasks[0].SessionID != "" || tasks[0].Metadata == nil || len(tasks[0].Metadata) != 0 {
		t.Errorf("task without session round trip = %+v", tasks[0])
	}
	if tasks[1].Metadata["k"] != "1" || tasks[1].SessionID != "session-1" {
		t.Errorf("task-early round trip = %+v", tasks[1])
	}

	evt, err := store.GetEvent(ctx, "evt-1")
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if evt.SessionID != "session-1" || evt.TaskID != "task-early" || evt.CorrelationID != "corr-1" ||
		evt.IdempotencyKey != "idem-1" || evt.Reliability != event.ReliabilityObserved ||
		evt.Source.ProviderVersion != "1.2" || string(evt.Payload) != `{"p":1}` ||
		len(evt.RawEvent) != 0 || evt.Metadata["mk"] != "mv" ||
		!evt.OccurredAt.Equal(base) || !evt.ObservedAt.Equal(base.Add(time.Second)) ||
		evt.OccurredAt.Location() != time.UTC {
		t.Errorf("event round trip = %+v", evt)
	}
	byKey, err := store.GetEventByIdempotencyKey(ctx, "idem-1")
	if err != nil || byKey.ID != "evt-1" {
		t.Errorf("GetEventByIdempotencyKey = %+v, err = %v", byKey, err)
	}
	if _, err := store.GetEvent(ctx, "missing"); !errors.Is(err, lifecycle.ErrNotFound) {
		t.Errorf("GetEvent missing error = %v", err)
	}
	if _, err := store.GetEventByIdempotencyKey(ctx, "missing"); !errors.Is(err, lifecycle.ErrNotFound) {
		t.Errorf("GetEventByIdempotencyKey missing error = %v", err)
	}

	// Transactional lookups and updates.
	err = store.Transaction(ctx, func(tx lifecycle.Tx) error {
		if _, err := tx.GetAgent(ctx, "missing"); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("GetAgent missing error = %v", err)
		}
		if _, err := tx.GetSession(ctx, "missing"); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("GetSession missing error = %v", err)
		}
		if _, err := tx.GetTask(ctx, "missing"); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("GetTask missing error = %v", err)
		}
		active, err := tx.FindActiveTaskBySession(ctx, "session-1")
		if err != nil || active.ID != "task-early" {
			t.Errorf("FindActiveTaskBySession = %+v, err = %v", active, err)
		}
		if _, err := tx.FindActiveTaskBySession(ctx, "no-session"); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("FindActiveTaskBySession missing error = %v", err)
		}
		corr, err := tx.FindTaskByCorrelationID(ctx, "corr-1")
		if err != nil || corr.ID != "task-early" {
			t.Errorf("FindTaskByCorrelationID = %+v, err = %v", corr, err)
		}
		if _, err := tx.FindTaskByCorrelationID(ctx, "corr-missing"); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("FindTaskByCorrelationID missing error = %v", err)
		}
		if err := tx.UpdateTask(ctx, task.Task{ID: "missing", AgentID: "agent-a", Title: "x", Status: task.StatusActive, StartedAt: base}); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("UpdateTask missing error = %v", err)
		}
		if err := tx.UpdateSession(ctx, session.Session{ID: "missing", AgentID: "agent-a", StartedAt: base, Status: session.StatusActive}); !errors.Is(err, lifecycle.ErrNotFound) {
			t.Errorf("UpdateSession missing error = %v", err)
		}

		// Update session and task within the same transaction.
		sess, err := tx.GetSession(ctx, "session-1")
		if err != nil {
			return err
		}
		sess.End(base.Add(2 * time.Hour))
		sess.Normalize()
		if err := tx.UpdateSession(ctx, *sess); err != nil {
			return err
		}
		late, err := tx.GetTask(ctx, "task-late")
		if err != nil {
			return err
		}
		late.Title = "Updated late task"
		completedAt := base.Add(50 * time.Minute)
		late.Status = task.StatusCompleted
		late.CompletedAt = &completedAt
		late.Normalize()
		return tx.UpdateTask(ctx, *late)
	})
	if err != nil {
		t.Fatalf("lookup/update transaction: %v", err)
	}

	sessions, err = store.ListSessions(ctx, lifecycle.SessionFilter{})
	if err != nil || len(sessions) != 1 || sessions[0].Status != session.StatusEnded || sessions[0].EndedAt == nil || !sessions[0].EndedAt.Equal(base.Add(2*time.Hour)) {
		t.Errorf("updated session = %+v, err = %v", sessions, err)
	}
	tasks, err = store.ListTasks(ctx, lifecycle.TaskFilter{Status: task.StatusCompleted})
	if err != nil || len(tasks) != 1 || tasks[0].ID != "task-late" || tasks[0].Title != "Updated late task" ||
		tasks[0].CompletedAt == nil || !tasks[0].CompletedAt.Equal(base.Add(50*time.Minute)) {
		t.Errorf("updated task = %+v, err = %v", tasks, err)
	}

	// Duplicate idempotency key is mapped to ErrDuplicateIdempotencyKey.
	dupKey := event.LifecycleEvent{
		ID: "evt-dup-key", ProtocolVersion: "1",
		Source:     event.EventSource{Provider: "claude-code", Adapter: "jsonl"},
		AgentID:    "agent-a",
		EventType:  event.EventPromptSubmitted,
		OccurredAt: base, ObservedAt: base,
		Payload:        json.RawMessage(`{}`),
		IdempotencyKey: "idem-1",
		Reliability:    event.ReliabilityObserved,
	}
	err = store.Transaction(ctx, func(tx lifecycle.Tx) error {
		return tx.InsertEvent(ctx, dupKey)
	})
	if !errors.Is(err, lifecycle.ErrDuplicateIdempotencyKey) {
		t.Errorf("duplicate key error = %v, want ErrDuplicateIdempotencyKey", err)
	}

	// Duplicate event ID with a different idempotency key maps to ErrDuplicateEventID.
	dupID := dupKey
	dupID.ID = "evt-1"
	dupID.IdempotencyKey = "idem-other"
	err = store.Transaction(ctx, func(tx lifecycle.Tx) error {
		return tx.InsertEvent(ctx, dupID)
	})
	if !errors.Is(err, lifecycle.ErrDuplicateEventID) {
		t.Errorf("duplicate id error = %v, want ErrDuplicateEventID", err)
	}

	// Two distinct tasks sharing a correlation ID make correlation ambiguous.
	err = store.Transaction(ctx, func(tx lifecycle.Tx) error {
		return tx.InsertEvent(ctx, event.LifecycleEvent{
			ID: "evt-2", ProtocolVersion: "1",
			Source:  event.EventSource{Provider: "claude-code", Adapter: "jsonl"},
			AgentID: "agent-a", TaskID: "task-late",
			EventType:  event.EventTaskStarted,
			OccurredAt: base.Add(10 * time.Minute), ObservedAt: base.Add(10 * time.Minute),
			Payload:        json.RawMessage(`{}`),
			CorrelationID:  "corr-1",
			IdempotencyKey: "idem-2",
			Reliability:    event.ReliabilityObserved,
		})
	})
	if err != nil {
		t.Fatalf("insert second correlated event: %v", err)
	}
	err = store.Transaction(ctx, func(tx lifecycle.Tx) error {
		_, err := tx.FindTaskByCorrelationID(ctx, "corr-1")
		return err
	})
	if !errors.Is(err, lifecycle.ErrAmbiguousCorrelation) {
		t.Errorf("ambiguous correlation error = %v, want ErrAmbiguousCorrelation", err)
	}
}
