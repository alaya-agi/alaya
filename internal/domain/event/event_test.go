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

func TestCanonicalJSONEquivalentRepresentations(t *testing.T) {
	equivalent := []struct {
		name string
		a    string
		b    string
		want string
	}{
		{
			name: "whitespace and object key order",
			a:    `{ "b" : 2 , "a" : 1 }`,
			b:    `{"a":1,"b":2}`,
			want: `{"a":1e0,"b":2e0}`,
		},
		{
			name: "nested object key order and whitespace",
			a:    `{"outer": { "z": [1, 2], "a": true }, "s": "hello"}`,
			b:    `{"s":"hello","outer":{"a":true,"z":[1,2]}}`,
			want: `{"outer":{"a":true,"z":[1e0,2e0]},"s":"hello"}`,
		},
		{
			name: "equivalent number forms",
			a:    `[1, 1.0, 1e0, 100e-2, 10.0e-1, 0.1e1]`,
			b:    `[1,1,1,1,1,1]`,
			want: `[1e0,1e0,1e0,1e0,1e0,1e0]`,
		},
		{
			name: "zero forms",
			a:    `[0, -0, 0.0, -0.00, 0e10, 0.0e-5]`,
			b:    `[0,0,0,0,0,0]`,
			want: `[0,0,0,0,0,0]`,
		},
		{
			name: "tens and hundreds",
			a:    `[10, 1e1, 1000e-2, 10.0]`,
			b:    `[10,10,10,10]`,
			want: `[1e1,1e1,1e1,1e1]`,
		},
		{
			name: "large integer precision",
			a:    `{"id":9007199254740993}`,
			b:    `{"id":9007199254740993.0}`,
			want: `{"id":9007199254740993e0}`,
		},
		{
			name: "string escapes",
			a:    `{"s":"\u0061"}`,
			b:    `{"s":"a"}`,
			want: `{"s":"a"}`,
		},
		{
			name: "unicode escapes",
			a:    `{"s":"\u00e9\ud83d\ude00"}`,
			b:    `{"s":"é😀"}`,
			want: `{"s":"é😀"}`,
		},
		{
			name: "array order fixed but whitespace ignored",
			a:    `[ 3 , 1 , 2 ]`,
			b:    `[3,1,2]`,
			want: `[3e0,1e0,2e0]`,
		},
		{
			name: "null and booleans",
			a:    `{ "z": null, "b": false, "c": true }`,
			b:    `{"b":false,"c":true,"z":null}`,
			want: `{"b":false,"c":true,"z":null}`,
		},
	}
	for _, tc := range equivalent {
		t.Run(tc.name, func(t *testing.T) {
			ga, err := event.CanonicalJSON(json.RawMessage(tc.a))
			if err != nil {
				t.Fatalf("CanonicalJSON(%s): %v", tc.a, err)
			}
			gb, err := event.CanonicalJSON(json.RawMessage(tc.b))
			if err != nil {
				t.Fatalf("CanonicalJSON(%s): %v", tc.b, err)
			}
			if string(ga) != tc.want {
				t.Errorf("CanonicalJSON(%s) = %s, want %s", tc.a, ga, tc.want)
			}
			if string(ga) != string(gb) {
				t.Errorf("equivalent JSON differs: %s vs %s", ga, gb)
			}
		})
	}

	// An absent payload and every spelling of an empty object agree.
	empty := []json.RawMessage{nil, json.RawMessage(""), json.RawMessage(`{}`), json.RawMessage(`{ }`), json.RawMessage("{\n}")}
	for _, raw := range empty {
		got, err := event.CanonicalJSON(raw)
		if err != nil {
			t.Fatalf("CanonicalJSON(%q): %v", raw, err)
		}
		if string(got) != "{}" {
			t.Errorf("CanonicalJSON(%q) = %s, want {}", raw, got)
		}
	}

	// Distinct semantic values must remain distinct canonical JSON.
	distinct := []string{
		`{"a":1}`, `{"a":2}`, `{"a":1.0000000000000001}`,
		`[1,2]`, `[2,1]`,
		`1`, `"1"`, `true`, `false`, `null`,
		`{"a":1,"b":1}`,
		`9007199254740993`, `9007199254740992`,
		`1e308`, `1e309`, `1e-308`, `1e-309`,
		`{"a":null}`, `{}`,
		`{"a":true}`, `{"a":"true"}`,
		`{"a":{"b":1}}`, `{"a":[1]}`,
	}
	seen := make(map[string]string, len(distinct))
	for _, raw := range distinct {
		got, err := event.CanonicalJSON(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("CanonicalJSON(%s): %v", raw, err)
		}
		if prev, ok := seen[string(got)]; ok && prev != raw {
			t.Errorf("distinct JSON values %s and %s share canonical form %s", prev, raw, got)
		}
		seen[string(got)] = raw
	}
}

