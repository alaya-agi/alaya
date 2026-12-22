package codex_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/integration/codex"
	"github.com/alaya-agi/alaya/internal/integration/hooks"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
}

func normalize(t *testing.T, input string, details bool) event.LifecycleEvent {
	t.Helper()
	evt, err := codex.Normalize([]byte(input), hooks.Options{IncludeToolDetails: details, Now: fixedNow})
	if err != nil {
		t.Fatalf("Normalize(%s): %v", input, err)
	}
	check := evt
	check.ID = "test-preview"
	if err := check.Validate(); err != nil {
		t.Fatalf("normalized event invalid: %v", err)
	}
	if evt.ProtocolVersion != event.ProtocolVersion {
		t.Errorf("protocol_version = %q, want %q", evt.ProtocolVersion, event.ProtocolVersion)
	}
	if evt.Source.Provider != codex.Provider || evt.Source.Adapter != codex.AdapterName {
		t.Errorf("source = %+v, want %s/%s", evt.Source, codex.Provider, codex.AdapterName)
	}
	if evt.AgentID != codex.DefaultAgentID || evt.Reliability != event.ReliabilityObserved {
		t.Errorf("agent/reliability = %q/%q", evt.AgentID, evt.Reliability)
	}
	if !evt.OccurredAt.Equal(fixedNow()) || !evt.ObservedAt.Equal(fixedNow()) {
		t.Errorf("timestamps = %v/%v, want %v", evt.OccurredAt, evt.ObservedAt, fixedNow())
	}
	return evt
}

func decodeObject(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("decode JSON %s: %v", raw, err)
	}
	return out
}

func TestNormalizeSessionPromptAndStop(t *testing.T) {
	start := normalize(t, `{"session_id":"sess-c","hook_event_name":"SessionStart","cwd":"/work","model":"gpt-5-codex","permission_mode":"default","source":"startup","transcript_path":"/home/u/codex.jsonl"}`, false)
	if start.EventType != event.EventSessionStarted || start.SessionID != "sess-c" {
		t.Fatalf("start = %+v", start)
	}
	if start.IdempotencyKey != "" {
		t.Errorf("start key = %q", start.IdempotencyKey)
	}
	p := decodeObject(t, start.Payload)
	if p["source"] != "startup" || p["model"] != "gpt-5-codex" || p["permission_mode"] != "default" {
		t.Errorf("start payload = %v", p)
	}
	if _, exists := p["transcript_path"]; exists {
		t.Errorf("transcript_path leaked into payload: %v", p)
	}
	if raw := decodeObject(t, start.RawEvent); raw["transcript_path"] != "/home/u/codex.jsonl" {
		t.Errorf("raw event = %v", raw)
	}

	end := normalize(t, `{"session_id":"sess-c","hook_event_name":"SessionEnd","reason":"other"}`, false)
	if end.EventType != event.EventSessionEnded {
		t.Errorf("end type = %s", end.EventType)
	}

	prompt := normalize(t, `{"session_id":"sess-c","hook_event_name":"UserPromptSubmit","turn_id":"turn-1","prompt":"Refactor the parser"}`, false)
	if prompt.EventType != event.EventPromptSubmitted || prompt.IdempotencyKey != "codex:prompt.submitted:sess-c:turn-1" {
		t.Errorf("prompt = %+v", prompt)
	}
	if p := decodeObject(t, prompt.Payload); p["prompt"] != "Refactor the parser" || p["turn_id"] != "turn-1" {
		t.Errorf("prompt payload = %v", p)
	}

	stop := normalize(t, `{"session_id":"sess-c","hook_event_name":"Stop","turn_id":"turn-1","stop_hook_active":false,"last_assistant_message":"All green."}`, false)
	if stop.EventType != event.EventTaskCompleted || stop.IdempotencyKey != "codex:task.completed:sess-c:turn-1" {
		t.Errorf("stop = %+v", stop)
	}
	if p := decodeObject(t, stop.Payload); p["stop_hook_active"] != false || p["last_assistant_message"] != "All green." {
		t.Errorf("stop payload = %v", p)
	}
	continued := normalize(t, `{"session_id":"sess-c","hook_event_name":"Stop","turn_id":"turn-1","stop_hook_active":true}`, false)
	if continued.EventType != event.EventTaskUpdated {
		t.Errorf("continued stop type = %s", continued.EventType)
	}

	interrupt := normalize(t, `{"session_id":"sess-c","hook_event_name":"Interrupt","turn_id":"turn-2","permission_mode":"plan"}`, false)
	if interrupt.EventType != event.EventTaskAborted || interrupt.IdempotencyKey != "codex:task.aborted:sess-c:turn-2" {
		t.Errorf("interrupt = %+v", interrupt)
	}
	if p := decodeObject(t, interrupt.Payload); p["turn_id"] != "turn-2" || p["permission_mode"] != "plan" {
		t.Errorf("interrupt payload = %v", p)
	}
}

