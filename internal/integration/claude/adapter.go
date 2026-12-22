// Package claude normalizes Claude Code lifecycle hook payloads into ALAYA's
// provider-independent LifecycleEvent protocol. It depends only on the
// standard library, the event domain and the shared hook helpers.
package claude

import (
	"errors"
	"fmt"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/integration/hooks"
)

const (
	// Provider is the normalized event source provider for Claude Code.
	Provider = "claude-code"
	// AdapterName is the normalized event source adapter for hook capture.
	AdapterName = "claude-hooks"
	// DefaultAgentID is the stable ALAYA agent identity for Claude Code
	// sessions. Subagent ids from hook payloads are kept as provider_agent_id
	// instead so subagents never create conflicting agents on the same session.
	DefaultAgentID = "claude-code"
)

// toolDetailKeys are removed from normalized payloads and raw events unless
// capture.tool_details is enabled.
var toolDetailKeys = []string{"tool_input", "tool_response", "error", "error_details"}

// Normalize converts one Claude Code hook JSON object (the stdin payload of a
// hook command) into a validated, observed LifecycleEvent. It never touches
// storage or configuration; Capture policy is passed through opts.
func Normalize(raw []byte, opts hooks.Options) (event.LifecycleEvent, error) {
	obj, err := hooks.ParseObject(raw)
	if err != nil {
		return event.LifecycleEvent{}, fmt.Errorf("claude hook input: %w", err)
	}
	hookName := hooks.StringField(obj, "hook_event_name")
	if hookName == "" {
		return event.LifecycleEvent{}, errors.New("claude hook input: hook_event_name is required")
	}
	sessionID := hooks.StringField(obj, "session_id")
	if sessionID == "" {
		return event.LifecycleEvent{}, errors.New("claude hook input: session_id is required")
	}

	eventType := eventTypeFor(hookName, obj)
	allowTaskIDField := hookName != "TaskCreated" && hookName != "TaskCompleted"
	explicitTaskID, taskIDSource := hooks.ExplicitTaskID(obj, opts, allowTaskIDField)
	fields := commonFields(obj)
	applyEventFields(fields, obj, hookName, opts.IncludeToolDetails)
	payload, err := hooks.Payload(fields)
	if err != nil {
		return event.LifecycleEvent{}, err
	}

	rawSource := obj
	if !opts.IncludeToolDetails {
		rawSource = hooks.WithoutKeys(obj, toolDetailKeys...)
	}
	rawEvent, err := hooks.RawEventJSON(rawSource)
	if err != nil {
		return event.LifecycleEvent{}, err
	}

	metadata := map[string]string{"provider_event": hookName}
	if taskIDSource != "" {
		metadata[hooks.MetaTaskIDSource] = taskIDSource
	}
	now := opts.NowUTC()
	evt := event.LifecycleEvent{
		ProtocolVersion: event.ProtocolVersion,
		Source:          event.EventSource{Provider: Provider, Adapter: AdapterName},
		AgentID:         DefaultAgentID,
		SessionID:       sessionID,
		TaskID:          explicitTaskID,
		EventType:       eventType,
		OccurredAt:      now,
		ObservedAt:      now,
		Payload:         payload,
		Metadata:        metadata,
		IdempotencyKey:  idempotencyKey(eventType, sessionID, obj),
		Reliability:     event.ReliabilityObserved,
		RawEvent:        rawEvent,
	}
	evt.Normalize()
	// Validate everything except the event ID, which ingestion assigns.
	check := evt
	check.ID = "hook-preview"
	if err := check.Validate(); err != nil {
		return event.LifecycleEvent{}, fmt.Errorf("claude hook input: %w", err)
	}
	return evt, nil
}

func eventTypeFor(hookName string, obj map[string]any) event.EventType {
	switch hookName {
	case "SessionStart":
		return event.EventSessionStarted
	case "SessionEnd":
		return event.EventSessionEnded
	case "UserPromptSubmit":
		return event.EventPromptSubmitted
	case "PreToolUse":
		return event.EventToolStarted
	case "PostToolUse":
		return event.EventToolCompleted
	case "PostToolUseFailure":
		return event.EventToolFailed
	case "Stop":
		if active, _ := hooks.BoolField(obj, "stop_hook_active"); active {
			return event.EventTaskUpdated
		}
		return event.EventTaskCompleted
	case "StopFailure":
		return event.EventTaskFailed
	case "SubagentStart":
		return hooks.EventSubagentStarted
	case "SubagentStop":
		return hooks.EventSubagentCompleted
	case "PreCompact":
		return hooks.EventContextCompacting
	case "PostCompact":
		return event.EventContextCompacted
	case "TaskCreated":
		return hooks.EventAgentTaskCreated
	case "TaskCompleted":
		return hooks.EventAgentTaskCompleted
	default:
		return event.EventType("claude.hook." + hooks.SnakeCase(hookName))
	}
}

