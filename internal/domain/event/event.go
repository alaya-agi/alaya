// Package event defines the provider-independent Unified Agent Lifecycle Event
// Protocol. It depends only on the standard library.
package event

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ProtocolVersion is the lifecycle protocol version assigned when a producer
// does not specify one.
const ProtocolVersion = "1"

// EventSource identifies where an event came from. Provider names the Agent
// product and Adapter names the ALAYA adapter that normalized the event.
type EventSource struct {
	Provider        string `json:"provider"`
	Adapter         string `json:"adapter"`
	ProviderVersion string `json:"provider_version,omitempty"`
}

// EventType is the normalized lifecycle event type. Unknown future event
// types are valid and preserved as-is.
type EventType string

const (
	EventSessionStarted EventType = "session.started"
	EventSessionEnded   EventType = "session.ended"

	EventTaskStarted   EventType = "task.started"
	EventTaskUpdated   EventType = "task.updated"
	EventTaskCompleted EventType = "task.completed"
	EventTaskFailed    EventType = "task.failed"
	EventTaskAborted   EventType = "task.aborted"

	EventPromptSubmitted EventType = "prompt.submitted"

	EventToolStarted   EventType = "tool.started"
	EventToolCompleted EventType = "tool.completed"
	EventToolFailed    EventType = "tool.failed"

	EventContextCompacted EventType = "context.compacted"

	EventExperienceSubmitted EventType = "experience.submitted"
)

// Known reports whether t is one of the event types defined by this protocol
// version. Unknown types remain valid events.
func (t EventType) Known() bool {
	switch t {
	case EventSessionStarted, EventSessionEnded,
		EventTaskStarted, EventTaskUpdated, EventTaskCompleted, EventTaskFailed, EventTaskAborted,
		EventPromptSubmitted,
		EventToolStarted, EventToolCompleted, EventToolFailed,
		EventContextCompacted,
		EventExperienceSubmitted:
		return true
	}
	return false
}

// SessionScoped reports whether the event describes session lifecycle only and
// therefore must not be attached to a task implicitly. Explicit task IDs or
// correlation IDs on such events are still honored by ingestion.
func (t EventType) SessionScoped() bool {
	return t == EventSessionStarted || t == EventSessionEnded
}

// EventReliability describes the trustworthiness of the event source. It is
// identified by adapters and never silently upgraded.
type EventReliability string

const (
	ReliabilityAuthoritative EventReliability = "authoritative"
	ReliabilityObserved      EventReliability = "observed"
	ReliabilityInferred      EventReliability = "inferred"
)

// Valid reports whether r is a supported reliability level.
func (r EventReliability) Valid() bool {
	return r == ReliabilityAuthoritative || r == ReliabilityObserved || r == ReliabilityInferred
}

// LifecycleEvent is ALAYA's normalized lifecycle event representation.
//
// RawEvent preserves the provider's original payload when available; Payload
// is the normalized event payload. OccurredAt is when the event happened,
// ObservedAt is when ALAYA received it. Both are normalized to UTC.
type LifecycleEvent struct {
	ID              string            `json:"id"`
	ProtocolVersion string            `json:"protocol_version"`
	Source          EventSource       `json:"source"`
	AgentID         string            `json:"agent_id"`
	SessionID       string            `json:"session_id,omitempty"`
	TaskID          string            `json:"task_id,omitempty"`
	EventType       EventType         `json:"event_type"`
	OccurredAt      time.Time         `json:"occurred_at"`
	ObservedAt      time.Time         `json:"observed_at"`
	Payload         json.RawMessage   `json:"payload"`
	Metadata        map[string]string `json:"metadata,omitempty"`
	CorrelationID   string            `json:"correlation_id,omitempty"`
	IdempotencyKey  string            `json:"idempotency_key,omitempty"`
	Reliability     EventReliability  `json:"reliability"`
	RawEvent        json.RawMessage   `json:"raw_event,omitempty"`
}

// Normalize converts timestamps to UTC and gives an absent payload the empty
// JSON object value.
func (e *LifecycleEvent) Normalize() {
	e.OccurredAt = e.OccurredAt.UTC()
	e.ObservedAt = e.ObservedAt.UTC()
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage("{}")
	}
}

// Validate checks the LifecycleEvent invariants. Unknown event types are
// accepted; required fields and JSON values are validated.
func (e LifecycleEvent) Validate() error {
	var problems []string
	if strings.TrimSpace(e.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(e.ProtocolVersion) == "" {
		problems = append(problems, "protocol_version is required")
	}
	if strings.TrimSpace(e.Source.Provider) == "" {
		problems = append(problems, "source.provider is required")
	}
	if strings.TrimSpace(e.Source.Adapter) == "" {
		problems = append(problems, "source.adapter is required")
	}
	if strings.TrimSpace(e.AgentID) == "" {
		problems = append(problems, "agent_id is required")
	}
	if strings.TrimSpace(string(e.EventType)) == "" {
		problems = append(problems, "event_type is required")
	}
	if e.OccurredAt.IsZero() {
		problems = append(problems, "occurred_at is required")
	}
	if e.ObservedAt.IsZero() {
		problems = append(problems, "observed_at is required")
	}
	if !e.Reliability.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported reliability %q (supported: authoritative, observed, inferred)", e.Reliability))
	}
	if len(e.Payload) > 0 && !json.Valid(e.Payload) {
		problems = append(problems, "payload must be valid JSON")
	}
	if len(e.RawEvent) > 0 && !json.Valid(e.RawEvent) {
		problems = append(problems, "raw_event must be valid JSON")
	}
	if len(e.IdempotencyKey) > 512 {
		problems = append(problems, "idempotency_key must be at most 512 characters")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid lifecycle event: %s", strings.Join(problems, "; "))
	}
	return nil
}

// ComputeIdempotencyKey derives a deterministic key from the logical identity
// of an event: source, agent, session, task, type, occurrence time,
// correlation ID and payload. It deliberately excludes the event ID,
// observation time, reliability, metadata and raw provider event so retries of
// the same occurrence deduplicate even when re-observed or re-normalized.
func ComputeIdempotencyKey(e LifecycleEvent) string {
	h := sha256.New()
	write := func(s string) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(s)))
		_, _ = h.Write(size[:])
		_, _ = h.Write([]byte(s))
	}
	write(e.Source.Provider)
	write(e.Source.Adapter)
	write(e.AgentID)
	write(e.SessionID)
	write(e.TaskID)
	write(string(e.EventType))
	write(e.OccurredAt.UTC().Format(time.RFC3339Nano))
	write(e.CorrelationID)
	payload := e.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	write(string(payload))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
