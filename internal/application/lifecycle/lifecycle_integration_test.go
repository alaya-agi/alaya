package lifecycle_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/alaya-agi/alaya/migrations"
)

type testEnv struct {
	t      *testing.T
	path   string
	db     *sql.DB
	store  *sqlite.LifecycleStore
	ingest *lifecycle.IngestionService
	query  *lifecycle.QueryService
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWithOptions(t, lifecycle.IngestionOptions{PreserveRawPayloads: true})
}

func newTestEnvWithOptions(t *testing.T, opts lifecycle.IngestionOptions) *testEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "alaya.db")
	db, err := sqlite.Open(ctx, sqlite.Options{Path: path, BusyTimeout: 5 * time.Second, Create: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := sqlite.Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := sqlite.NewLifecycleStore(db)
	return &testEnv{
		t:      t,
		path:   path,
		db:     db,
		store:  store,
		ingest: lifecycle.NewIngestionService(store, nil, opts),
		query:  lifecycle.NewQueryService(store),
	}
}

func at(hour, minute int) time.Time {
	return time.Date(2026, 2, 1, hour, minute, 0, 0, time.UTC)
}

func baseEvent() event.LifecycleEvent {
	return event.LifecycleEvent{
		Source: event.EventSource{
			Provider:        "claude-code",
			Adapter:         "claude-code-jsonl",
			ProviderVersion: "1.0.0",
		},
		AgentID:    "agent-1",
		EventType:  event.EventPromptSubmitted,
		OccurredAt: at(10, 0),
		Payload:    json.RawMessage(`{"prompt":"hello"}`),
	}
}

func (e *testEnv) mustIngest(evt event.LifecycleEvent) lifecycle.IngestResult {
	e.t.Helper()
	res, err := e.ingest.Ingest(context.Background(), evt)
	if err != nil {
		e.t.Fatalf("ingest %s: %v", evt.EventType, err)
	}
	return res
}

func (e *testEnv) events(filter lifecycle.EventFilter) []event.LifecycleEvent {
	e.t.Helper()
	items, err := e.query.ListEvents(context.Background(), filter)
	if err != nil {
		e.t.Fatalf("list events: %v", err)
	}
	return items
}

func (e *testEnv) tasks(filter lifecycle.TaskFilter) []task.Task {
	e.t.Helper()
	items, err := e.query.ListTasks(context.Background(), filter)
	if err != nil {
		e.t.Fatalf("list tasks: %v", err)
	}
	return items
}

func (e *testEnv) session(id string) session.Session {
	e.t.Helper()
	items, err := e.query.ListSessions(context.Background(), lifecycle.SessionFilter{Limit: 1000})
	if err != nil {
		e.t.Fatalf("list sessions: %v", err)
	}
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	e.t.Fatalf("session %q not found", id)
	return session.Session{}
}

func TestRawPayloadRetentionPurgesOnlyExpiredRawEvents(t *testing.T) {
	env := newTestEnvWithOptions(t, lifecycle.IngestionOptions{
		PreserveRawPayloads: true,
		RawRetentionDays:    30,
	})
	ctx := context.Background()
	old := baseEvent()
	old.ID = "evt-old-raw"
	old.RawEvent = json.RawMessage(`{"secret":"old-raw"}`)
	env.mustIngest(old)
	cutoff := time.Now().UTC().Add(-60 * 24 * time.Hour).Format("2006-01-02T15:04:05.000000000Z")
	if _, err := env.db.ExecContext(ctx, `UPDATE events SET created_at = ? WHERE id = ?`, cutoff, old.ID); err != nil {
		t.Fatalf("age event: %v", err)
	}

	fresh := baseEvent()
	fresh.ID = "evt-fresh-raw"
	fresh.OccurredAt = at(10, 5)
	fresh.RawEvent = json.RawMessage(`{"secret":"fresh-raw"}`)
	fresh.IdempotencyKey = "evt-fresh-raw"
	if res := env.mustIngest(fresh); res.Duplicate {
		t.Fatal("fresh event unexpectedly duplicate")
	}

	items := env.events(lifecycle.EventFilter{Limit: 100})
	byID := make(map[string]event.LifecycleEvent, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	aged, ok := byID[old.ID]
	if !ok {
		t.Fatalf("aged event missing: %+v", items)
	}
	if len(aged.RawEvent) != 0 {
		t.Errorf("aged raw_event = %s, want purged", aged.RawEvent)
	}
	if string(aged.Payload) != `{"prompt":"hello"}` {
		t.Errorf("aged normalized payload = %s, want preserved", aged.Payload)
	}
	kept, ok := byID[fresh.ID]
	if !ok {
		t.Fatalf("fresh event missing: %+v", items)
	}
	if string(kept.RawEvent) != `{"secret":"fresh-raw"}` {
		t.Errorf("fresh raw_event = %s, want preserved", kept.RawEvent)
	}

	// Retention disabled (default) never clears stored raw payloads.
	noRetention := newTestEnv(t)
	evt := baseEvent()
	evt.ID = "evt-no-retention"
	evt.RawEvent = json.RawMessage(`{"secret":"keep"}`)
	evt.IdempotencyKey = "evt-no-retention"
	noRetention.mustIngest(evt)
	if _, err := noRetention.db.ExecContext(ctx, `UPDATE events SET created_at = ? WHERE id = ?`, cutoff, evt.ID); err != nil {
		t.Fatalf("age no-retention event: %v", err)
	}
	next := baseEvent()
	next.ID = "evt-next"
	next.OccurredAt = at(10, 10)
	next.IdempotencyKey = "evt-next"
	noRetention.mustIngest(next)
	got := noRetention.events(lifecycle.EventFilter{EventType: string(event.EventPromptSubmitted), Limit: 100})
	found := false
	for _, item := range got {
		if item.ID == evt.ID {
			found = true
			if string(item.RawEvent) != `{"secret":"keep"}` {
				t.Errorf("raw_event cleared with retention disabled: %s", item.RawEvent)
			}
		}
	}
	if !found {
		t.Fatal("no-retention event missing")
	}
}

func TestIngestPersistsDomainAndLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// session.started creates the agent and session but no task.
	start := baseEvent()
	start.SessionID = "session-1"
	start.EventType = event.EventSessionStarted
	start.OccurredAt = at(10, 0)
	start.Payload = json.RawMessage(`{}`)
	res := env.mustIngest(start)
	if res.Duplicate {
		t.Fatal("first ingest reported duplicate")
	}
	if res.Correlation.Basis != lifecycle.BasisUnassigned || res.Correlation.TaskID != "" || res.Correlation.CreatedTask {
		t.Errorf("session.started correlation = %+v, want unassigned", res.Correlation)
	}
	if res.Event.TaskID != "" {
		t.Errorf("session.started got task id %q", res.Event.TaskID)
	}
	if res.Event.Metadata[lifecycle.MetaCorrelationBasis] != string(lifecycle.BasisUnassigned) {
		t.Errorf("metadata = %+v", res.Event.Metadata)
	}

	agents, err := env.query.ListAgents(ctx, 10)
	if err != nil || len(agents) != 1 {
		t.Fatalf("agents = %v, err = %v", agents, err)
	}
	if agents[0].ID != "agent-1" || agents[0].Provider != "claude-code" || agents[0].Version != "1.0.0" || agents[0].Name != "agent-1" {
		t.Errorf("agent = %+v", agents[0])
	}
	sessions, err := env.query.ListSessions(ctx, lifecycle.SessionFilter{})
	if err != nil || len(sessions) != 1 {
		t.Fatalf("sessions = %v, err = %v", sessions, err)
	}
	if sessions[0].ID != "session-1" || string(sessions[0].Status) != "active" || !sessions[0].StartedAt.Equal(at(10, 0)) || sessions[0].EndedAt != nil {
		t.Errorf("session = %+v", sessions[0])
	}
	if got := env.tasks(lifecycle.TaskFilter{}); len(got) != 0 {
		t.Fatalf("session.started created tasks: %+v", got)
	}

	// task.started creates a new task in the session (rule 4, inferred).
	taskStart := baseEvent()
	taskStart.SessionID = "session-1"
	taskStart.EventType = event.EventTaskStarted
	taskStart.OccurredAt = at(10, 1)
	taskStart.Payload = json.RawMessage(`{"title":"Fix bug","description":"details","goal":"green tests"}`)
	res = env.mustIngest(taskStart)
	if res.Correlation.Basis != lifecycle.BasisNewTask || !res.Correlation.Inferred || !res.Correlation.CreatedTask {
		t.Errorf("task.started correlation = %+v", res.Correlation)
	}
	taskID := res.Event.TaskID
	if taskID == "" || res.Correlation.TaskID != taskID {
		t.Fatalf("task id not assigned: %+v", res)
	}
	if res.Event.Metadata[lifecycle.MetaCorrelationBasis] != string(lifecycle.BasisNewTask) ||
		res.Event.Metadata[lifecycle.MetaAssociationReliability] != lifecycle.AssociationInferred {
		t.Errorf("event metadata = %+v", res.Event.Metadata)
	}
	tasks := env.tasks(lifecycle.TaskFilter{})
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v", tasks)
	}
	if tasks[0].ID != taskID || tasks[0].Title != "Fix bug" || tasks[0].Description != "details" || tasks[0].Goal != "green tests" ||
		tasks[0].SessionID != "session-1" || tasks[0].AgentID != "agent-1" || tasks[0].Status != task.StatusActive ||
		!tasks[0].StartedAt.Equal(at(10, 1)) || tasks[0].CompletedAt != nil {
		t.Errorf("task = %+v", tasks[0])
	}

	// A prompt in the same session joins the active task (rule 3, inferred).
	prompt := baseEvent()
	prompt.SessionID = "session-1"
	prompt.OccurredAt = at(10, 2)
	res = env.mustIngest(prompt)
	if res.Event.TaskID != taskID || res.Correlation.Basis != lifecycle.BasisActiveSessionTask ||
		!res.Correlation.Inferred || res.Correlation.CreatedTask {
		t.Errorf("prompt correlation = %+v", res.Correlation)
	}
	if res.Event.Metadata[lifecycle.MetaAssociationReliability] != lifecycle.AssociationInferred {
		t.Errorf("prompt metadata = %+v", res.Event.Metadata)
	}

	// task.completed updates the task and records completed_at.
	completed := baseEvent()
	completed.SessionID = "session-1"
	completed.EventType = event.EventTaskCompleted
	completed.OccurredAt = at(10, 3)
	completed.Payload = json.RawMessage(`{}`)
	res = env.mustIngest(completed)
	if res.Event.TaskID != taskID {
		t.Fatalf("completed event task = %q, want %q", res.Event.TaskID, taskID)
	}
	tasks = env.tasks(lifecycle.TaskFilter{})
	if len(tasks) != 1 || tasks[0].Status != task.StatusCompleted || tasks[0].CompletedAt == nil || !tasks[0].CompletedAt.Equal(at(10, 3)) {
		t.Errorf("task after completion = %+v", tasks)
	}

	// Late failure with explicit task ID must not overwrite the first terminal state.
	late := baseEvent()
	late.TaskID = taskID
	late.EventType = event.EventTaskFailed
	late.OccurredAt = at(10, 4)
	late.Payload = json.RawMessage(`{}`)
	res = env.mustIngest(late)
	if res.Correlation.Basis != lifecycle.BasisExplicitTaskID || res.Correlation.Inferred || res.Correlation.CreatedTask {
		t.Errorf("late failure correlation = %+v", res.Correlation)
	}
	if res.Event.SessionID != "session-1" {
		t.Errorf("late event session = %q, want task session filled in", res.Event.SessionID)
	}
	tasks = env.tasks(lifecycle.TaskFilter{})
	if tasks[0].Status != task.StatusCompleted || !tasks[0].CompletedAt.Equal(at(10, 3)) {
		t.Errorf("late failure changed terminal task: %+v", tasks[0])
	}

	// session.ended ends the session and stays task-less.
	ended := baseEvent()
	ended.SessionID = "session-1"
	ended.EventType = event.EventSessionEnded
	ended.OccurredAt = at(10, 5)
	ended.Payload = json.RawMessage(`{}`)
	res = env.mustIngest(ended)
	if res.Event.TaskID != "" || res.Correlation.Basis != lifecycle.BasisUnassigned {
		t.Errorf("session.ended correlation = %+v, task = %q", res.Correlation, res.Event.TaskID)
	}
	sessions, err = env.query.ListSessions(ctx, lifecycle.SessionFilter{})
	if err != nil || len(sessions) != 1 || sessions[0].Status != "ended" || sessions[0].EndedAt == nil || !sessions[0].EndedAt.Equal(at(10, 5)) {
		t.Errorf("session after end = %+v, err = %v", sessions, err)
	}

	// All six events are persisted and queryable in reverse occurrence order.
	events := env.events(lifecycle.EventFilter{Limit: 100})
	if len(events) != 6 {
		t.Fatalf("events = %d, want 6", len(events))
	}
	for i := 1; i < len(events); i++ {
		if events[i].OccurredAt.After(events[i-1].OccurredAt) {
			t.Errorf("events not ordered most recent first: %v then %v", events[i-1].OccurredAt, events[i].OccurredAt)
		}
	}
	if events[0].EventType != event.EventSessionEnded || events[len(events)-1].EventType != event.EventSessionStarted {
		t.Errorf("unexpected event ordering: first=%s last=%s", events[0].EventType, events[len(events)-1].EventType)
	}
}