func commonFields(obj map[string]any) map[string]any {
	fields := make(map[string]any)
	hooks.CopyStringField(fields, obj, "hook_event_name")
	hooks.CopyStringField(fields, obj, "cwd")
	hooks.CopyStringField(fields, obj, "model")
	hooks.CopyStringField(fields, obj, "permission_mode")
	hooks.CopyStringField(fields, obj, "prompt_id")
	hooks.CopyStringField(fields, obj, "turn_id")
	hooks.CopyStringFieldAs(fields, obj, "agent_id", "provider_agent_id")
	hooks.CopyStringField(fields, obj, "agent_type")
	return fields
}

func applyEventFields(fields, obj map[string]any, hookName string, includeToolDetails bool) {
	detail := func(keys ...string) {
		if !includeToolDetails {
			return
		}
		for _, key := range keys {
			hooks.CopyField(fields, obj, key)
		}
	}
	switch hookName {
	case "SessionStart":
		hooks.CopyStringField(fields, obj, "source")
	case "SessionEnd":
		hooks.CopyStringField(fields, obj, "reason")
	case "UserPromptSubmit":
		hooks.CopyStringField(fields, obj, "prompt")
	case "PreToolUse":
		hooks.CopyStringField(fields, obj, "tool_name")
		hooks.CopyStringField(fields, obj, "tool_use_id")
		detail("tool_input")
	case "PostToolUse":
		hooks.CopyStringField(fields, obj, "tool_name")
		hooks.CopyStringField(fields, obj, "tool_use_id")
		detail("tool_input", "tool_response")
	case "PostToolUseFailure":
		hooks.CopyStringField(fields, obj, "tool_name")
		hooks.CopyStringField(fields, obj, "tool_use_id")
		hooks.CopyBoolField(fields, obj, "is_interrupt")
		detail("tool_input", "error", "error_details")
	case "Stop", "SubagentStop":
		hooks.CopyBoolField(fields, obj, "stop_hook_active")
		hooks.CopyStringField(fields, obj, "last_assistant_message")
	case "StopFailure":
		hooks.CopyStringField(fields, obj, "error_type")
		hooks.CopyBoolField(fields, obj, "stop_hook_active")
		if includeToolDetails {
			hooks.CopyStringField(fields, obj, "error")
		}
	case "SubagentStart":
		// provider_agent_id and agent_type are copied by commonFields.
	case "PreCompact":
		hooks.CopyStringField(fields, obj, "trigger")
		hooks.CopyStringField(fields, obj, "custom_instructions")
	case "PostCompact":
		hooks.CopyStringField(fields, obj, "trigger")
	case "TaskCreated", "TaskCompleted":
		hooks.CopyStringFieldAs(fields, obj, "task_id", "provider_task_id")
		hooks.CopyStringField(fields, obj, "task_subject")
		hooks.CopyStringField(fields, obj, "task_description")
	default:
		// Unknown or future hook event: keep redacted extra fields minus
		// transcript_path (and minus tool details when details capture is off).
		// Known common fields are handled explicitly above so wrong-typed
		// optional values are ignored instead of forwarded.
		skip := []string{"session_id", "hook_event_name", "cwd", "model", "permission_mode", "prompt_id", "turn_id", "agent_id", "agent_type", "transcript_path", hooks.TaskIDInputField}
		if !includeToolDetails {
			skip = append(skip, toolDetailKeys...)
		}
		for key, value := range hooks.WithoutKeys(obj, skip...) {
			if _, exists := fields[key]; !exists {
				fields[key] = value
			}
		}
	}
}

func idempotencyKey(eventType event.EventType, sessionID string, obj map[string]any) string {
	keyFor := func(field string) string {
		if id := hooks.StringField(obj, field); id != "" {
			return hooks.IdempotencyKey(Provider, eventType, sessionID, id)
		}
		return ""
	}
	switch eventType {
	case event.EventToolStarted, event.EventToolCompleted, event.EventToolFailed:
		return keyFor("tool_use_id")
	case event.EventPromptSubmitted, event.EventTaskCompleted, event.EventTaskUpdated, event.EventTaskFailed:
		return keyFor("prompt_id")
	case hooks.EventSubagentStarted, hooks.EventSubagentCompleted:
		return keyFor("agent_id")
	case hooks.EventAgentTaskCreated, hooks.EventAgentTaskCompleted:
		return keyFor("task_id")
	default:
		return ""
	}
}
