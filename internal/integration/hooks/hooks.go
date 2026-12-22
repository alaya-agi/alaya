// Package hooks contains provider-neutral helpers shared by the Claude Code
// and Codex lifecycle hook adapters: strict JSON input parsing, field
// extraction, redaction, normalized payload encoding and idempotency-key
// construction. It depends only on the standard library and the event domain.
package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/alaya-agi/alaya/internal/domain/event"
)

// Extension event types normalized from provider lifecycle hooks that do not
// map onto the initial protocol event set. The protocol explicitly allows
// unknown event types and preserves them as-is.
const (
	EventSubagentStarted    = event.EventType("subagent.started")
	EventSubagentCompleted  = event.EventType("subagent.completed")
	EventContextCompacting  = event.EventType("context.compacting")
	EventAgentTaskCreated   = event.EventType("agent.task.created")
	EventAgentTaskCompleted = event.EventType("agent.task.completed")
)

// Reserved hook input fields and event metadata used to associate hook events
// with an explicit manifest or MCP task ID.
const (
	// TaskIDInputField is the reserved hook input field carrying an explicit
	// ALAYA task ID. It takes precedence over the generic task_id field for
	// hooks whose provider schema does not define task_id.
	TaskIDInputField = "alaya_task_id"
	// MetaTaskIDSource records where an explicit task ID came from.
	MetaTaskIDSource = "alaya.task.id_source"
	// TaskIDSourceInput marks a task ID read from the hook payload.
	TaskIDSourceInput = "hook_input"
	// TaskIDSourceOption marks a task ID supplied through Options, such as
	// --task-id or ALAYA_TASK_ID.
	TaskIDSourceOption = "hook_option"
)

// Options controls adapter normalization.
type Options struct {
	// IncludeToolDetails keeps tool_input, tool_response and error fields in
	// tool event payloads and raw events. When false those fields are omitted
	// everywhere, matching capture.tool_details (default false).
	IncludeToolDetails bool
	// Now returns the observation time; nil selects time.Now.
	Now func() time.Time
	// TaskID is an optional explicit ALAYA task ID applied to every event
	// normalized with these options, letting hooks and MCP share one task row.
	TaskID string
}

// NowUTC returns the observation timestamp normalized to UTC.
func (o Options) NowUTC() time.Time {
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	return now().UTC()
}

// ParseObject decodes raw as a single JSON object. Numbers are decoded as
// json.Number so large integers keep their exact value; trailing data and
// non-object roots are rejected.
func ParseObject(raw []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("hook input is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("hook input is not valid JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, errors.New("hook input has trailing data")
		}
		return nil, fmt.Errorf("hook input is not valid JSON: %w", err)
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("hook input must be a JSON object")
	}
	return obj, nil
}

// StringField returns a trimmed string value for key, or "" when absent or not
// a string.
func StringField(obj map[string]any, key string) string {
	s, ok := obj[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

// BoolField returns the boolean value for key and whether it was present as a
// boolean.
func BoolField(obj map[string]any, key string) (bool, bool) {
	b, ok := obj[key].(bool)
	return b, ok
}

// CopyField copies key from src into dst when present and non-nil.
func CopyField(dst, src map[string]any, key string) {
	if v, ok := src[key]; ok && v != nil {
		dst[key] = v
	}
}

// CopyBoolField copies src[key] into dst[key] when the value is a boolean.
// Wrong-typed optional fields are ignored.
func CopyBoolField(dst, src map[string]any, key string) {
	b, ok := src[key].(bool)
	if !ok {
		return
	}
	dst[key] = b
}

// CopyStringField copies src[key] into dst[key] when the value is a non-empty
// string. Wrong-typed or empty optional fields are ignored.
func CopyStringField(dst, src map[string]any, key string) {
	CopyStringFieldAs(dst, src, key, key)
}

// CopyStringFieldAs copies src[key] into dst[outKey] when the value is a
// non-empty string.
func CopyStringFieldAs(dst, src map[string]any, key, outKey string) {
	s, ok := src[key].(string)
	if !ok {
		return
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	dst[outKey] = s
}

// WithoutKeys returns a shallow copy of obj without the listed top-level keys.
func WithoutKeys(obj map[string]any, keys ...string) map[string]any {
	drop := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		drop[k] = struct{}{}
	}
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		if _, skip := drop[k]; skip {
			continue
		}
		out[k] = v
	}
	return out
}

// Payload encodes normalized payload fields as JSON after redaction. Fields
// with nil values are skipped.
func Payload(fields map[string]any) (json.RawMessage, error) {
	clean := make(map[string]any, len(fields))
	for k, v := range fields {
		if v == nil {
			continue
		}
		clean[k] = Redact(v)
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, fmt.Errorf("encode normalized payload: %w", err)
	}
	return raw, nil
}

// RawEventJSON encodes a redacted copy of the provider input for
// LifecycleEvent.RawEvent. Callers pass the object with any disabled capture
// fields already removed.
func RawEventJSON(obj map[string]any) (json.RawMessage, error) {
	redacted, ok := Redact(obj).(map[string]any)
	if !ok {
		return nil, errors.New("encode raw event: input is not an object")
	}
	raw, err := json.Marshal(redacted)
	if err != nil {
		return nil, fmt.Errorf("encode raw event: %w", err)
	}
	return raw, nil
}

// IdempotencyKey builds a deterministic key from the provider, event type,
// session and provider-stable identifiers. It returns "" when no identifier
// value is available so ingestion derives a key from the event content. Long
// keys are replaced by a SHA-256 digest to respect the protocol limit.
func IdempotencyKey(provider string, eventType event.EventType, sessionID string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			parts = append(parts, v)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	key := strings.Join(append([]string{provider, string(eventType), sessionID}, parts...), ":")
	if len(key) > 200 {
		sum := sha256.Sum256([]byte(key))
		return "sha256:" + hex.EncodeToString(sum[:])
	}
	return key
}

// ExplicitTaskID resolves an explicit ALAYA task ID and records its source.
// Options.TaskID (from --task-id or ALAYA_TASK_ID) is authoritative, followed
// by the reserved alaya_task_id input field. The generic task_id field is
// used only when allowTaskIDField is true; Claude's TaskCreated/TaskCompleted
// hooks use task_id for the provider's own task-list ID. Wrong-typed fields
// are ignored. Source is "" when no explicit task ID is available.
func ExplicitTaskID(obj map[string]any, opts Options, allowTaskIDField bool) (id, source string) {
	if taskID := strings.TrimSpace(opts.TaskID); taskID != "" {
		return taskID, TaskIDSourceOption
	}
	if taskID := StringField(obj, TaskIDInputField); taskID != "" {
		return taskID, TaskIDSourceInput
	}
	if allowTaskIDField {
		if taskID := StringField(obj, "task_id"); taskID != "" {
			return taskID, TaskIDSourceInput
		}
	}
	return "", ""
}

// SnakeCase converts a provider hook event name such as "FutureHookV2" to
// "future_hook_v2" for fallback normalized event types.
func SnakeCase(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		if r == '-' || r == ' ' || r == '.' {
			b.WriteByte('_')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	out := b.String()
	for strings.Contains(out, "__") {
		out = strings.ReplaceAll(out, "__", "_")
	}
	return strings.Trim(out, "_")
}