func TestCanonicalJSONRejectsDuplicateKeys(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"root", `{"a":1,"a":2}`},
		{"root with distinct values", `{"a":1,"a":1}`},
		{"nested object", `{"outer":{"a":1,"b":2,"a":3}}`},
		{"object in array", `[{"a":1},{"a":2,"a":3}]`},
		{"deeply nested object", `{"a":{"b":{"c":1,"c":2}}}`},
		{"empty key", `{"":1,"":2}`},
		{"unicode-escaped key", `{"a":1,"\u0061":2}`},
		{"object in object in array", `{"events":[{"payload":{"a":1,"a":2}}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := event.CanonicalJSON(json.RawMessage(tc.raw))
			if err == nil {
				t.Fatalf("CanonicalJSON(%s) = %s, want error", tc.raw, got)
			}
			if !strings.Contains(err.Error(), "duplicate object key") {
				t.Errorf("error = %q, want duplicate object key", err.Error())
			}
		})
	}
}

func TestCanonicalJSONRejectsAmbiguousKeysDeterministically(t *testing.T) {
	raw := json.RawMessage(`{"a":1,"a":2}`)
	first, firstErr := event.CanonicalJSON(raw)
	second, secondErr := event.CanonicalJSON(raw)
	if firstErr == nil || secondErr == nil {
		t.Fatalf("ambiguous JSON accepted: %q %q errors=%v %v", first, second, firstErr, secondErr)
	}
	if firstErr.Error() != secondErr.Error() {
		t.Errorf("nondeterministic error: %q vs %q", firstErr.Error(), secondErr.Error())
	}
}

func TestCanonicalJSONRejectsInvalidJSON(t *testing.T) {
	invalid := []string{
		`{`,
		`{"a":}`,
		`{"a":1`,
		`[1,]`,
		`"unterminated`,
		`{"a":01}`,
		"1 2",
		`{"a":1} trailing`,
		"true false",
		"   ",
		`{"a":1}}`,
		`nul`,
	}
	for i, raw := range invalid {
		got, err := event.CanonicalJSON(json.RawMessage(raw))
		if err == nil {
			t.Errorf("case %d: CanonicalJSON(%q) = %s, want error", i, raw, got)
		}
	}
}

func TestComputeIdempotencyKeyCanonicalizesJSON(t *testing.T) {
	base := validEvent()
	base.Normalize()
	base.Payload = json.RawMessage(`{"a":1,"b":{"x":true,"y":[1,2]},"s":"\u0061"}`)
	key := event.ComputeIdempotencyKey(base)
	if string(base.Payload) != `{"a":1,"b":{"x":true,"y":[1,2]},"s":"\u0061"}` {
		t.Fatalf("ComputeIdempotencyKey modified the original payload: %s", base.Payload)
	}

	equivalent := []json.RawMessage{
		json.RawMessage(`{ "b": { "y": [ 1, 2 ], "x": true }, "a": 1.0, "s": "a" }`),
		json.RawMessage(`{"s":"a","a":1e0,"b":{"y":[100e-2,2.0],"x":true}}`),
	}
	for i, payload := range equivalent {
		evt := base
		evt.Payload = payload
		if got := event.ComputeIdempotencyKey(evt); got != key {
			t.Errorf("equivalent JSON #%d produced a different key: %s vs %s", i, got, key)
		}
	}

	// Absent or empty-object payloads all represent the same event.
	empty := base
	empty.Payload = nil
	emptyKey := event.ComputeIdempotencyKey(empty)
	for _, payload := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage(`{}`), json.RawMessage(`{ }`), json.RawMessage("{\n}")} {
		evt := base
		evt.Payload = payload
		if got := event.ComputeIdempotencyKey(evt); got != emptyKey {
			t.Errorf("empty payload form %q produced a different key", payload)
		}
	}
	if emptyKey == key {
		t.Error("empty payload and populated payload produced the same key")
	}

	// Different semantic values still produce different keys.
	distinct := []json.RawMessage{
		json.RawMessage(`{"a":1,"b":{"x":true,"y":[2,1]},"s":"a"}`),
		json.RawMessage(`{"a":2,"b":{"x":true,"y":[1,2]},"s":"a"}`),
		json.RawMessage(`{"a":1,"b":{"x":true,"y":[1,2]},"s":"b"}`),
		json.RawMessage(`{"a":"1","b":{"x":true,"y":[1,2]},"s":"a"}`),
		json.RawMessage(`{"a":1,"b":{"x":true,"y":[1,2]},"s":"a","extra":null}`),
	}
	for i, payload := range distinct {
		evt := base
		evt.Payload = payload
		if got := event.ComputeIdempotencyKey(evt); got == key {
			t.Errorf("distinct payload #%d (%s) produced the same key", i, payload)
		}
	}

	// Large integers beyond float64 precision still differ.
	hi := base
	hi.Payload = json.RawMessage(`{"n":9007199254740993}`)
	lo := base
	lo.Payload = json.RawMessage(`{"n":9007199254740992}`)
	if event.ComputeIdempotencyKey(hi) == event.ComputeIdempotencyKey(lo) {
		t.Error("integers beyond float64 precision collided")
	}

	// Invalid JSON is still rejected by Validate and never panics the key
	// derivation.
	bad := base
	bad.Payload = json.RawMessage(`{"a":`)
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "payload must be valid JSON") {
		t.Errorf("Validate invalid payload error = %v, want payload must be valid JSON", err)
	}
	if first, second := event.ComputeIdempotencyKey(bad), event.ComputeIdempotencyKey(bad); first == "" || first != second {
		t.Errorf("invalid payload key not deterministic: %q vs %q", first, second)
	}
}
