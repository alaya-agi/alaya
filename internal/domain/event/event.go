// Package event defines the provider-independent Unified Agent Lifecycle Event
// Protocol. It depends only on the standard library.
package event

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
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

// CanonicalJSON returns a deterministic, compact JSON encoding of raw.
//
// Canonicalization semantics:
//
//   - An empty payload is the empty JSON object {}.
//   - Insignificant whitespace is removed.
//   - Object members are ordered lexicographically by key (UTF-8 byte order).
//   - Array order is preserved.
//   - Strings are re-encoded from their decoded values, so equivalent escape
//     sequences (for example "\u0061" and "a") produce identical bytes.
//   - Numbers are normalized to a canonical decimal form of
//     <sign><significant digits>e<decimal exponent> with no leading or
//     trailing zeros. Equivalent forms (1, 1.0, 1e0, 100e-2) are identical
//     and distinct values stay distinct because numbers are never converted
//     to floating point.
//   - Invalid JSON, including trailing data after the first value, is
//     rejected with an error.
//   - Duplicate object keys at any nesting level are rejected before
//     canonicalization; Go's generic map decoder never sees the input.
func CanonicalJSON(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	value, err := decodeCanonicalValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("canonical JSON: unexpected trailing data")
		}
		return nil, fmt.Errorf("canonical JSON: %w", err)
	}
	var buf bytes.Buffer
	if err := writeCanonicalJSON(&buf, value); err != nil {
		return nil, err
	}
	return json.RawMessage(buf.Bytes()), nil
}

func decodeCanonicalValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("canonical JSON: %w", err)
	}
	return decodeCanonicalToken(dec, tok)
}

func decodeCanonicalToken(dec *json.Decoder, tok json.Token) (any, error) {
	switch value := tok.(type) {
	case json.Delim:
		switch value {
		case '{':
			return decodeCanonicalObject(dec)
		case '[':
			return decodeCanonicalArray(dec)
		default:
			return nil, fmt.Errorf("canonical JSON: unexpected delimiter %q", value)
		}
	case json.Number, bool, string, nil:
		return tok, nil
	default:
		return nil, fmt.Errorf("canonical JSON: unsupported token type %T", tok)
	}
}

func decodeCanonicalObject(dec *json.Decoder) (map[string]any, error) {
	obj := make(map[string]any)
	seen := make(map[string]struct{})
	for {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("canonical JSON: %w", err)
		}
		if delim, ok := keyToken.(json.Delim); ok && delim == '}' {
			return obj, nil
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, fmt.Errorf("canonical JSON: object key must be a string, got %T", keyToken)
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("canonical JSON: duplicate object key %q", key)
		}
		value, err := decodeCanonicalValue(dec)
		if err != nil {
			return nil, err
		}
		obj[key] = value
		seen[key] = struct{}{}
	}
}

func decodeCanonicalArray(dec *json.Decoder) ([]any, error) {
	arr := []any{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("canonical JSON: %w", err)
		}
		if delim, ok := tok.(json.Delim); ok {
			if delim == ']' {
				return arr, nil
			}
			value, err := decodeCanonicalToken(dec, tok)
			if err != nil {
				return nil, err
			}
			arr = append(arr, value)
			continue
		}
		arr = append(arr, tok)
	}
}

func writeCanonicalJSON(buf *bytes.Buffer, value any) error {
	switch v := value.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if v {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case string:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("canonical JSON: encode string: %w", err)
		}
		buf.Write(encoded)
	case json.Number:
		canonical, err := canonicalNumber(string(v))
		if err != nil {
			return err
		}
		buf.WriteString(canonical)
	case []any:
		buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalJSON(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		buf.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			encodedKey, err := json.Marshal(key)
			if err != nil {
				return fmt.Errorf("canonical JSON: encode object key: %w", err)
			}
			buf.Write(encodedKey)
			buf.WriteByte(':')
			if err := writeCanonicalJSON(buf, v[key]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("canonical JSON: unsupported value type %T", value)
	}
	return nil
}

// canonicalNumber normalizes a valid JSON number literal to
// <sign><significant digits>e<decimal exponent>. It works on the decimal
// digits directly so no precision is lost for large integers.
func canonicalNumber(literal string) (string, error) {
	s := literal
	negative := false
	if strings.HasPrefix(s, "-") {
		negative = true
		s = s[1:]
	}
	exp := new(big.Int)
	if idx := strings.IndexAny(s, "eE"); idx >= 0 {
		expPart := strings.TrimPrefix(s[idx+1:], "+")
		if _, ok := exp.SetString(expPart, 10); !ok {
			return "", fmt.Errorf("canonical JSON: invalid number %q", literal)
		}
		s = s[:idx]
	}
	fracLen := 0
	if idx := strings.IndexByte(s, '.'); idx >= 0 {
		fracLen = len(s) - idx - 1
		s = s[:idx] + s[idx+1:]
	}
	if fracLen > 0 {
		exp.Sub(exp, big.NewInt(int64(fracLen)))
	}
	digits := strings.TrimLeft(s, "0")
	if digits == "" {
		// Every representation of zero canonicalizes to "0", including -0.
		return "0", nil
	}
	trimmed := strings.TrimRight(digits, "0")
	if stripped := len(digits) - len(trimmed); stripped > 0 {
		exp.Add(exp, big.NewInt(int64(stripped)))
		digits = trimmed
	}
	sign := ""
	if negative {
		sign = "-"
	}
	return sign + digits + "e" + exp.String(), nil
}

// ComputeIdempotencyKey derives a deterministic key from the logical identity
// of an event: source, agent, session, task, type, occurrence time,
// correlation ID and canonicalized payload. It deliberately excludes the event
// ID, observation time, reliability, metadata and raw provider event so
// retries of the same occurrence deduplicate even when re-observed or
// re-normalized.
//
// The payload is hashed in canonical JSON form (see CanonicalJSON) so
// semantically identical payloads with different whitespace, object key order
// or equivalent number representations produce the same key. The event's
// stored Payload is never modified here. If the payload is not valid JSON the
// raw bytes are hashed instead; LifecycleEvent.Validate rejects such events
// before they can be persisted.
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
	canonical, err := CanonicalJSON(payload)
	if err != nil {
		canonical = payload
	}
	write(string(canonical))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}
