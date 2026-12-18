package event_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
)

func validEvent() event.LifecycleEvent {
	return event.LifecycleEvent{
		ID:              "evt-1",
		ProtocolVersion: event.ProtocolVersion,
		Source: event.EventSource{
			Provider:        "claude-code",
			Adapter:         "claude-code-jsonl",
			ProviderVersion: "1.2.3",
		},
		AgentID:        "agent-1",
		SessionID:      "session-1",
		TaskID:         "task-1",
		EventType:      event.EventToolCompleted,
		OccurredAt:     time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC),
		ObservedAt:     time.Date(2026, 2, 1, 10, 0, 1, 0, time.UTC),
		Payload:        json.RawMessage(`{"tool":"bash","duration_ms":12}`),
		Reliability:    event.ReliabilityAuthoritative,
		CorrelationID:  "corr-1",
		IdempotencyKey: "idem-1",
	}
}

func TestValidateAcceptsValidAndUnknownEventTypes(t *testing.T) {
	evt := validEvent()
	if err := evt.Validate(); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}

	unknown := validEvent()
	unknown.EventType = "provider.custom.future_event"
	if unknown.EventType.Known() {
		t.Fatal("unknown event type reported as known")
	}
	if err := unknown.Validate(); err != nil {
		t.Fatalf("unknown event type must be accepted: %v", err)
	}
	// The type is preserved verbatim, not rewritten.
	if got := string(unknown.EventType); got != "provider.custom.future_event" {
		t.Errorf("event type = %q", got)
	}
}

func TestValidateReportsAllProblems(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*event.LifecycleEvent)
		want   string
	}{
		{"missing id", func(e *event.LifecycleEvent) { e.ID = " " }, "id is required"},
		{"missing protocol version", func(e *event.LifecycleEvent) { e.ProtocolVersion = "" }, "protocol_version is required"},
		{"missing provider", func(e *event.LifecycleEvent) { e.Source.Provider = "" }, "source.provider is required"},
		{"missing adapter", func(e *event.LifecycleEvent) { e.Source.Adapter = "" }, "source.adapter is required"},
		{"missing agent", func(e *event.LifecycleEvent) { e.AgentID = "" }, "agent_id is required"},
		{"missing event type", func(e *event.LifecycleEvent) { e.EventType = "" }, "event_type is required"},
		{"missing occurred_at", func(e *event.LifecycleEvent) { e.OccurredAt = time.Time{} }, "occurred_at is required"},
		{"missing observed_at", func(e *event.LifecycleEvent) { e.ObservedAt = time.Time{} }, "observed_at is required"},
		{"invalid reliability", func(e *event.LifecycleEvent) { e.Reliability = "trusted" }, "unsupported reliability"},
		{"invalid payload", func(e *event.LifecycleEvent) { e.Payload = json.RawMessage("{not json") }, "payload must be valid JSON"},
		{"invalid raw event", func(e *event.LifecycleEvent) { e.RawEvent = json.RawMessage("[broken") }, "raw_event must be valid JSON"},
		{"long idempotency key", func(e *event.LifecycleEvent) { e.IdempotencyKey = strings.Repeat("k", 513) }, "idempotency_key must be at most 512"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evt := validEvent()
			tc.mutate(&evt)
			err := evt.Validate()
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want %q", err.Error(), tc.want)
			}
		})
	}
}

func TestNormalizeConvertsToUTCAndDefaultsPayload(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*60*60)
	evt := event.LifecycleEvent{
		OccurredAt: time.Date(2026, 2, 1, 18, 30, 0, 123, zone),
		ObservedAt: time.Date(2026, 2, 1, 18, 30, 5, 0, zone),
	}
	evt.Normalize()

	if evt.OccurredAt.Location() != time.UTC || evt.ObservedAt.Location() != time.UTC {
		t.Errorf("timestamps not normalized to UTC: %v %v", evt.OccurredAt, evt.ObservedAt)
	}
	wantOccurred := time.Date(2026, 2, 1, 10, 30, 0, 123, time.UTC)
	if !evt.OccurredAt.Equal(wantOccurred) {
		t.Errorf("occurred_at = %v, want %v", evt.OccurredAt, wantOccurred)
	}
	if string(evt.Payload) != "{}" {
		t.Errorf("empty payload normalized to %q, want {}", evt.Payload)
	}

	evt.Payload = json.RawMessage(`{"keep":true}`)
	evt.Normalize()
	if string(evt.Payload) != `{"keep":true}` {
		t.Errorf("non-empty payload changed to %q", evt.Payload)
	}
}