func TestIngestNormalizesDefaultsAndRejectsInvalid(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	zone := time.FixedZone("UTC+8", 8*60*60)
	evt := event.LifecycleEvent{
		ID:         "evt-custom",
		Source:     event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"},
		AgentID:    "agent-1",
		SessionID:  "session-1",
		EventType:  event.EventPromptSubmitted,
		OccurredAt: time.Date(2026, 2, 1, 18, 0, 0, 0, zone),
		Payload:    nil,
	}
	res := env.mustIngest(evt)
	stored := res.Event
	if stored.ID != "evt-custom" {
		t.Errorf("id = %q", stored.ID)
	}
	if stored.ProtocolVersion != event.ProtocolVersion {
		t.Errorf("protocol_version = %q", stored.ProtocolVersion)
	}
	if stored.OccurredAt.Location() != time.UTC || !stored.OccurredAt.Equal(at(10, 0)) {
		t.Errorf("occurred_at = %v", stored.OccurredAt)
	}
	if stored.ObservedAt.IsZero() {
		t.Error("observed_at default was not applied")
	}
	if stored.Reliability != event.ReliabilityObserved {
		t.Errorf("reliability = %q, want observed default", stored.Reliability)
	}
	if string(stored.Payload) != "{}" {
		t.Errorf("payload = %q, want {}", stored.Payload)
	}
	if stored.IdempotencyKey == "" {
		t.Error("idempotency key was not derived")
	}

	// The persisted event round-trips through storage identically.
	loaded, err := env.query.GetEvent(ctx, "evt-custom")
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if !loaded.OccurredAt.Equal(at(10, 0)) || loaded.Reliability != event.ReliabilityObserved ||
		loaded.EventType != event.EventPromptSubmitted || string(loaded.Payload) != "{}" ||
		loaded.IdempotencyKey != stored.IdempotencyKey || loaded.ProtocolVersion != event.ProtocolVersion {
		t.Errorf("round-tripped event = %+v", loaded)
	}

	// Missing required fields fail validation before any write.
	invalidCases := []struct {
		name   string
		mutate func(*event.LifecycleEvent)
		want   string
	}{
		{"missing agent", func(e *event.LifecycleEvent) { e.AgentID = "" }, "agent_id is required"},
		{"missing provider", func(e *event.LifecycleEvent) { e.Source.Provider = "" }, "source.provider is required"},
		{"missing adapter", func(e *event.LifecycleEvent) { e.Source.Adapter = "" }, "source.adapter is required"},
		{"missing event type", func(e *event.LifecycleEvent) { e.EventType = "" }, "event_type is required"},
		{"missing occurred_at", func(e *event.LifecycleEvent) { e.OccurredAt = time.Time{} }, "occurred_at is required"},
		{"invalid reliability", func(e *event.LifecycleEvent) { e.Reliability = "trusted" }, "unsupported reliability"},
		{"invalid payload", func(e *event.LifecycleEvent) { e.Payload = json.RawMessage("{oops") }, "payload must be valid JSON"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			bad := baseEvent()
			bad.SessionID = "session-invalid"
			bad.OccurredAt = at(11, 0)
			tc.mutate(&bad)
			_, err := env.ingest.Ingest(ctx, bad)
			if err == nil {
				t.Fatal("expected error")
			}
			if contains := tc.want; !errorContains(err, contains) {
				t.Errorf("error = %q, want contains %q", err.Error(), contains)
			}
		})
	}
	// None of the invalid events touched storage.
	if got := env.events(lifecycle.EventFilter{Limit: 100}); len(got) != 1 {
		t.Errorf("invalid events were persisted: %d events", len(got))
	}
	agents, err := env.query.ListAgents(ctx, 10)
	if err != nil || len(agents) != 1 {
		t.Errorf("invalid events changed agents: %+v, err=%v", agents, err)
	}
}

func errorContains(err error, want string) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), want)
}

func TestIngestPreservesReliability(t *testing.T) {
	env := newTestEnv(t)
	levels := []event.EventReliability{
		event.ReliabilityAuthoritative,
		event.ReliabilityObserved,
		event.ReliabilityInferred,
	}
	for i, level := range levels {
		evt := baseEvent()
		evt.EventType = event.EventToolCompleted
		evt.TaskID = "task-" + string(level)
		evt.OccurredAt = at(10, i)
		evt.Reliability = level
		res := env.mustIngest(evt)
		if res.Event.Reliability != level {
			t.Errorf("stored reliability = %q, want %q", res.Event.Reliability, level)
		}
	}
	events := env.events(lifecycle.EventFilter{EventType: string(event.EventToolCompleted), Limit: 100})
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3", len(events))
	}
	seen := map[event.EventReliability]bool{}
	for _, e := range events {
		seen[e.Reliability] = true
	}
	for _, level := range levels {
		if !seen[level] {
			t.Errorf("reliability %q not preserved through persistence", level)
		}
	}

	// A retry with a different reliability level is still a duplicate and must
	// not upgrade the stored reliability.
	retry := baseEvent()
	retry.EventType = event.EventToolCompleted
	retry.TaskID = "task-authoritative"
	retry.OccurredAt = at(10, 0)
	retry.Reliability = event.ReliabilityInferred
	res := env.mustIngest(retry)
	if !res.Duplicate {
		t.Fatal("retry with different reliability was not treated as duplicate")
	}
	if res.Event.Reliability != event.ReliabilityAuthoritative {
		t.Errorf("duplicate changed reliability to %q", res.Event.Reliability)
	}
}

func TestIngestUnknownEventTypePreserved(t *testing.T) {
	env := newTestEnv(t)
	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.TaskID = "task-custom"
	evt.EventType = "provider.custom.future_event"
	evt.Payload = json.RawMessage(`{"title":"Future work","custom":{"x":1}}`)
	res := env.mustIngest(evt)
	if string(res.Event.EventType) != "provider.custom.future_event" {
		t.Errorf("event type = %q", res.Event.EventType)
	}
	if res.Event.TaskID != "task-custom" || res.Correlation.Basis != lifecycle.BasisExplicitTaskID {
		t.Errorf("unknown event correlation = %+v", res.Correlation)
	}
	items := env.events(lifecycle.EventFilter{EventType: "provider.custom.future_event"})
	if len(items) != 1 || string(items[0].EventType) != "provider.custom.future_event" {
		t.Fatalf("queried unknown event = %+v", items)
	}
	if string(items[0].Payload) != string(evt.Payload) {
		t.Errorf("payload = %s, want %s", items[0].Payload, evt.Payload)
	}
}

