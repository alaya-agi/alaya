package hooks_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/integration/hooks"
)

func TestParseObject(t *testing.T) {
	obj, err := hooks.ParseObject([]byte(`{"session_id":"s","big":9007199254740993}`))
	if err != nil {
		t.Fatalf("ParseObject: %v", err)
	}
	if obj["session_id"] != "s" {
		t.Errorf("session_id = %v", obj["session_id"])
	}
	num, ok := obj["big"].(json.Number)
	if !ok || num.String() != "9007199254740993" {
		t.Errorf("big = %#v, want json.Number(9007199254740993)", obj["big"])
	}

	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "   ", "empty"},
		{"invalid", "{", "not valid JSON"},
		{"trailing", `{"a":1} {"b":2}`, "trailing data"},
		{"array", `[1,2]`, "JSON object"},
		{"string", `"x"`, "JSON object"},
	}
	for _, tc := range cases {
		if _, err := hooks.ParseObject([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s error = %v, want containing %q", tc.name, err, tc.want)
		}
	}
}

func TestRedact(t *testing.T) {
	input := map[string]any{
		"api_key":              "secret-value",
		"Authorization":        "Bearer abcdef",
		"nested":               map[string]any{"client_secret": "s3cr3t", "max_tokens": json.Number("4096")},
		"list":                 []any{map[string]any{"refresh_token": "rt-123"}, "sk-1234567890abcdefghij"},
		"command":              "curl -H 'Authorization: Bearer abcdefghijklmnop123456' https://user:pass12345@example.com/x",
		"note":                 "password=hunter2hunter2 and ghp_abcdefghijklmnopqrstuvwx",
		"safe":                 "plain text",
		"x_api_key":            "value",
		"proxy-authorization":  "Basic xyz",
		"empty_credentials":    "",
		"emails":               "contact a@b.example",
		"max_input_tokens_key": "keep",
	}
	out, ok := hooks.Redact(input).(map[string]any)
	if !ok {
		t.Fatalf("Redact returned %T", hooks.Redact(input))
	}
	if out["api_key"] != "[REDACTED]" || out["Authorization"] != "[REDACTED]" || out["x_api_key"] != "[REDACTED]" || out["proxy-authorization"] != "[REDACTED]" {
		t.Errorf("sensitive keys not redacted: %#v", out)
	}
	nested, ok := out["nested"].(map[string]any)
	if !ok {
		t.Fatalf("nested = %T", out["nested"])
	}
	if nested["client_secret"] != "[REDACTED]" {
		t.Errorf("nested client_secret = %v", nested["client_secret"])
	}
	if num, ok := nested["max_tokens"].(json.Number); !ok || num.String() != "4096" {
		t.Errorf("max_tokens = %#v, want json.Number(4096)", nested["max_tokens"])
	}
	list, ok := out["list"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("list = %#v", out["list"])
	}
	if item, _ := list[0].(map[string]any); item == nil || item["refresh_token"] != "[REDACTED]" {
		t.Errorf("list[0] = %#v", list[0])
	}
	if list[1] != "[REDACTED]" {
		t.Errorf("list[1] = %v, want [REDACTED]", list[1])
	}
	cmd, _ := out["command"].(string)
	if strings.Contains(cmd, "abcdefghijklmnop123456") || !strings.Contains(cmd, "Bearer [REDACTED]") {
		t.Errorf("bearer token not redacted: %q", cmd)
	}
	if strings.Contains(cmd, "pass12345") || !strings.Contains(cmd, "user:[REDACTED]@") {
		t.Errorf("url credentials not redacted: %q", cmd)
	}
	note, _ := out["note"].(string)
	if strings.Contains(note, "hunter2hunter2") || strings.Contains(note, "ghp_abcdefghijklmnopqrstuvwx") {
		t.Errorf("note secrets not redacted: %q", note)
	}
	if out["safe"] != "plain text" || out["emails"] != "contact a@b.example" || out["max_input_tokens_key"] != "keep" {
		t.Errorf("non-sensitive values altered: %#v", out)
	}
	// Redaction must not mutate the input map.
	if input["api_key"] != "secret-value" {
		t.Errorf("Redact mutated input: %v", input["api_key"])
	}
}

func TestPayloadSkipsNilAndRedacts(t *testing.T) {
	raw, err := hooks.Payload(map[string]any{
		"nil": nil,
		"ok":  true,
		"key": "token=abcdefgh12345678",
	})
	if err != nil {
		t.Fatalf("Payload: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if _, exists := out["nil"]; exists {
		t.Errorf("nil field included: %s", raw)
	}
	if out["ok"] != true {
		t.Errorf("ok = %v", out["ok"])
	}
	if s, _ := out["key"].(string); strings.Contains(s, "abcdefgh12345678") {
		t.Errorf("payload secret not redacted: %s", raw)
	}
}

func TestIdempotencyKey(t *testing.T) {
	if got := hooks.IdempotencyKey("claude-code", event.EventToolStarted, "sess", "", " "); got != "" {
		t.Errorf("empty key = %q, want empty", got)
	}
	got := hooks.IdempotencyKey("claude-code", event.EventToolStarted, "sess", "tool-1")
	if got != "claude-code:tool.started:sess:tool-1" {
		t.Errorf("key = %q", got)
	}
	long := hooks.IdempotencyKey("codex", event.EventPromptSubmitted, strings.Repeat("s", 150), strings.Repeat("v", 150))
	if !strings.HasPrefix(long, "sha256:") || len(long) != len("sha256:")+64 {
		t.Errorf("long key = %q, want sha256 digest", long)
	}
	if long != hooks.IdempotencyKey("codex", event.EventPromptSubmitted, strings.Repeat("s", 150), strings.Repeat("v", 150)) {
		t.Error("hashed key is not deterministic")
	}
}

func TestSnakeCase(t *testing.T) {
	cases := map[string]string{
		"PreToolUse":    "pre_tool_use",
		"FutureHookV2":  "future_hook_v2",
		"some-event v2": "some_event_v2",
		"Notification":  "notification",
	}
	for in, want := range cases {
		if got := hooks.SnakeCase(in); got != want {
			t.Errorf("SnakeCase(%q) = %q, want %q", in, got, want)
		}
	}
}