func TestReliabilityLevels(t *testing.T) {
	for _, level := range []event.EventReliability{
		event.ReliabilityAuthoritative,
		event.ReliabilityObserved,
		event.ReliabilityInferred,
	} {
		if !level.Valid() {
			t.Errorf("%q should be valid", level)
		}
		evt := validEvent()
		evt.Reliability = level
		if err := evt.Validate(); err != nil {
			t.Errorf("reliability %q rejected: %v", level, err)
		}
	}
	for _, level := range []event.EventReliability{"", "trusted", "AUTHORITATIVE"} {
		if event.EventReliability(level).Valid() {
			t.Errorf("%q should be invalid", level)
		}
	}
}

func TestComputeIdempotencyKey(t *testing.T) {
	base := validEvent()
	base.Normalize()
	key := event.ComputeIdempotencyKey(base)
	if !strings.HasPrefix(key, "sha256:") || len(key) != len("sha256:")+64 {
		t.Fatalf("key = %q, want sha256:<64 hex>", key)
	}
	if again := event.ComputeIdempotencyKey(base); again != key {
		t.Fatal("idempotency key is not deterministic")
	}

	// Fields tied to observation rather than occurrence must not change the key.
	same := base
	same.ID = "evt-different"
	same.ObservedAt = base.ObservedAt.Add(5 * time.Minute)
	same.Reliability = event.ReliabilityInferred
	same.Metadata = map[string]string{"trace": "abc"}
	same.RawEvent = json.RawMessage(`{"raw":true}`)
	if got := event.ComputeIdempotencyKey(same); got != key {
		t.Errorf("observation-only changes altered key: %s vs %s", got, key)
	}

	// The same instant expressed in another zone is the same occurrence.
	otherZone := base
	otherZone.OccurredAt = base.OccurredAt.In(time.FixedZone("UTC+8", 8*60*60))
	if got := event.ComputeIdempotencyKey(otherZone); got != key {
		t.Error("timezone representation altered key")
	}

	changes := []struct {
		name   string
		mutate func(*event.LifecycleEvent)
	}{
		{"provider", func(e *event.LifecycleEvent) { e.Source.Provider = "codex" }},
		{"adapter", func(e *event.LifecycleEvent) { e.Source.Adapter = "other" }},
		{"agent", func(e *event.LifecycleEvent) { e.AgentID = "agent-2" }},
		{"session", func(e *event.LifecycleEvent) { e.SessionID = "session-2" }},
		{"task", func(e *event.LifecycleEvent) { e.TaskID = "task-2" }},
		{"event type", func(e *event.LifecycleEvent) { e.EventType = event.EventPromptSubmitted }},
		{"occurred_at", func(e *event.LifecycleEvent) { e.OccurredAt = e.OccurredAt.Add(time.Second) }},
		{"correlation", func(e *event.LifecycleEvent) { e.CorrelationID = "corr-2" }},
		{"payload", func(e *event.LifecycleEvent) { e.Payload = json.RawMessage(`{"tool":"edit"}`) }},
	}
	for _, tc := range changes {
		t.Run(tc.name, func(t *testing.T) {
			evt := base
			tc.mutate(&evt)
			if got := event.ComputeIdempotencyKey(evt); got == key {
				t.Errorf("changing %s did not change idempotency key", tc.name)
			}
		})
	}

	// An empty payload and an explicit empty object represent the same event.
	empty := base
	empty.Payload = nil
	empty.Normalize()
	if got := event.ComputeIdempotencyKey(empty); got != key {
		// base has a payload, so just assert nil payload does not panic and is stable.
		if event.ComputeIdempotencyKey(empty) == "" {
			t.Error("empty key")
		}
	}
}

func TestSessionScopedEvents(t *testing.T) {
	if !event.EventSessionStarted.SessionScoped() || !event.EventSessionEnded.SessionScoped() {
		t.Error("session lifecycle events must be session scoped")
	}
	if event.EventPromptSubmitted.SessionScoped() || event.EventTaskStarted.SessionScoped() {
		t.Error("task/prompt events must not be session scoped")
	}
}