func TestIdempotentIngestionAndDuplicates(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.Payload = json.RawMessage(`{"title":"Idempotent task"}`)
	first := env.mustIngest(evt)
	if first.Duplicate {
		t.Fatal("first ingest reported duplicate")
	}
	if first.Event.IdempotencyKey == "" {
		t.Fatal("missing derived idempotency key")
	}

	// Re-ingesting the same logical event (even with a fresh generated event ID)
	// returns the stored event and writes nothing.
	second := env.mustIngest(evt)
	if !second.Duplicate {
		t.Fatal("retry was not detected as duplicate")
	}
	if second.Event.ID != first.Event.ID || second.Event.IdempotencyKey != first.Event.IdempotencyKey {
		t.Errorf("duplicate returned a different event: %+v vs %+v", second.Event, first.Event)
	}
	if second.Event.TaskID != first.Event.TaskID || second.Correlation.Basis != first.Correlation.Basis {
		t.Errorf("duplicate correlation = %+v, want %+v", second.Correlation, first.Correlation)
	}
	if got := len(env.events(lifecycle.EventFilter{Limit: 100})); got != 1 {
		t.Errorf("events after duplicate = %d, want 1", got)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{})); got != 1 {
		t.Errorf("tasks after duplicate = %d, want 1", got)
	}

	// Reusing an event ID for a different logical event is an explicit conflict.
	conflict := evt
	conflict.ID = first.Event.ID
	conflict.Payload = json.RawMessage(`{"title":"Different content"}`)
	_, err := env.ingest.Ingest(ctx, conflict)
	if !errors.Is(err, lifecycle.ErrEventIDConflict) {
		t.Fatalf("conflict error = %v, want ErrEventIDConflict", err)
	}
	if got := len(env.events(lifecycle.EventFilter{Limit: 100})); got != 1 {
		t.Errorf("conflict event was persisted: %d events", got)
	}

	// A caller-provided idempotency key wins over the derived key.
	keyed := baseEvent()
	keyed.SessionID = "session-2"
	keyed.OccurredAt = at(10, 10)
	keyed.IdempotencyKey = "upstream-key-1"
	keyed.Payload = json.RawMessage(`{"title":"Keyed A"}`)
	keyedRes := env.mustIngest(keyed)
	if keyedRes.Event.IdempotencyKey != "upstream-key-1" {
		t.Errorf("idempotency key = %q", keyedRes.Event.IdempotencyKey)
	}
	keyedRetry := baseEvent()
	keyedRetry.SessionID = "session-3"
	keyedRetry.OccurredAt = at(10, 20)
	keyedRetry.IdempotencyKey = "upstream-key-1"
	keyedRetry.Payload = json.RawMessage(`{"title":"Keyed B"}`)
	retryRes := env.mustIngest(keyedRetry)
	if !retryRes.Duplicate || retryRes.Event.ID != keyedRes.Event.ID {
		t.Errorf("keyed retry = %+v, want duplicate of %s", retryRes, keyedRes.Event.ID)
	}
}

func TestRawEventIsPreservedButIgnoredForIdempotency(t *testing.T) {
	env := newTestEnv(t)
	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.RawEvent = json.RawMessage(`{"provider_event_id":"raw-1","payload":{"k":"v"}}`)
	first := env.mustIngest(evt)
	if string(first.Event.RawEvent) != string(evt.RawEvent) {
		t.Errorf("raw event = %s, want %s", first.Event.RawEvent, evt.RawEvent)
	}
	loaded, err := env.query.GetEvent(context.Background(), first.Event.ID)
	if err != nil || string(loaded.RawEvent) != string(evt.RawEvent) {
		t.Errorf("stored raw event = %s, err = %v", loaded.RawEvent, err)
	}

	retry := evt
	retry.RawEvent = json.RawMessage(`{"provider_event_id":"raw-1","redelivered":true}`)
	res := env.mustIngest(retry)
	if !res.Duplicate {
		t.Error("redelivery with altered raw event was not deduplicated")
	}
}

func TestTaskCorrelationPriority(t *testing.T) {
	env := newTestEnv(t)

	// Rule 1: provider task ID wins, even when a correlation ID is present.
	explicit := baseEvent()
	explicit.SessionID = "session-1"
	explicit.TaskID = "provider-task-1"
	explicit.CorrelationID = "corr-shared"
	explicit.EventType = event.EventTaskStarted
	explicit.OccurredAt = at(10, 0)
	explicit.Payload = json.RawMessage(`{"title":"Explicit task"}`)
	res := env.mustIngest(explicit)
	if res.Correlation.TaskID != "provider-task-1" || res.Correlation.Basis != lifecycle.BasisExplicitTaskID ||
		res.Correlation.Inferred || !res.Correlation.CreatedTask {
		t.Errorf("rule 1 correlation = %+v", res.Correlation)
	}
	if res.Event.TaskID != "provider-task-1" {
		t.Errorf("event task id = %q", res.Event.TaskID)
	}

	// Rule 1 reuses an existing task and applies updates.
	update := baseEvent()
	update.TaskID = "provider-task-1"
	update.EventType = event.EventTaskUpdated
	update.OccurredAt = at(10, 1)
	update.Payload = json.RawMessage(`{"title":"Renamed explicit task"}`)
	res = env.mustIngest(update)
	if res.Correlation.TaskID != "provider-task-1" || res.Correlation.CreatedTask || res.Correlation.Inferred {
		t.Errorf("rule 1 reuse correlation = %+v", res.Correlation)
	}
	tasks := env.tasks(lifecycle.TaskFilter{})
	if len(tasks) != 1 || tasks[0].Title != "Renamed explicit task" {
		t.Fatalf("tasks after explicit update = %+v", tasks)
	}

	// Rule 2: an event without task ID but with the same correlation ID joins
	// the task previously associated with that correlation ID.
	correlated := baseEvent()
	correlated.SessionID = "session-1"
	correlated.CorrelationID = "corr-shared"
	correlated.OccurredAt = at(10, 2)
	res = env.mustIngest(correlated)
	if res.Correlation.TaskID != "provider-task-1" || res.Correlation.Basis != lifecycle.BasisCorrelationID ||
		res.Correlation.Inferred || res.Correlation.CreatedTask {
		t.Errorf("rule 2 existing correlation = %+v", res.Correlation)
	}
	if res.Event.Metadata[lifecycle.MetaAssociationReliability] != lifecycle.AssociationExplicit {
		t.Errorf("correlation metadata = %+v", res.Event.Metadata)
	}

	// Rule 2 with a new correlation ID creates a new generated task.
	newCorr := baseEvent()
	newCorr.SessionID = "session-1"
	newCorr.CorrelationID = "corr-new"
	newCorr.OccurredAt = at(10, 3)
	newCorr.Payload = json.RawMessage(`{"title":"Correlated task"}`)
	res = env.mustIngest(newCorr)
	if res.Correlation.Basis != lifecycle.BasisCorrelationID || !res.Correlation.CreatedTask || res.Correlation.Inferred {
		t.Errorf("rule 2 new correlation = %+v", res.Correlation)
	}
	corrTaskID := res.Event.TaskID
	if corrTaskID == "" || corrTaskID == "corr-new" {
		t.Errorf("correlated task id = %q, want generated id", corrTaskID)
	}
	if res.Event.Metadata[lifecycle.MetaCorrelationBasis] != string(lifecycle.BasisCorrelationID) ||
		res.Event.Metadata[lifecycle.MetaAssociationReliability] != lifecycle.AssociationExplicit {
		t.Errorf("new correlation metadata = %+v", res.Event.Metadata)
	}
	again := baseEvent()
	again.SessionID = "session-1"
	again.CorrelationID = "corr-new"
	again.OccurredAt = at(10, 4)
	res = env.mustIngest(again)
	if res.Event.TaskID != corrTaskID || res.Correlation.CreatedTask {
		t.Errorf("rule 2 follow-up correlation = %+v, task = %q", res.Correlation, res.Event.TaskID)
	}

	// Rule 3: no task/correlation ID in a session with an active task joins it.
	// The correlated task created at 10:03 is the most recent active task in
	// session-1, so this prompt attaches to it as an inferred association.
	implicit := baseEvent()
	implicit.SessionID = "session-1"
	implicit.OccurredAt = at(10, 5)
	res = env.mustIngest(implicit)
	if res.Event.TaskID != corrTaskID || res.Correlation.Basis != lifecycle.BasisActiveSessionTask ||
		!res.Correlation.Inferred || res.Correlation.CreatedTask {
		t.Errorf("rule 3 correlation = %+v, task = %q want %q", res.Correlation, res.Event.TaskID, corrTaskID)
	}
	if res.Event.Metadata[lifecycle.MetaAssociationReliability] != lifecycle.AssociationInferred {
		t.Errorf("rule 3 metadata = %+v", res.Event.Metadata)
	}

	// Rule 4: a brand new session creates a new inferred task.
	fresh := baseEvent()
	fresh.SessionID = "session-fresh"
	fresh.OccurredAt = at(10, 6)
	fresh.Payload = json.RawMessage(`{"title":"Fresh task"}`)
	res = env.mustIngest(fresh)
	if res.Correlation.Basis != lifecycle.BasisNewTask || !res.Correlation.Inferred || !res.Correlation.CreatedTask {
		t.Errorf("rule 4 correlation = %+v", res.Correlation)
	}
	if res.Event.TaskID == "" || res.Event.TaskID == corrTaskID {
		t.Errorf("rule 4 task id = %q", res.Event.TaskID)
	}
	if tasks := env.tasks(lifecycle.TaskFilter{}); len(tasks) != 3 {
		t.Errorf("task count = %d, want 3", len(tasks))
	}
}