func TestNormalizeToolEventsAndCapturePolicy(t *testing.T) {
	input := `{"session_id":"sess-c","hook_event_name":"PreToolUse","turn_id":"turn-1","tool_name":"Bash","tool_use_id":"call-1","tool_input":{"command":"echo ok","api_key":"plain-secret-value"}}`

	off := normalize(t, input, false)
	if off.EventType != event.EventToolStarted || off.IdempotencyKey != "codex:tool.started:sess-c:call-1" {
		t.Errorf("pre tool = %+v", off)
	}
	p := decodeObject(t, off.Payload)
	if p["tool_name"] != "Bash" || p["tool_use_id"] != "call-1" || p["turn_id"] != "turn-1" {
		t.Errorf("pre tool payload = %v", p)
	}
	if _, exists := p["tool_input"]; exists {
		t.Errorf("tool_input stored with tool_details disabled: %v", p)
	}
	if raw := decodeObject(t, off.RawEvent); raw["tool_input"] != nil {
		t.Errorf("raw event kept tool_input with tool_details disabled: %v", raw)
	}

	on := normalize(t, input, true)
	p = decodeObject(t, on.Payload)
	tool, ok := p["tool_input"].(map[string]any)
	if !ok || tool["command"] != "echo ok" || tool["api_key"] != "[REDACTED]" {
		t.Errorf("tool_input = %#v", p["tool_input"])
	}
	if raw := decodeObject(t, on.RawEvent); decodeObject(t, mustJSON(t, raw["tool_input"]))["api_key"] != "[REDACTED]" {
		t.Errorf("raw tool_input not redacted: %v", raw["tool_input"])
	}

	// Without tool_use_id no fallback key is synthesized, so distinct calls to
	// the same tool within one turn are not collapsed into one event.
	fallback := normalize(t, `{"session_id":"sess-c","hook_event_name":"PostToolUse","turn_id":"turn-1","tool_name":"apply_patch","tool_input":{"patch":"x"},"tool_response":{"ok":true}}`, false)
	if fallback.EventType != event.EventToolCompleted || fallback.IdempotencyKey != "" {
		t.Errorf("post fallback = %+v", fallback)
	}
	if p := decodeObject(t, fallback.Payload); p["tool_name"] != "apply_patch" || p["tool_response"] != nil {
		t.Errorf("post payload = %v", p)
	}
	// Reordered JSON fields produce the same key.
	reordered := normalize(t, `{"tool_use_id":"call-1","tool_name":"Bash","hook_event_name":"PreToolUse","turn_id":"turn-1","session_id":"sess-c"}`, false)
	if reordered.IdempotencyKey != off.IdempotencyKey {
		t.Errorf("reordered key = %q, want %q", reordered.IdempotencyKey, off.IdempotencyKey)
	}
	// A non-boolean stop_hook_active is ignored; Stop stays task.completed.
	typed := normalize(t, `{"session_id":"sess-c","hook_event_name":"Stop","turn_id":"turn-3","stop_hook_active":"yes"}`, false)
	if typed.EventType != event.EventTaskCompleted {
		t.Errorf("wrong-typed stop_hook_active changed type: %s", typed.EventType)
	}
	if p := decodeObject(t, typed.Payload); p["stop_hook_active"] != nil {
		t.Errorf("wrong-typed stop_hook_active copied: %v", p)
	}
}

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func TestNormalizeSubagentCompactionAndUnknown(t *testing.T) {
	subStart := normalize(t, `{"session_id":"sess-c","hook_event_name":"SubagentStart","turn_id":"turn-1","agent_id":"spawn-1","agent_type":"explorer"}`, false)
	if subStart.EventType != hooks.EventSubagentStarted || subStart.IdempotencyKey != "codex:subagent.started:sess-c:spawn-1:turn-1" {
		t.Errorf("subagent start = %+v", subStart)
	}
	if p := decodeObject(t, subStart.Payload); p["provider_agent_id"] != "spawn-1" || p["agent_type"] != "explorer" {
		t.Errorf("subagent payload = %v", p)
	}
	subStop := normalize(t, `{"session_id":"sess-c","hook_event_name":"SubagentStop","turn_id":"turn-1","agent_id":"spawn-1","agent_type":"explorer","stop_hook_active":false,"last_assistant_message":"Found it"}`, false)
	if subStop.EventType != hooks.EventSubagentCompleted {
		t.Errorf("subagent stop type = %s", subStop.EventType)
	}

	pre := normalize(t, `{"session_id":"sess-c","hook_event_name":"PreCompact","turn_id":"turn-1","trigger":"auto"}`, false)
	if pre.EventType != hooks.EventContextCompacting || pre.IdempotencyKey != "" {
		t.Errorf("precompact = %+v", pre)
	}
	if p := decodeObject(t, pre.Payload); p["trigger"] != "auto" {
		t.Errorf("precompact payload = %v", p)
	}
	post := normalize(t, `{"session_id":"sess-c","hook_event_name":"PostCompact","turn_id":"turn-1","trigger":"manual"}`, false)
	if post.EventType != event.EventContextCompacted {
		t.Errorf("postcompact type = %s", post.EventType)
	}

	perm := normalize(t, `{"session_id":"sess-c","hook_event_name":"PermissionRequest","turn_id":"turn-1","tool_name":"Bash","tool_input":{"command":"rm -rf /tmp/x"}}`, false)
	if perm.EventType != "codex.hook.permission_request" {
		t.Errorf("permission event type = %s", perm.EventType)
	}
	if p := decodeObject(t, perm.Payload); p["tool_name"] != "Bash" || p["tool_input"] != nil {
		t.Errorf("permission payload = %v", p)
	}
	modelReq := normalize(t, `{"session_id":"sess-c","hook_event_name":"PreModelRequest","turn_id":"turn-1"}`, false)
	if modelReq.EventType != "codex.hook.pre_model_request" {
		t.Errorf("model request type = %s", modelReq.EventType)
	}
}

func TestNormalizeRejectsMalformedInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", "empty"},
		{"malformed", "{", "not valid JSON"},
		{"trailing", `{"session_id":"s","hook_event_name":"Stop"} []`, "trailing data"},
		{"scalar", `"text"`, "JSON object"},
		{"missing session", `{"hook_event_name":"Stop"}`, "session_id is required"},
		{"missing hook name", `{"session_id":"s"}`, "hook_event_name is required"},
	}
	for _, tc := range cases {
		_, err := codex.Normalize([]byte(tc.raw), hooks.Options{Now: fixedNow})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s error = %v, want containing %q", tc.name, err, tc.want)
		}
		if err != nil && !strings.Contains(err.Error(), "codex hook input:") {
			t.Errorf("%s error prefix missing: %v", tc.name, err)
		}
	}
}

func TestNormalizeExplicitTaskID(t *testing.T) {
	reserved := normalize(t, `{"session_id":"sess-c","hook_event_name":"UserPromptSubmit","turn_id":"turn-1","prompt":"Refactor","alaya_task_id":"P8R-T1"}`, false)
	if reserved.TaskID != "P8R-T1" || reserved.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceInput {
		t.Errorf("reserved task mapping = task %q metadata %v", reserved.TaskID, reserved.Metadata)
	}
	generic := normalize(t, `{"session_id":"sess-c","hook_event_name":"Stop","turn_id":"turn-1","task_id":"manifest-2"}`, false)
	if generic.TaskID != "manifest-2" || generic.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceInput {
		t.Errorf("generic task mapping = task %q metadata %v", generic.TaskID, generic.Metadata)
	}
	opts := hooks.Options{Now: fixedNow, TaskID: "P8R-T1"}
	withOpts, err := codex.Normalize([]byte(`{"session_id":"sess-c","hook_event_name":"Stop","turn_id":"turn-1","task_id":"input-id"}`), opts)
	if err != nil {
		t.Fatalf("Normalize with option: %v", err)
	}
	if withOpts.TaskID != "P8R-T1" || withOpts.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceOption {
		t.Errorf("option task mapping = task %q metadata %v", withOpts.TaskID, withOpts.Metadata)
	}
}
