package claude_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/integration/claude"
	"github.com/alaya-agi/alaya/internal/integration/hooks"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
}

func normalize(t *testing.T, input string, details bool) event.LifecycleEvent {
	t.Helper()
	evt, err := claude.Normalize([]byte(input), hooks.Options{IncludeToolDetails: details, Now: fixedNow})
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
	if evt.Source.Provider != claude.Provider || evt.Source.Adapter != claude.AdapterName {
		t.Errorf("source = %+v, want %s/%s", evt.Source, claude.Provider, claude.AdapterName)
	}
	if evt.AgentID != claude.DefaultAgentID || evt.Reliability != event.ReliabilityObserved {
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

func TestNormalizeSessionEvents(t *testing.T) {
	start := normalize(t, `{"session_id":"sess-1","hook_event_name":"SessionStart","cwd":"/repo","source":"startup","model":"claude-sonnet-4-5","transcript_path":"/home/u/t.jsonl"}`, false)
	if start.EventType != event.EventSessionStarted || start.SessionID != "sess-1" {
		t.Fatalf("start = %+v", start)
	}
	if start.IdempotencyKey != "" {
		t.Errorf("session start key = %q, want empty", start.IdempotencyKey)
	}
	if start.Metadata["provider_event"] != "SessionStart" {
		t.Errorf("metadata = %v", start.Metadata)
	}
	payload := decodeObject(t, start.Payload)
	if payload["source"] != "startup" || payload["model"] != "claude-sonnet-4-5" || payload["cwd"] != "/repo" || payload["hook_event_name"] != "SessionStart" {
		t.Errorf("start payload = %v", payload)
	}
	if _, exists := payload["transcript_path"]; exists {
		t.Errorf("transcript_path leaked into payload: %v", payload)
	}
	raw := decodeObject(t, start.RawEvent)
	if raw["transcript_path"] != "/home/u/t.jsonl" {
		t.Errorf("raw event missing transcript_path: %v", raw)
	}

	end := normalize(t, `{"session_id":"sess-1","hook_event_name":"SessionEnd","cwd":"/repo","reason":"logout"}`, false)
	if end.EventType != event.EventSessionEnded {
		t.Errorf("end type = %s", end.EventType)
	}
	if payload := decodeObject(t, end.Payload); payload["reason"] != "logout" {
		t.Errorf("end payload = %v", payload)
	}
}

func TestNormalizePromptAndStop(t *testing.T) {
	prompt := normalize(t, `{"session_id":"sess-1","hook_event_name":"UserPromptSubmit","prompt_id":"prompt-1","prompt":"Fix the parser"}`, false)
	if prompt.EventType != event.EventPromptSubmitted {
		t.Errorf("prompt type = %s", prompt.EventType)
	}
	if prompt.IdempotencyKey != "claude-code:prompt.submitted:sess-1:prompt-1" {
		t.Errorf("prompt key = %q", prompt.IdempotencyKey)
	}
	if payload := decodeObject(t, prompt.Payload); payload["prompt"] != "Fix the parser" {
		t.Errorf("prompt payload = %v", payload)
	}

	stop := normalize(t, `{"session_id":"sess-1","hook_event_name":"Stop","prompt_id":"prompt-1","stop_hook_active":false,"last_assistant_message":"Done."}`, false)
	if stop.EventType != event.EventTaskCompleted {
		t.Errorf("stop type = %s", stop.EventType)
	}
	if stop.IdempotencyKey != "claude-code:task.completed:sess-1:prompt-1" {
		t.Errorf("stop key = %q", stop.IdempotencyKey)
	}
	payload := decodeObject(t, stop.Payload)
	if payload["stop_hook_active"] != false || payload["last_assistant_message"] != "Done." {
		t.Errorf("stop payload = %v", payload)
	}

	cont := normalize(t, `{"session_id":"sess-1","hook_event_name":"Stop","stop_hook_active":true}`, false)
	if cont.EventType != event.EventTaskUpdated {
		t.Errorf("continuation stop type = %s, want task.updated", cont.EventType)
	}

	failure := normalize(t, `{"session_id":"sess-1","hook_event_name":"StopFailure","prompt_id":"prompt-2","error":"provider overloaded","error_type":"api_error"}`, false)
	if failure.EventType != event.EventTaskFailed {
		t.Errorf("stop failure type = %s", failure.EventType)
	}
	if failure.IdempotencyKey != "claude-code:task.failed:sess-1:prompt-2" {
		t.Errorf("stop failure key = %q", failure.IdempotencyKey)
	}
}

func TestNormalizeToolEventsAndCapturePolicy(t *testing.T) {
	toolInput := `{"command":"curl -H 'Authorization: Bearer abcdefghijklmnop123456' https://user:pass12345@example.com/x","api_key":"sk-1234567890abcdefghij","nested":{"client_secret":"supersecret","max_tokens":4096},"note":"password=hunter2hunter2"}`
	input := `{"session_id":"sess-1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":` + toolInput + `}`

	redacted := normalize(t, input, false)
	if redacted.EventType != event.EventToolStarted {
		t.Errorf("type = %s", redacted.EventType)
	}
	if redacted.IdempotencyKey != "claude-code:tool.started:sess-1:toolu_1" {
		t.Errorf("key = %q", redacted.IdempotencyKey)
	}
	payload := decodeObject(t, redacted.Payload)
	if payload["tool_name"] != "Bash" || payload["tool_use_id"] != "toolu_1" {
		t.Errorf("payload = %v", payload)
	}
	if _, exists := payload["tool_input"]; exists {
		t.Errorf("tool_input stored with tool_details disabled: %v", payload)
	}
	raw := decodeObject(t, redacted.RawEvent)
	if _, exists := raw["tool_input"]; exists {
		t.Errorf("raw event kept tool_input with tool_details disabled: %v", raw)
	}

	full := normalize(t, input, true)
	payload = decodeObject(t, full.Payload)
	tool, ok := payload["tool_input"].(map[string]any)
	if !ok {
		t.Fatalf("tool_input = %#v", payload["tool_input"])
	}
	if tool["api_key"] != "[REDACTED]" {
		t.Errorf("api_key = %v", tool["api_key"])
	}
	nested, _ := tool["nested"].(map[string]any)
	if nested["client_secret"] != "[REDACTED]" {
		t.Errorf("nested = %v", nested)
	}
	if num, ok := nested["max_tokens"].(json.Number); !ok || num.String() != "4096" {
		t.Errorf("max_tokens = %#v, want exact 4096", nested["max_tokens"])
	}
	command, _ := tool["command"].(string)
	if strings.Contains(command, "abcdefghijklmnop123456") || strings.Contains(command, "pass12345") {
		t.Errorf("command secrets not redacted: %q", command)
	}
	if !strings.Contains(command, "Bearer [REDACTED]") || !strings.Contains(command, "user:[REDACTED]@") {
		t.Errorf("command redaction markers missing: %q", command)
	}
	if note, _ := tool["note"].(string); strings.Contains(note, "hunter2hunter2") {
		t.Errorf("note secret not redacted: %q", note)
	}
	rawTool, _ := decodeObject(t, full.RawEvent)["tool_input"].(map[string]any)
	if rawTool["api_key"] != "[REDACTED]" {
		t.Errorf("raw event tool_input not redacted: %v", rawTool)
	}

	post := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":"ls"},"tool_response":{"stdout":"ok","token":"abc"}}`, false)
	if post.EventType != event.EventToolCompleted {
		t.Errorf("post type = %s", post.EventType)
	}
	if p := decodeObject(t, post.Payload); p["tool_response"] != nil {
		t.Errorf("post payload kept tool_response: %v", p)
	}
	postFull := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_response":{"stdout":"ok","token":"abc"}}`, true)
	p := decodeObject(t, postFull.Payload)
	resp, _ := p["tool_response"].(map[string]any)
	if resp["stdout"] != "ok" || resp["token"] != "[REDACTED]" {
		t.Errorf("post response = %v", resp)
	}

	failed := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_use_id":"toolu_2","error":"exit 1: api_key=sk-abcdefghijklmnopqrst","is_interrupt":false}`, false)
	if failed.EventType != event.EventToolFailed {
		t.Errorf("failure type = %s", failed.EventType)
	}
	fp := decodeObject(t, failed.Payload)
	if fp["is_interrupt"] != false || fp["error"] != nil {
		t.Errorf("failure payload = %v", fp)
	}
	failedFull := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_use_id":"toolu_2","error":"exit 1: api_key=sk-abcdefghijklmnopqrst","is_interrupt":false}`, true)
	if ep, _ := decodeObject(t, failedFull.Payload)["error"].(string); strings.Contains(ep, "sk-abcdefghijklmnopqrst") || !strings.Contains(ep, "[REDACTED]") {
		t.Errorf("failure error not redacted: %q", ep)
	}
}

func TestNormalizeSubagentCompactionAndTaskList(t *testing.T) {
	subStart := normalize(t, `{"session_id":"sess-1","hook_event_name":"SubagentStart","agent_id":"sub-1","agent_type":"Explore"}`, false)
	if subStart.EventType != hooks.EventSubagentStarted || subStart.IdempotencyKey != "claude-code:subagent.started:sess-1:sub-1" {
		t.Errorf("subagent start = %+v", subStart)
	}
	if p := decodeObject(t, subStart.Payload); p["provider_agent_id"] != "sub-1" || p["agent_type"] != "Explore" {
		t.Errorf("subagent payload = %v", p)
	}
	subStop := normalize(t, `{"session_id":"sess-1","hook_event_name":"SubagentStop","agent_id":"sub-1","agent_type":"Explore","stop_hook_active":false,"last_assistant_message":"Done"}`, false)
	if subStop.EventType != hooks.EventSubagentCompleted || subStop.IdempotencyKey != "claude-code:subagent.completed:sess-1:sub-1" {
		t.Errorf("subagent stop = %+v", subStop)
	}
	if p := decodeObject(t, subStop.Payload); p["last_assistant_message"] != "Done" {
		t.Errorf("subagent stop payload = %v", p)
	}

	pre := normalize(t, `{"session_id":"sess-1","hook_event_name":"PreCompact","trigger":"auto","custom_instructions":"keep decisions"}`, false)
	if pre.EventType != hooks.EventContextCompacting {
		t.Errorf("precompact type = %s", pre.EventType)
	}
	if p := decodeObject(t, pre.Payload); p["trigger"] != "auto" || p["custom_instructions"] != "keep decisions" {
		t.Errorf("precompact payload = %v", p)
	}
	post := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostCompact","trigger":"auto"}`, false)
	if post.EventType != event.EventContextCompacted {
		t.Errorf("postcompact type = %s", post.EventType)
	}

	created := normalize(t, `{"session_id":"sess-1","hook_event_name":"TaskCreated","task_id":"42","task_subject":"Write tests","task_description":"cover hooks"}`, false)
	if created.EventType != hooks.EventAgentTaskCreated || created.IdempotencyKey != "claude-code:agent.task.created:sess-1:42" {
		t.Errorf("task created = %+v", created)
	}
	if p := decodeObject(t, created.Payload); p["provider_task_id"] != "42" || p["task_subject"] != "Write tests" {
		t.Errorf("task created payload = %v", p)
	}
	completed := normalize(t, `{"session_id":"sess-1","hook_event_name":"TaskCompleted","task_id":"42"}`, false)
	if completed.EventType != hooks.EventAgentTaskCompleted {
		t.Errorf("task completed type = %s", completed.EventType)
	}
}

func TestNormalizeTypedFieldsAndStopFailureCapture(t *testing.T) {
	// Wrong-typed optional fields are ignored: a non-boolean stop_hook_active
	// must not turn Stop into task.updated, and wrong-typed booleans/ids are
	// not copied into normalized payloads.
	stop := normalize(t, `{"session_id":"sess-1","hook_event_name":"Stop","stop_hook_active":"yes","last_assistant_message":"Done"}`, false)
	if stop.EventType != event.EventTaskCompleted {
		t.Errorf("wrong-typed stop_hook_active changed event type: %s", stop.EventType)
	}
	if p := decodeObject(t, stop.Payload); p["stop_hook_active"] != nil {
		t.Errorf("wrong-typed stop_hook_active copied: %v", p)
	}

	failed := normalize(t, `{"session_id":"sess-1","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_use_id":"tu-1","is_interrupt":"true","error":"boom"}`, false)
	if p := decodeObject(t, failed.Payload); p["is_interrupt"] != nil {
		t.Errorf("wrong-typed is_interrupt copied: %v", p)
	}

	task := normalize(t, `{"session_id":"sess-1","hook_event_name":"TaskCreated","task_id":42,"task_subject":"Numeric id"}`, false)
	if p := decodeObject(t, task.Payload); p["provider_task_id"] != nil {
		t.Errorf("wrong-typed task_id copied: %v", p)
	}

	// StopFailure error is gated by capture.tool_details; error_type and
	// stop_hook_active are always kept.
	failureInput := `{"session_id":"sess-1","hook_event_name":"StopFailure","prompt_id":"prompt-2","error":"provider overloaded: api_key=sk-abcdefghijklmnopqrst","error_type":"api_error","stop_hook_active":false}`
	failure := normalize(t, failureInput, false)
	p := decodeObject(t, failure.Payload)
	if p["error"] != nil || p["error_type"] != "api_error" || p["stop_hook_active"] != false {
		t.Errorf("stop failure without details payload = %v", p)
	}
	if raw := decodeObject(t, failure.RawEvent); raw["error"] != nil || raw["error_type"] != "api_error" {
		t.Errorf("stop failure raw without details = %v", raw)
	}
	full := normalize(t, failureInput, true)
	p = decodeObject(t, full.Payload)
	if errMsg, _ := p["error"].(string); !strings.Contains(errMsg, "[REDACTED]") || strings.Contains(errMsg, "sk-abcdefghijklmnopqrst") {
		t.Errorf("stop failure error not redacted: %q", errMsg)
	}
	if raw := decodeObject(t, full.RawEvent); raw["error"] == nil {
		t.Errorf("raw event missing error with details enabled: %v", raw)
	}
}

func TestNormalizeUnknownEventAndTolerance(t *testing.T) {
	evt := normalize(t, `{"session_id":"sess-1","hook_event_name":"FutureHookV2","cwd":42,"model":true,"new_field":{"id":9007199254740993}}`, false)
	if evt.EventType != "claude.hook.future_hook_v2" {
		t.Errorf("unknown event type = %s", evt.EventType)
	}
	p := decodeObject(t, evt.Payload)
	if _, exists := p["cwd"]; exists {
		t.Errorf("wrong-typed cwd copied: %v", p)
	}
	if _, exists := p["model"]; exists {
		t.Errorf("wrong-typed model copied: %v", p)
	}
	nf, _ := p["new_field"].(map[string]any)
	if num, ok := nf["id"].(json.Number); !ok || num.String() != "9007199254740993" {
		t.Errorf("new_field.id = %#v, want exact json.Number", nf["id"])
	}
	if evt.Metadata["provider_event"] != "FutureHookV2" {
		t.Errorf("metadata = %v", evt.Metadata)
	}
	if evt.IdempotencyKey != "" {
		t.Errorf("unknown event key = %q, want empty", evt.IdempotencyKey)
	}
}

func TestNormalizeExplicitTaskID(t *testing.T) {
	reserved := normalize(t, `{"session_id":"sess-1","hook_event_name":"UserPromptSubmit","prompt":"Fix bug","alaya_task_id":"P8R-T1"}`, false)
	if reserved.TaskID != "P8R-T1" || reserved.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceInput {
		t.Errorf("reserved task mapping = task %q metadata %v", reserved.TaskID, reserved.Metadata)
	}

	generic := normalize(t, `{"session_id":"sess-1","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"tu-1","task_id":"manifest-2"}`, false)
	if generic.TaskID != "manifest-2" || generic.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceInput {
		t.Errorf("generic task mapping = task %q metadata %v", generic.TaskID, generic.Metadata)
	}

	// Claude TaskCreated/TaskCompleted use task_id for the provider's own task
	// list ID, which must not become an ALAYA task ID.
	providerTask := normalize(t, `{"session_id":"sess-1","hook_event_name":"TaskCreated","task_id":"42","task_subject":"Write tests"}`, false)
	if providerTask.TaskID != "" {
		t.Errorf("provider TaskCreated task_id = %q, want empty ALAYA task ID", providerTask.TaskID)
	}
	if _, exists := providerTask.Metadata[hooks.MetaTaskIDSource]; exists {
		t.Errorf("provider TaskCreated has task id source metadata: %v", providerTask.Metadata)
	}
	if p := decodeObject(t, providerTask.Payload); p["provider_task_id"] != "42" {
		t.Errorf("provider task payload = %v", p)
	}
	reservedOnProviderTask := normalize(t, `{"session_id":"sess-1","hook_event_name":"TaskCompleted","task_id":"42","alaya_task_id":"P8R-T1"}`, false)
	if reservedOnProviderTask.TaskID != "P8R-T1" {
		t.Errorf("TaskCompleted alaya_task_id = %q, want P8R-T1", reservedOnProviderTask.TaskID)
	}
	if p := decodeObject(t, reservedOnProviderTask.Payload); p["provider_task_id"] != "42" {
		t.Errorf("TaskCompleted provider_task_id = %v, want 42", p["provider_task_id"])
	}

	opts := hooks.Options{Now: fixedNow, TaskID: "P8R-T1"}
	withOpts, err := claude.Normalize([]byte(`{"session_id":"sess-1","hook_event_name":"Stop","task_id":"42"}`), opts)
	if err != nil {
		t.Fatalf("Normalize with option: %v", err)
	}
	if withOpts.TaskID != "P8R-T1" || withOpts.Metadata[hooks.MetaTaskIDSource] != hooks.TaskIDSourceOption {
		t.Errorf("option task mapping = task %q metadata %v", withOpts.TaskID, withOpts.Metadata)
	}
}

func TestNormalizeRejectsMalformedInput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "  ", "empty"},
		{"malformed", "{", "not valid JSON"},
		{"trailing", `{"session_id":"s","hook_event_name":"Stop"} {}`, "trailing data"},
		{"array", `[]`, "JSON object"},
		{"missing session", `{"hook_event_name":"Stop"}`, "session_id is required"},
		{"wrong-typed session", `{"session_id":42,"hook_event_name":"Stop"}`, "session_id is required"},
		{"missing hook name", `{"session_id":"s"}`, "hook_event_name is required"},
	}
	for _, tc := range cases {
		_, err := claude.Normalize([]byte(tc.raw), hooks.Options{Now: fixedNow})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s error = %v, want containing %q", tc.name, err, tc.want)
		}
		if err != nil && !strings.Contains(err.Error(), "claude hook input:") {
			t.Errorf("%s error prefix missing: %v", tc.name, err)
		}
	}
}