func TestNonInitiatingEventsStayUnassignedWithoutActiveTask(t *testing.T) {
	env := newTestEnv(t)

	// Tool, extension and task-lifecycle events without a task ID must not
	// create a task on their own when the session has no active task.
	for i, evtType := range []event.EventType{
		event.EventType("claude.hook.notification"),
		event.EventType("context.compacting"),
		event.EventToolStarted,
		event.EventTaskUpdated,
		event.EventTaskCompleted,
	} {
		evt := baseEvent()
		evt.SessionID = "session-dormant"
		evt.EventType = evtType
		evt.OccurredAt = at(10, i)
		evt.Payload = json.RawMessage(`{}`)
		res := env.mustIngest(evt)
		if res.Correlation.Basis != lifecycle.BasisUnassigned || res.Correlation.CreatedTask || res.Event.TaskID != "" {
			t.Errorf("%s correlation = %+v, task = %q; want unassigned", evtType, res.Correlation, res.Event.TaskID)
		}
		if res.Event.Metadata[lifecycle.MetaCorrelationBasis] != string(lifecycle.BasisUnassigned) {
			t.Errorf("%s metadata = %+v", evtType, res.Event.Metadata)
		}
		if _, ok := res.Event.Metadata[lifecycle.MetaAssociationReliability]; ok {
			t.Errorf("%s unassigned event has association reliability: %+v", evtType, res.Event.Metadata)
		}
	}
	if tasks := env.tasks(lifecycle.TaskFilter{}); len(tasks) != 0 {
		t.Fatalf("non-initiating events created tasks: %+v", tasks)
	}

	// A prompt in the same session creates the inferred task, and later
	// non-initiating events attach to it through rule 3.
	prompt := baseEvent()
	prompt.SessionID = "session-dormant"
	prompt.OccurredAt = at(10, 10)
	res := env.mustIngest(prompt)
	if res.Correlation.Basis != lifecycle.BasisNewTask || !res.Correlation.CreatedTask {
		t.Fatalf("prompt correlation = %+v", res.Correlation)
	}
	taskID := res.Event.TaskID
	if taskID == "" {
		t.Fatal("prompt did not assign a task id")
	}
	tool := baseEvent()
	tool.SessionID = "session-dormant"
	tool.EventType = event.EventToolStarted
	tool.OccurredAt = at(10, 11)
	tool.Payload = json.RawMessage(`{}`)
	res = env.mustIngest(tool)
	if res.Correlation.Basis != lifecycle.BasisActiveSessionTask || res.Event.TaskID != taskID || res.Correlation.CreatedTask {
		t.Errorf("tool correlation = %+v, task = %q want %q", res.Correlation, res.Event.TaskID, taskID)
	}
	if tasks := env.tasks(lifecycle.TaskFilter{}); len(tasks) != 1 || tasks[0].ID != taskID {
		t.Errorf("tasks = %+v, want only %q", tasks, taskID)
	}
}

func TestSessionScopedEventsHonorExplicitTask(t *testing.T) {
	env := newTestEnv(t)
	// session.started with an explicit task ID still joins that task.
	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.TaskID = "task-explicit"
	evt.EventType = event.EventTaskStarted
	evt.Payload = json.RawMessage(`{"title":"With session"}`)
	env.mustIngest(evt)

	started := baseEvent()
	started.SessionID = "session-1"
	started.TaskID = "task-explicit"
	started.EventType = event.EventSessionStarted
	started.OccurredAt = at(10, 1)
	started.Payload = json.RawMessage(`{}`)
	res := env.mustIngest(started)
	if res.Event.TaskID != "task-explicit" || res.Correlation.Basis != lifecycle.BasisExplicitTaskID {
		t.Errorf("session.started with explicit task = %+v", res.Correlation)
	}
}

func TestTaskConflictErrorsDoNotMerge(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// Agent 1 owns session-1 and task-A.
	seed := baseEvent()
	seed.SessionID = "session-1"
	seed.TaskID = "task-A"
	seed.EventType = event.EventTaskStarted
	seed.Payload = json.RawMessage(`{"title":"Task A"}`)
	env.mustIngest(seed)

	eventsBefore := len(env.events(lifecycle.EventFilter{Limit: 100}))
	tasksBefore := len(env.tasks(lifecycle.TaskFilter{}))

	// 1. Another agent reusing task-A is a task conflict and rolls back fully
	// (including the agent-2 row created earlier in the same transaction).
	otherAgent := baseEvent()
	otherAgent.AgentID = "agent-2"
	otherAgent.Source.Provider = "codex"
	otherAgent.TaskID = "task-A"
	otherAgent.SessionID = "session-2"
	otherAgent.OccurredAt = at(10, 5)
	if _, err := env.ingest.Ingest(ctx, otherAgent); !errors.Is(err, lifecycle.ErrTaskConflict) {
		t.Fatalf("cross-agent task error = %v, want ErrTaskConflict", err)
	}

	// 2. Same agent, different session reusing task-A is a conflict and rolls
	// back the newly created session.
	otherSession := baseEvent()
	otherSession.SessionID = "session-2"
	otherSession.TaskID = "task-A"
	otherSession.OccurredAt = at(10, 6)
	if _, err := env.ingest.Ingest(ctx, otherSession); !errors.Is(err, lifecycle.ErrTaskConflict) {
		t.Fatalf("cross-session task error = %v, want ErrTaskConflict", err)
	}

	// 3. Another agent reusing session-1 is a session conflict.
	sessionConflict := baseEvent()
	sessionConflict.AgentID = "agent-3"
	sessionConflict.Source.Provider = "codex"
	sessionConflict.SessionID = "session-1"
	sessionConflict.OccurredAt = at(10, 7)
	if _, err := env.ingest.Ingest(ctx, sessionConflict); !errors.Is(err, lifecycle.ErrSessionConflict) {
		t.Fatalf("session conflict error = %v, want ErrSessionConflict", err)
	}

	// 4. Reusing agent-1 with a different provider is an agent conflict.
	agentConflict := baseEvent()
	agentConflict.AgentID = "agent-1"
	agentConflict.Source.Provider = "codex"
	agentConflict.OccurredAt = at(10, 8)
	if _, err := env.ingest.Ingest(ctx, agentConflict); !errors.Is(err, lifecycle.ErrAgentConflict) {
		t.Fatalf("agent conflict error = %v, want ErrAgentConflict", err)
	}

	// Nothing was merged or leaked from the failed transactions.
	if got := len(env.events(lifecycle.EventFilter{Limit: 100})); got != eventsBefore {
		t.Errorf("events = %d, want %d", got, eventsBefore)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{})); got != tasksBefore {
		t.Errorf("tasks = %d, want %d", got, tasksBefore)
	}
	agents, err := env.query.ListAgents(ctx, 100)
	if err != nil || len(agents) != 1 || agents[0].ID != "agent-1" {
		t.Errorf("agents after rollback = %+v, err = %v", agents, err)
	}
	sessions, err := env.query.ListSessions(ctx, lifecycle.SessionFilter{Limit: 100})
	if err != nil || len(sessions) != 1 || sessions[0].ID != "session-1" {
		t.Errorf("sessions after rollback = %+v, err = %v", sessions, err)
	}
	tasks := env.tasks(lifecycle.TaskFilter{})
	if len(tasks) != 1 || tasks[0].Title != "Task A" || tasks[0].AgentID != "agent-1" || tasks[0].SessionID != "session-1" {
		t.Errorf("task was modified by conflicts: %+v", tasks)
	}
}

func TestAmbiguousCorrelationIsRejected(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	first := baseEvent()
	first.SessionID = "session-1"
	first.TaskID = "task-one"
	first.CorrelationID = "corr-ambiguous"
	first.EventType = event.EventTaskStarted
	env.mustIngest(first)

	second := baseEvent()
	second.SessionID = "session-1"
	second.TaskID = "task-two"
	second.CorrelationID = "corr-ambiguous"
	second.EventType = event.EventTaskStarted
	second.OccurredAt = at(10, 1)
	env.mustIngest(second)

	ambiguous := baseEvent()
	ambiguous.SessionID = "session-1"
	ambiguous.CorrelationID = "corr-ambiguous"
	ambiguous.OccurredAt = at(10, 2)
	_, err := env.ingest.Ingest(ctx, ambiguous)
	if !errors.Is(err, lifecycle.ErrAmbiguousCorrelation) {
		t.Fatalf("error = %v, want ErrAmbiguousCorrelation", err)
	}
	if got := len(env.events(lifecycle.EventFilter{Limit: 100})); got != 2 {
		t.Errorf("ambiguous event was persisted: %d events", got)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{})); got != 2 {
		t.Errorf("tasks = %d, want 2", got)
	}
}

func TestTerminalTaskIsNotReusedAsActive(t *testing.T) {
	env := newTestEnv(t)
	// Failed task created directly from a terminal event.
	failed := baseEvent()
	failed.SessionID = "session-1"
	failed.TaskID = "task-failed"
	failed.EventType = event.EventTaskFailed
	failed.Payload = json.RawMessage(`{"title":"Failed task"}`)
	res := env.mustIngest(failed)
	if res.Correlation.Basis != lifecycle.BasisExplicitTaskID || !res.Correlation.CreatedTask {
		t.Errorf("terminal create correlation = %+v", res.Correlation)
	}
	tasks := env.tasks(lifecycle.TaskFilter{})
	if len(tasks) != 1 || tasks[0].Status != task.StatusFailed || tasks[0].CompletedAt == nil {
		t.Fatalf("failed task = %+v", tasks)
	}

	// A later prompt in the same session cannot attach to the terminal task;
	// it creates a fresh active task (rule 4).
	next := baseEvent()
	next.SessionID = "session-1"
	next.OccurredAt = at(10, 5)
	res = env.mustIngest(next)
	if res.Correlation.Basis != lifecycle.BasisNewTask || !res.Correlation.CreatedTask || !res.Correlation.Inferred {
		t.Errorf("post-terminal correlation = %+v", res.Correlation)
	}
	if res.Event.TaskID == "task-failed" {
		t.Error("new event was attached to a terminal task")
	}
	if got := len(env.tasks(lifecycle.TaskFilter{})); got != 2 {
		t.Errorf("tasks = %d, want 2", got)
	}
	completed := env.tasks(lifecycle.TaskFilter{Status: task.StatusCompleted})
	if len(completed) != 0 {
		t.Errorf("unexpected completed tasks: %+v", completed)
	}
}

func TestConcurrentIngestionSameEvent(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.EventType = event.EventTaskStarted
	evt.Payload = json.RawMessage(`{"title":"Concurrent task"}`)

	const workers = 8
	var wg sync.WaitGroup
	results := make([]lifecycle.IngestResult, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = env.ingest.Ingest(ctx, evt)
		}(i)
	}
	wg.Wait()

	fresh, duplicates := 0, 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d error: %v", i, errs[i])
		}
		if results[i].Duplicate {
			duplicates++
		} else {
			fresh++
		}
	}
	if fresh != 1 || duplicates != workers-1 {
		t.Errorf("fresh = %d, duplicates = %d, want 1 and %d", fresh, duplicates, workers-1)
	}
	if got := len(env.events(lifecycle.EventFilter{Limit: 100})); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{})); got != 1 {
		t.Errorf("tasks = %d, want 1", got)
	}
}

func TestConcurrentIngestionAcrossConnections(t *testing.T) {
	ctx := context.Background()
	main := newTestEnv(t)

	// Several independent database handles (like separate processes) share the
	// same SQLite file; the unique constraint and immediate transactions must
	// arbitrate idempotency without busy failures.
	const handles = 4
	dbs := []*sql.DB{main.db}
	for i := 1; i < handles; i++ {
		db, err := sqlite.Open(ctx, sqlite.Options{Path: main.path, BusyTimeout: 5 * time.Second, Create: false})
		if err != nil {
			t.Fatalf("open handle %d: %v", i, err)
		}
		t.Cleanup(func() { _ = db.Close() })
		dbs = append(dbs, db)
	}
	services := make([]*lifecycle.IngestionService, handles)
	for i, db := range dbs {
		services[i] = lifecycle.NewIngestionService(sqlite.NewLifecycleStore(db), nil, lifecycle.IngestionOptions{PreserveRawPayloads: true})
	}

	evt := baseEvent()
	evt.SessionID = "session-shared"
	evt.EventType = event.EventTaskStarted
	evt.Payload = json.RawMessage(`{"title":"Shared task"}`)

	var wg sync.WaitGroup
	results := make([]lifecycle.IngestResult, handles)
	errs := make([]error, handles)
	start := make(chan struct{})
	for i := 0; i < handles; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = services[idx].Ingest(ctx, evt)
		}(i)
	}
	close(start)
	wg.Wait()

	fresh, duplicates := 0, 0
	for i := 0; i < handles; i++ {
		if errs[i] != nil {
			t.Fatalf("handle %d error: %v", i, errs[i])
		}
		if results[i].Duplicate {
			duplicates++
		} else {
			fresh++
		}
	}
	if fresh != 1 || duplicates != handles-1 {
		t.Errorf("fresh = %d, duplicates = %d, want 1 and %d", fresh, duplicates, handles-1)
	}
	if got := len(main.events(lifecycle.EventFilter{Limit: 100})); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}

	// Distinct events from distinct handles all persist.
	const distinct = 4
	distinctErrs := make([]error, distinct)
	for i := 0; i < distinct; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			e := baseEvent()
			e.SessionID = "session-distinct"
			e.TaskID = "task-distinct-" + string(rune('a'+idx))
			e.EventType = event.EventTaskStarted
			e.OccurredAt = at(11, idx)
			e.Payload = json.RawMessage(`{"title":"Distinct task"}`)
			_, distinctErrs[idx] = services[idx%handles].Ingest(ctx, e)
		}(i)
	}
	wg.Wait()
	for i, err := range distinctErrs {
		if err != nil {
			t.Fatalf("distinct worker %d error: %v", i, err)
		}
	}
	if got := len(main.events(lifecycle.EventFilter{SessionID: "session-distinct", Limit: 100})); got != distinct {
		t.Errorf("distinct events = %d, want %d", got, distinct)
	}
	if got := len(main.tasks(lifecycle.TaskFilter{SessionID: "session-distinct"})); got != distinct {
		t.Errorf("distinct tasks = %d, want %d", got, distinct)
	}
}

func TestQueryFiltersLimitsAndErrors(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	// Fresh lists are non-nil empty slices.
	emptyEvents, err := env.query.ListEvents(ctx, lifecycle.EventFilter{})
	if err != nil || emptyEvents == nil || len(emptyEvents) != 0 {
		t.Errorf("fresh events = %#v, err = %v", emptyEvents, err)
	}
	if emptyTasks, err := env.query.ListTasks(ctx, lifecycle.TaskFilter{}); err != nil || emptyTasks == nil || len(emptyTasks) != 0 {
		t.Errorf("fresh tasks = %#v, err = %v", emptyTasks, err)
	}
	if emptyAgents, err := env.query.ListAgents(ctx, 0); err != nil || emptyAgents == nil || len(emptyAgents) != 0 {
		t.Errorf("fresh agents = %#v, err = %v", emptyAgents, err)
	}

	e1 := baseEvent()
	e1.SessionID = "session-1"
	e1.EventType = event.EventSessionStarted
	e1.OccurredAt = at(10, 0)
	e1.Payload = json.RawMessage(`{}`)
	env.mustIngest(e1)

	e2 := baseEvent()
	e2.SessionID = "session-1"
	e2.EventType = event.EventTaskStarted
	e2.OccurredAt = at(10, 1)
	e2.Payload = json.RawMessage(`{"title":"Task one"}`)
	r2 := env.mustIngest(e2)
	taskOne := r2.Event.TaskID

	e3 := baseEvent()
	e3.SessionID = "session-2"
	e3.EventType = event.EventTaskStarted
	e3.OccurredAt = at(10, 2)
	e3.Payload = json.RawMessage(`{"title":"Task two"}`)
	env.mustIngest(e3)

	e4 := baseEvent()
	e4.AgentID = "agent-2"
	e4.Source.Provider = "codex"
	e4.SessionID = "session-3"
	e4.EventType = event.EventTaskStarted
	e4.OccurredAt = at(10, 3)
	e4.Payload = json.RawMessage(`{"title":"Agent two task"}`)
	env.mustIngest(e4)

	e5 := baseEvent()
	e5.SessionID = "session-1"
	e5.CorrelationID = "corr-filter"
	e5.OccurredAt = at(10, 4)
	e5.Payload = json.RawMessage(`{"title":"Correlated filter task"}`)
	env.mustIngest(e5)

	if got := len(env.events(lifecycle.EventFilter{AgentID: "agent-1", Limit: 100})); got != 4 {
		t.Errorf("agent-1 events = %d, want 4", got)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-1", Limit: 100})); got != 3 {
		t.Errorf("session-1 events = %d, want 3", got)
	}
	if got := env.events(lifecycle.EventFilter{TaskID: taskOne}); len(got) != 1 || got[0].EventType != event.EventTaskStarted {
		t.Errorf("taskOne events = %+v", got)
	}
	if got := len(env.events(lifecycle.EventFilter{EventType: string(event.EventTaskStarted), Limit: 100})); got != 3 {
		t.Errorf("task.started events = %d, want 3", got)
	}
	if got := env.events(lifecycle.EventFilter{CorrelationID: "corr-filter"}); len(got) != 1 || got[0].CorrelationID != "corr-filter" {
		t.Errorf("correlation events = %+v", got)
	}
	if got := len(env.events(lifecycle.EventFilter{Limit: 2})); got != 2 {
		t.Errorf("limited events = %d, want 2", got)
	}

	if got := len(env.tasks(lifecycle.TaskFilter{SessionID: "session-1"})); got != 2 {
		t.Errorf("session-1 tasks = %d, want 2", got)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{AgentID: "agent-2"})); got != 1 {
		t.Errorf("agent-2 tasks = %d, want 1", got)
	}
	if got := len(env.tasks(lifecycle.TaskFilter{Status: task.StatusCompleted})); got != 0 {
		t.Errorf("completed tasks = %d, want 0", got)
	}
	if _, err := env.query.ListTasks(ctx, lifecycle.TaskFilter{Status: task.Status("bogus")}); err == nil {
		t.Error("invalid task status filter was accepted")
	}

	sessions, err := env.query.ListSessions(ctx, lifecycle.SessionFilter{AgentID: "agent-2"})
	if err != nil || len(sessions) != 1 || sessions[0].ID != "session-3" {
		t.Errorf("agent-2 sessions = %+v, err = %v", sessions, err)
	}
	agents, err := env.query.ListAgents(ctx, 100)
	if err != nil || len(agents) != 2 || agents[0].ID != "agent-1" || agents[1].ID != "agent-2" {
		t.Errorf("agents = %+v, err = %v", agents, err)
	}

	if _, err := env.query.GetEvent(ctx, "does-not-exist"); !errors.Is(err, lifecycle.ErrNotFound) {
		t.Errorf("GetEvent missing error = %v, want ErrNotFound", err)
	}
	if _, err := env.query.GetEvent(ctx, "  "); err == nil {
		t.Error("GetEvent accepted blank id")
	}
}

func TestRawPayloadPolicyControlsPersistence(t *testing.T) {
	env := newTestEnvWithOptions(t, lifecycle.IngestionOptions{PreserveRawPayloads: false})
	ctx := context.Background()

	evt := baseEvent()
	evt.SessionID = "session-1"
	evt.RawEvent = json.RawMessage(`{"provider_event":"raw","secret":"token-value"}`)
	res := env.mustIngest(evt)
	if len(res.Event.RawEvent) != 0 {
		t.Errorf("raw event persisted with policy disabled: %s", res.Event.RawEvent)
	}
	if string(res.Event.Payload) != string(evt.Payload) {
		t.Errorf("normalized payload = %s, want %s", res.Event.Payload, evt.Payload)
	}
	loaded, err := env.query.GetEvent(ctx, res.Event.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if len(loaded.RawEvent) != 0 {
		t.Errorf("stored raw event = %s, want none", loaded.RawEvent)
	}

	// Retrying with a different raw event is still the same logical event.
	retry := evt
	retry.RawEvent = json.RawMessage(`{"provider_event":"raw-2"}`)
	dup := env.mustIngest(retry)
	if !dup.Duplicate || dup.Event.ID != res.Event.ID || len(dup.Event.RawEvent) != 0 {
		t.Errorf("duplicate under disabled raw policy = %+v", dup)
	}
}

func TestSessionOutOfOrderEvents(t *testing.T) {
	env := newTestEnv(t)

	started := baseEvent()
	started.SessionID = "session-ooo"
	started.EventType = event.EventSessionStarted
	started.OccurredAt = at(10, 0)
	started.Payload = json.RawMessage(`{"phase":"start"}`)

	ended := baseEvent()
	ended.SessionID = "session-ooo"
	ended.EventType = event.EventSessionEnded
	ended.OccurredAt = at(11, 0)
	ended.Payload = json.RawMessage(`{"phase":"end"}`)

	// Arrival order is the reverse of occurrence order: session.ended arrives
	// first, then the earlier session.started.
	first := env.mustIngest(ended)
	if first.Duplicate || first.Event.EventType != event.EventSessionEnded {
		t.Fatalf("first ingest = %+v", first)
	}
	mid := env.session("session-ooo")
	if mid.Status != session.StatusEnded || mid.EndedAt == nil || !mid.EndedAt.Equal(at(11, 0)) {
		t.Fatalf("session after ended-first = %+v", mid)
	}

	second := env.mustIngest(started)
	if second.Duplicate {
		t.Fatal("late session.started was treated as duplicate")
	}
	if second.Event.SessionID != "session-ooo" || second.Event.TaskID != "" {
		t.Errorf("late started event = %+v", second.Event)
	}

	// The derived session stays ended, never reopens, and obtains the correct
	// occurrence-time bounds.
	final := env.session("session-ooo")
	if final.Status != session.StatusEnded {
		t.Errorf("session status = %q, want ended (late start must not reopen)", final.Status)
	}
	if !final.StartedAt.Equal(at(10, 0)) {
		t.Errorf("StartedAt = %v, want %v", final.StartedAt, at(10, 0))
	}
	if final.EndedAt == nil || !final.EndedAt.Equal(at(11, 0)) {
		t.Errorf("EndedAt = %v, want %v", final.EndedAt, at(11, 0))
	}
	if err := final.Validate(); err != nil {
		t.Errorf("derived session invalid: %v", err)
	}

	// Both immutable events are preserved in history with their occurrence
	// times and payloads intact.
	events := env.events(lifecycle.EventFilter{SessionID: "session-ooo", Limit: 100})
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	byType := map[event.EventType]event.LifecycleEvent{}
	for _, evt := range events {
		byType[evt.EventType] = evt
	}
	if got := byType[event.EventSessionStarted]; !got.OccurredAt.Equal(at(10, 0)) || string(got.Payload) != `{"phase":"start"}` {
		t.Errorf("stored started event = %+v", got)
	}
	if got := byType[event.EventSessionEnded]; !got.OccurredAt.Equal(at(11, 0)) || string(got.Payload) != `{"phase":"end"}` {
		t.Errorf("stored ended event = %+v", got)
	}
}

func TestSessionStartedAfterEnded(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	started := baseEvent()
	started.SessionID = "session-conflict"
	started.EventType = event.EventSessionStarted
	started.OccurredAt = at(10, 0)
	started.Payload = json.RawMessage(`{}`)
	ended := baseEvent()
	ended.SessionID = "session-conflict"
	ended.EventType = event.EventSessionEnded
	ended.OccurredAt = at(11, 0)
	ended.Payload = json.RawMessage(`{}`)
	env.mustIngest(started)
	env.mustIngest(ended)

	// A start whose occurrence time is after the recorded end conflicts.
	conflicting := baseEvent()
	conflicting.ID = "evt-conflict-start"
	conflicting.SessionID = "session-conflict"
	conflicting.EventType = event.EventSessionStarted
	conflicting.OccurredAt = at(12, 0)
	conflicting.Payload = json.RawMessage(`{"late":true}`)
	_, err := env.ingest.Ingest(ctx, conflicting)
	if !errors.Is(err, lifecycle.ErrSessionLifecycleConflict) {
		t.Fatalf("error = %v, want ErrSessionLifecycleConflict", err)
	}
	if !errors.Is(err, session.ErrLifecycleConflict) {
		t.Fatalf("error = %v, want domain session.ErrLifecycleConflict", err)
	}
	sess := env.session("session-conflict")
	if sess.Status != session.StatusEnded || !sess.StartedAt.Equal(at(10, 0)) || sess.EndedAt == nil || !sess.EndedAt.Equal(at(11, 0)) {
		t.Errorf("session after rejected start = %+v", sess)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-conflict", Limit: 100})); got != 2 {
		t.Errorf("events = %d, want 2 (conflicting event must not be persisted)", got)
	}

	// Even when only session.ended has been observed, a later start that
	// occurred after that end is still a conflict.
	endedFirst := baseEvent()
	endedFirst.SessionID = "session-ended-first"
	endedFirst.EventType = event.EventSessionEnded
	endedFirst.OccurredAt = at(11, 0)
	endedFirst.Payload = json.RawMessage(`{}`)
	env.mustIngest(endedFirst)
	conflicting2 := baseEvent()
	conflicting2.ID = "evt-conflict-start-2"
	conflicting2.SessionID = "session-ended-first"
	conflicting2.EventType = event.EventSessionStarted
	conflicting2.OccurredAt = at(12, 0)
	conflicting2.Payload = json.RawMessage(`{"late":true}`)
	if _, err := env.ingest.Ingest(ctx, conflicting2); !errors.Is(err, lifecycle.ErrSessionLifecycleConflict) {
		t.Fatalf("ended-first conflict error = %v, want ErrSessionLifecycleConflict", err)
	}
	sess2 := env.session("session-ended-first")
	if sess2.Status != session.StatusEnded || sess2.EndedAt == nil || !sess2.EndedAt.Equal(at(11, 0)) {
		t.Errorf("ended-first session changed = %+v", sess2)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-ended-first", Limit: 100})); got != 1 {
		t.Errorf("ended-first events = %d, want 1", got)
	}
}

func TestSessionEndedBeforeStarted(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	started := baseEvent()
	started.SessionID = "session-end-before-start"
	started.EventType = event.EventSessionStarted
	started.OccurredAt = at(10, 0)
	started.Payload = json.RawMessage(`{}`)
	env.mustIngest(started)

	// An end that occurred before the known start is a genuine conflict.
	conflicting := baseEvent()
	conflicting.ID = "evt-early-end"
	conflicting.SessionID = "session-end-before-start"
	conflicting.EventType = event.EventSessionEnded
	conflicting.OccurredAt = at(9, 0)
	conflicting.Payload = json.RawMessage(`{"early":true}`)
	_, err := env.ingest.Ingest(ctx, conflicting)
	if !errors.Is(err, lifecycle.ErrSessionLifecycleConflict) || !errors.Is(err, session.ErrLifecycleConflict) {
		t.Fatalf("error = %v, want ErrSessionLifecycleConflict wrapping session.ErrLifecycleConflict", err)
	}

	sess := env.session("session-end-before-start")
	if sess.Status != session.StatusActive || sess.EndedAt != nil || !sess.StartedAt.Equal(at(10, 0)) {
		t.Errorf("session after rejected end = %+v", sess)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-end-before-start", Limit: 100})); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}

	// An end at the same occurrence time as the start is not a conflict.
	zeroDuration := baseEvent()
	zeroDuration.SessionID = "session-zero"
	zeroDuration.EventType = event.EventSessionEnded
	zeroDuration.OccurredAt = at(10, 0)
	zeroDuration.Payload = json.RawMessage(`{}`)
	env.mustIngest(zeroDuration)
	sameStart := baseEvent()
	sameStart.SessionID = "session-zero"
	sameStart.EventType = event.EventSessionStarted
	sameStart.OccurredAt = at(10, 0)
	sameStart.Payload = json.RawMessage(`{"same":true}`)
	env.mustIngest(sameStart)
	zero := env.session("session-zero")
	if zero.Status != session.StatusEnded || !zero.StartedAt.Equal(at(10, 0)) || zero.EndedAt == nil || !zero.EndedAt.Equal(at(10, 0)) {
		t.Errorf("zero-duration session = %+v", zero)
	}
}

func TestSessionDuplicateLifecycleEvents(t *testing.T) {
	env := newTestEnv(t)

	start := baseEvent()
	start.SessionID = "session-dup"
	start.EventType = event.EventSessionStarted
	start.OccurredAt = at(10, 0)
	start.Payload = json.RawMessage(`{"n":1}`)
	first := env.mustIngest(start)
	if first.Duplicate {
		t.Fatal("first started ingest was duplicate")
	}

	// Exact redelivery deduplicates by idempotency key and writes nothing.
	retry := env.mustIngest(start)
	if !retry.Duplicate || retry.Event.ID != first.Event.ID {
		t.Errorf("exact retry = %+v, want duplicate of %s", retry, first.Event.ID)
	}

	// A second session.started event with the same occurrence time but a
	// distinct event identity is preserved in history without moving state.
	startDup := start
	startDup.ID = "evt-dup-start"
	startDup.Payload = json.RawMessage(`{"n":2}`)
	startDupRes := env.mustIngest(startDup)
	if startDupRes.Duplicate {
		t.Fatal("distinct duplicate-shaped started event was deduplicated")
	}
	sess := env.session("session-dup")
	if sess.Status != session.StatusActive || !sess.StartedAt.Equal(at(10, 0)) || sess.EndedAt != nil {
		t.Errorf("session after duplicate start = %+v", sess)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-dup", Limit: 100})); got != 2 {
		t.Errorf("events after duplicate start = %d, want 2", got)
	}

	end := baseEvent()
	end.SessionID = "session-dup"
	end.EventType = event.EventSessionEnded
	end.OccurredAt = at(11, 0)
	end.Payload = json.RawMessage(`{}`)
	endRes := env.mustIngest(end)
	if endRes.Duplicate {
		t.Fatal("first ended ingest was duplicate")
	}
	endRetry := env.mustIngest(end)
	if !endRetry.Duplicate || endRetry.Event.ID != endRes.Event.ID {
		t.Errorf("exact ended retry = %+v", endRetry)
	}
	// A second ended event, even with a later occurrence time, preserves the
	// earliest ended timestamp and terminal status while remaining in history.
	endDup := end
	endDup.ID = "evt-dup-end"
	endDup.OccurredAt = at(11, 5)
	endDup.Payload = json.RawMessage(`{"duplicate":true}`)
	if res := env.mustIngest(endDup); res.Duplicate {
		t.Fatal("distinct duplicate-shaped ended event was deduplicated")
	}
	sess = env.session("session-dup")
	if sess.Status != session.StatusEnded || sess.EndedAt == nil || !sess.EndedAt.Equal(at(11, 0)) {
		t.Errorf("session after duplicate end = %+v", sess)
	}

	// A duplicate started event arriving after the end must not reopen it.
	lateStart := start
	lateStart.ID = "evt-dup-start-late"
	lateStart.Payload = json.RawMessage(`{"n":3}`)
	if res := env.mustIngest(lateStart); res.Duplicate {
		t.Fatal("late duplicate-shaped started event was deduplicated")
	}
	sess = env.session("session-dup")
	if sess.Status != session.StatusEnded || !sess.StartedAt.Equal(at(10, 0)) || sess.EndedAt == nil || !sess.EndedAt.Equal(at(11, 0)) {
		t.Errorf("session after late duplicate start = %+v", sess)
	}
	if err := sess.Validate(); err != nil {
		t.Errorf("session invalid: %v", err)
	}

	// Every distinct event is stored: two starts, two ends, and the late start.
	events := env.events(lifecycle.EventFilter{SessionID: "session-dup", Limit: 100})
	if len(events) != 5 {
		t.Errorf("events = %d, want 5", len(events))
	}
}

func TestTaskTerminalStateMatchesSessionSemantics(t *testing.T) {
	env := newTestEnv(t)

	// Task first observed through task.completed: a late task.started and a
	// late task.failed must neither reopen it nor overwrite the first terminal
	// timestamp.
	completed := baseEvent()
	completed.SessionID = "session-task-first"
	completed.TaskID = "task-first-terminal"
	completed.EventType = event.EventTaskCompleted
	completed.OccurredAt = at(11, 0)
	completed.Payload = json.RawMessage(`{"title":"Ordered task"}`)
	env.mustIngest(completed)

	lateStarted := baseEvent()
	lateStarted.SessionID = "session-task-first"
	lateStarted.TaskID = "task-first-terminal"
	lateStarted.EventType = event.EventTaskStarted
	lateStarted.OccurredAt = at(10, 0)
	lateStarted.Payload = json.RawMessage(`{}`)
	env.mustIngest(lateStarted)

	lateFailed := baseEvent()
	lateFailed.SessionID = "session-task-first"
	lateFailed.TaskID = "task-first-terminal"
	lateFailed.EventType = event.EventTaskFailed
	lateFailed.OccurredAt = at(12, 0)
	lateFailed.Payload = json.RawMessage(`{}`)
	env.mustIngest(lateFailed)

	tasks := env.tasks(lifecycle.TaskFilter{SessionID: "session-task-first"})
	if len(tasks) != 1 {
		t.Fatalf("tasks = %+v, want 1", tasks)
	}
	if tasks[0].Status != task.StatusCompleted || tasks[0].CompletedAt == nil || !tasks[0].CompletedAt.Equal(at(11, 0)) {
		t.Errorf("terminal task regressed: %+v", tasks[0])
	}
	if tasks[0].Title != "Ordered task" {
		t.Errorf("task title = %q, want unchanged from first event", tasks[0].Title)
	}
	if got := len(env.events(lifecycle.EventFilter{TaskID: "task-first-terminal", Limit: 100})); got != 3 {
		t.Errorf("task events = %d, want 3 (late events are preserved)", got)
	}

	// Active task completed normally: late non-terminal and terminal events
	// never revert the terminal state or change the first terminal timestamp.
	started := baseEvent()
	started.SessionID = "session-task-second"
	started.TaskID = "task-normal"
	started.EventType = event.EventTaskStarted
	started.OccurredAt = at(10, 0)
	started.Payload = json.RawMessage(`{"title":"Normal task"}`)
	env.mustIngest(started)
	done := baseEvent()
	done.SessionID = "session-task-second"
	done.TaskID = "task-normal"
	done.EventType = event.EventTaskCompleted
	done.OccurredAt = at(11, 0)
	done.Payload = json.RawMessage(`{}`)
	env.mustIngest(done)
	stale := baseEvent()
	stale.SessionID = "session-task-second"
	stale.TaskID = "task-normal"
	stale.EventType = event.EventTaskStarted
	stale.OccurredAt = at(10, 30)
	stale.Payload = json.RawMessage(`{}`)
	env.mustIngest(stale)
	abort := baseEvent()
	abort.SessionID = "session-task-second"
	abort.TaskID = "task-normal"
	abort.EventType = event.EventTaskAborted
	abort.OccurredAt = at(12, 0)
	abort.Payload = json.RawMessage(`{}`)
	env.mustIngest(abort)

	tasks = env.tasks(lifecycle.TaskFilter{SessionID: "session-task-second"})
	if len(tasks) != 1 || tasks[0].Status != task.StatusCompleted || tasks[0].CompletedAt == nil || !tasks[0].CompletedAt.Equal(at(11, 0)) {
		t.Errorf("completed task after stale events = %+v", tasks)
	}
}

func TestCanonicalJSONIdempotencyAcrossRepresentations(t *testing.T) {
	env := newTestEnv(t)

	firstEvt := baseEvent()
	firstEvt.SessionID = "session-canon"
	firstEvt.EventType = event.EventTaskStarted
	firstEvt.OccurredAt = at(10, 0)
	firstEvt.Payload = json.RawMessage(`{"b": 2, "a": {"y": [1, 2], "x": 1.0}}`)
	first := env.mustIngest(firstEvt)
	if first.Duplicate {
		t.Fatal("first ingest was duplicate")
	}
	if string(first.Event.Payload) != string(firstEvt.Payload) {
		t.Errorf("stored payload was rewritten: %s, want %s", first.Event.Payload, firstEvt.Payload)
	}

	retry := firstEvt
	retry.ID = "evt-canon-retry"
	retry.ObservedAt = at(10, 5)
	retry.Payload = json.RawMessage(`{"a":{"x":1,"y":[1e0,2e0]},"b":2.0}`)
	second := env.mustIngest(retry)
	if !second.Duplicate {
		t.Fatal("semantically equivalent JSON payload was not deduplicated")
	}
	if second.Event.ID != first.Event.ID || second.Event.IdempotencyKey != first.Event.IdempotencyKey {
		t.Errorf("duplicate returned %+v, want stored event %s", second.Event, first.Event.ID)
	}
	if string(second.Event.Payload) != string(firstEvt.Payload) {
		t.Errorf("duplicate changed stored payload: %s", second.Event.Payload)
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-canon", Limit: 100})); got != 1 {
		t.Errorf("events = %d, want 1", got)
	}

	// A different semantic payload (array order matters) is a new event even
	// with identical logical identity fields.
	other := firstEvt
	other.ID = "evt-canon-other"
	other.Payload = json.RawMessage(`{"a":{"x":1,"y":[2,1]},"b":2}`)
	third := env.mustIngest(other)
	if third.Duplicate {
		t.Fatal("semantically different payload was deduplicated")
	}
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-canon", Limit: 100})); got != 2 {
		t.Errorf("events after distinct payload = %d, want 2", got)
	}
}

func sessionLifecycleEvent(sessionID string, typ event.EventType, occurred time.Time, payload string) event.LifecycleEvent {
	evt := baseEvent()
	evt.SessionID = sessionID
	evt.EventType = typ
	evt.OccurredAt = occurred
	evt.Payload = json.RawMessage(payload)
	return evt
}

func assertSessionProjection(t *testing.T, env *testEnv, id string, wantStatus session.Status, wantStarted time.Time, wantEnded *time.Time) {
	t.Helper()
	sess := env.session(id)
	if sess.Status != wantStatus {
		t.Errorf("session %q status = %q, want %q (session=%+v)", id, sess.Status, wantStatus, sess)
	}
	if !sess.StartedAt.Equal(wantStarted) {
		t.Errorf("session %q StartedAt = %v, want %v", id, sess.StartedAt, wantStarted)
	}
	if wantEnded == nil {
		if sess.EndedAt != nil {
			t.Errorf("session %q EndedAt = %v, want nil", id, sess.EndedAt)
		}
	} else if sess.EndedAt == nil || !sess.EndedAt.Equal(*wantEnded) {
		t.Errorf("session %q EndedAt = %v, want %v", id, sess.EndedAt, *wantEnded)
	}
	if err := sess.Validate(); err != nil {
		t.Errorf("session %q invalid: %v", id, err)
	}
}

func TestSessionDeterministicProjectionRepeatedEvents(t *testing.T) {
	env := newTestEnv(t)
	end11 := at(11, 0)
	end1130 := at(11, 30)
	end1115 := at(11, 15)

	// started -> ended in occurrence order.
	env.mustIngest(sessionLifecycleEvent("session-proj-ordered", event.EventSessionStarted, at(10, 30), `{"step":"start"}`))
	assertSessionProjection(t, env, "session-proj-ordered", session.StatusActive, at(10, 30), nil)
	env.mustIngest(sessionLifecycleEvent("session-proj-ordered", event.EventSessionEnded, at(11, 0), `{"step":"end"}`))
	assertSessionProjection(t, env, "session-proj-ordered", session.StatusEnded, at(10, 30), &end11)
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-proj-ordered", Limit: 100})); got != 2 {
		t.Errorf("ordered session events = %d, want 2", got)
	}

	// Repeated session.started: every distinct event is preserved, the
	// earliest occurrence wins StartedAt, and a late start never reopens.
	repeatedID := "session-proj-repeated"
	env.mustIngest(sessionLifecycleEvent(repeatedID, event.EventSessionStarted, at(10, 30), `{"n":1}`))
	assertSessionProjection(t, env, repeatedID, session.StatusActive, at(10, 30), nil)
	env.mustIngest(sessionLifecycleEvent(repeatedID, event.EventSessionStarted, at(10, 0), `{"n":2}`))
	assertSessionProjection(t, env, repeatedID, session.StatusActive, at(10, 0), nil)
	env.mustIngest(sessionLifecycleEvent(repeatedID, event.EventSessionEnded, at(11, 0), `{"n":3}`))
	assertSessionProjection(t, env, repeatedID, session.StatusEnded, at(10, 0), &end11)
	env.mustIngest(sessionLifecycleEvent(repeatedID, event.EventSessionStarted, at(10, 15), `{"n":4}`))
	env.mustIngest(sessionLifecycleEvent(repeatedID, event.EventSessionStarted, at(10, 15), `{"n":5}`))
	assertSessionProjection(t, env, repeatedID, session.StatusEnded, at(10, 0), &end11)
	if got := len(env.events(lifecycle.EventFilter{SessionID: repeatedID, Limit: 100})); got != 5 {
		t.Errorf("repeated-started session events = %d, want 5 (all immutable, none discarded)", got)
	}

	// Repeated session.ended: the earliest occurrence wins EndedAt no matter
	// which order the ends arrive in, and all events remain in history.
	repeatedEndID := "session-proj-repeated-end"
	env.mustIngest(sessionLifecycleEvent(repeatedEndID, event.EventSessionStarted, at(10, 0), `{"n":1}`))
	env.mustIngest(sessionLifecycleEvent(repeatedEndID, event.EventSessionEnded, at(11, 30), `{"n":2}`))
	assertSessionProjection(t, env, repeatedEndID, session.StatusEnded, at(10, 0), &end1130)
	env.mustIngest(sessionLifecycleEvent(repeatedEndID, event.EventSessionEnded, at(11, 0), `{"n":3}`))
	assertSessionProjection(t, env, repeatedEndID, session.StatusEnded, at(10, 0), &end11)
	env.mustIngest(sessionLifecycleEvent(repeatedEndID, event.EventSessionEnded, end1115, `{"n":4}`))
	env.mustIngest(sessionLifecycleEvent(repeatedEndID, event.EventSessionEnded, at(11, 0), `{"n":5}`))
	assertSessionProjection(t, env, repeatedEndID, session.StatusEnded, at(10, 0), &end11)
	if got := len(env.events(lifecycle.EventFilter{SessionID: repeatedEndID, Limit: 100})); got != 5 {
		t.Errorf("repeated-ended session events = %d, want 5", got)
	}

	// Equal occurrence timestamps are accepted in either arrival order and
	// repeated events at the same timestamp stay in history.
	equalStartFirst := "session-proj-equal-start-first"
	env.mustIngest(sessionLifecycleEvent(equalStartFirst, event.EventSessionStarted, at(10, 0), `{"n":1}`))
	env.mustIngest(sessionLifecycleEvent(equalStartFirst, event.EventSessionEnded, at(10, 0), `{"n":2}`))
	assertSessionProjection(t, env, equalStartFirst, session.StatusEnded, at(10, 0), ptrTime(at(10, 0)))

	equalEndFirst := "session-proj-equal-end-first"
	env.mustIngest(sessionLifecycleEvent(equalEndFirst, event.EventSessionEnded, at(10, 0), `{"n":1}`))
	assertSessionProjection(t, env, equalEndFirst, session.StatusEnded, at(10, 0), ptrTime(at(10, 0)))
	env.mustIngest(sessionLifecycleEvent(equalEndFirst, event.EventSessionStarted, at(10, 0), `{"n":2}`))
	env.mustIngest(sessionLifecycleEvent(equalEndFirst, event.EventSessionEnded, at(10, 0), `{"n":3}`))
	env.mustIngest(sessionLifecycleEvent(equalEndFirst, event.EventSessionStarted, at(10, 0), `{"n":4}`))
	assertSessionProjection(t, env, equalEndFirst, session.StatusEnded, at(10, 0), ptrTime(at(10, 0)))
	if got := len(env.events(lifecycle.EventFilter{SessionID: equalEndFirst, Limit: 100})); got != 4 {
		t.Errorf("equal-timestamp session events = %d, want 4", got)
	}
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

func TestSessionDeterministicProjectionAcrossIngestionOrders(t *testing.T) {
	env := newTestEnv(t)
	type lifecycleEventSpec struct {
		typ      event.EventType
		occurred time.Time
		payload  string
	}
	specs := []lifecycleEventSpec{
		{event.EventSessionStarted, at(10, 0), `{"kind":"start-early"}`},
		{event.EventSessionStarted, at(10, 30), `{"kind":"start-late"}`},
		{event.EventSessionEnded, at(11, 0), `{"kind":"end-early"}`},
		{event.EventSessionEnded, at(11, 30), `{"kind":"end-late"}`},
	}

	var permutations [][]int
	var generate func(prefix, remaining []int)
	generate = func(prefix, remaining []int) {
		if len(remaining) == 0 {
			permutations = append(permutations, append([]int(nil), prefix...))
			return
		}
		for i := range remaining {
			nextRemaining := append([]int(nil), remaining[:i]...)
			nextRemaining = append(nextRemaining, remaining[i+1:]...)
			nextPrefix := append(append([]int(nil), prefix...), remaining[i])
			generate(nextPrefix, nextRemaining)
		}
	}
	generate(nil, []int{0, 1, 2, 3})
	if len(permutations) != 24 {
		t.Fatalf("generated %d permutations, want 24", len(permutations))
	}

	wantEnd := at(11, 0)
	for i, perm := range permutations {
		sessionID := "session-proj-order-" + string(rune('a'+i))
		for _, idx := range perm {
			spec := specs[idx]
			res := env.mustIngest(sessionLifecycleEvent(sessionID, spec.typ, spec.occurred, spec.payload))
			if res.Duplicate {
				t.Fatalf("permutation %d order %v: event %d was treated as a duplicate", i, perm, idx)
			}
		}
		assertSessionProjection(t, env, sessionID, session.StatusEnded, at(10, 0), &wantEnd)
		events := env.events(lifecycle.EventFilter{SessionID: sessionID, Limit: 100})
		if len(events) != len(specs) {
			t.Fatalf("permutation %d order %v: events = %d, want %d", i, perm, len(events), len(specs))
		}
		seen := map[event.EventType]int{}
		for _, evt := range events {
			seen[evt.EventType]++
		}
		if seen[event.EventSessionStarted] != 2 || seen[event.EventSessionEnded] != 2 {
			t.Errorf("permutation %d order %v: preserved event counts = %v, want 2 starts and 2 ends", i, perm, seen)
		}
	}
}

func TestTaskEventResolvedSessionUpdatesProjection(t *testing.T) {
	env := newTestEnv(t)
	prompt := baseEvent()
	prompt.SessionID = "session-proj-task-link"
	prompt.TaskID = "task-proj-link"
	prompt.EventType = event.EventPromptSubmitted
	prompt.OccurredAt = at(10, 10)
	prompt.Payload = json.RawMessage(`{"n":1}`)
	env.mustIngest(prompt)
	assertSessionProjection(t, env, "session-proj-task-link", session.StatusActive, at(10, 10), nil)

	// This event carries only a task ID; correlation resolves the session ID
	// from the task, and the session projection includes the event in the same
	// transaction.
	late := baseEvent()
	late.TaskID = "task-proj-link"
	late.EventType = event.EventToolStarted
	late.OccurredAt = at(10, 0)
	late.Payload = json.RawMessage(`{"n":2}`)
	res := env.mustIngest(late)
	if res.Event.SessionID != "session-proj-task-link" {
		t.Fatalf("resolved session = %q, want session-proj-task-link", res.Event.SessionID)
	}
	assertSessionProjection(t, env, "session-proj-task-link", session.StatusActive, at(10, 0), nil)
	if got := len(env.events(lifecycle.EventFilter{SessionID: "session-proj-task-link", Limit: 100})); got != 2 {
		t.Errorf("session events = %d, want 2", got)
	}
}

func TestSessionLateStartBeforeEndDoesNotReopen(t *testing.T) {
	env := newTestEnv(t)
	const id = "session-proj-late-start"
	env.mustIngest(sessionLifecycleEvent(id, event.EventSessionStarted, at(10, 0), `{"n":1}`))
	env.mustIngest(sessionLifecycleEvent(id, event.EventSessionEnded, at(11, 0), `{"n":2}`))
	// Delayed earlier start (the out-of-order case) is accepted and stored but
	// never reopens the ended session.
	late := env.mustIngest(sessionLifecycleEvent(id, event.EventSessionStarted, at(9, 30), `{"n":3}`))
	if late.Duplicate {
		t.Fatal("delayed earlier session.started was treated as a duplicate")
	}
	assertSessionProjection(t, env, id, session.StatusEnded, at(9, 30), ptrTime(at(11, 0)))
	if got := len(env.events(lifecycle.EventFilter{SessionID: id, Limit: 100})); got != 3 {
		t.Errorf("events = %d, want 3", got)
	}
}
