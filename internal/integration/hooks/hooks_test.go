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

func TestRedactCamelCaseKeysAndShortAssignments(t *testing.T) {
	input := map[string]any{
		"accessToken":           "tok-secret",
		"clientSecret":          "client-secret",
		"customApiKey":          "api-secret",
		"authorization_header":  "header-secret",
		"aws_secret_access_key": "aws-secret",
		"maxTokens":             "keep-tokens",
		"tokenCount":            42,
		"text": strings.Join([]string{
			"password=abc123",
			`password="my pass phrase"`,
			"client_secret='short secret'",
			"Authorization: Basic dXNlcjpwYXNz",
			"secret=s1",
			"accessToken=at-1",
		}, "; "),
	}
	out, ok := hooks.Redact(input).(map[string]any)
	if !ok {
		t.Fatalf("Redact returned %T", hooks.Redact(input))
	}
	for _, key := range []string{
		"accessToken", "clientSecret", "customApiKey", "authorization_header", "aws_secret_access_key",
	} {
		if out[key] != "[REDACTED]" {
			t.Errorf("%s = %#v, want [REDACTED]", key, out[key])
		}
	}
	if out["maxTokens"] != "keep-tokens" {
		t.Errorf("maxTokens = %#v, want keep-tokens", out["maxTokens"])
	}
	if out["tokenCount"] != 42 {
		t.Errorf("tokenCount = %#v, want 42", out["tokenCount"])
	}
	text, _ := out["text"].(string)
	for _, leaked := range []string{"abc123", "my pass phrase", "short secret", "dXNlcjpwYXNz", "s1", "at-1"} {
		if strings.Contains(text, leaked) {
			t.Errorf("redacted text leaked %q: %q", leaked, text)
		}
	}
	for _, want := range []string{`password=[REDACTED]`, `password="[REDACTED]"`, `client_secret='[REDACTED]'`, "Basic [REDACTED]"} {
		if !strings.Contains(text, want) {
			t.Errorf("redacted text missing %q: %q", want, text)
		}
	}
}

func TestRedactTokenPatterns(t *testing.T) {
	secrets := []string{
		"bearer abcdefghijklmnop123456",
		"sk-abcdefghijklmnop",
		"ghp_abcdefghijklmnopqrstuvwx",
		"github_pat_abcdefghijklmnopqrstuvwx",
		"AKIAABCDEFGHIJKLMNOP",
		"xoxb-1234567890-abcdef",
		"Authorization: Basic dXNlcjpwYXNzd29yZA==",
		"AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	}
	for _, secret := range secrets {
		out, ok := hooks.Redact(map[string]any{"text": "prefix " + secret + " suffix"}).(map[string]any)
		if !ok {
			t.Fatalf("Redact returned %T", out)
		}
		text, _ := out["text"].(string)
		if !strings.Contains(text, "[REDACTED]") {
			t.Errorf("secret pattern %q was not redacted: %q", secret, text)
		}
		if strings.Contains(text, secret) {
			t.Errorf("redacted text still contains %q: %q", secret, text)
		}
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

func TestExplicitTaskID(t *testing.T) {
	cases := []struct {
		name       string
		obj        map[string]any
		opts       hooks.Options
		allowTask  bool
		wantID     string
		wantSource string
	}{
		{"none", map[string]any{}, hooks.Options{}, true, "", ""},
		{"reserved field", map[string]any{"alaya_task_id": " P8R-T1 "}, hooks.Options{}, false, "P8R-T1", hooks.TaskIDSourceInput},
		{"generic task_id allowed", map[string]any{"task_id": "manifest-1"}, hooks.Options{}, true, "manifest-1", hooks.TaskIDSourceInput},
		{"generic task_id disallowed", map[string]any{"task_id": "42"}, hooks.Options{}, false, "", ""},
		{"reserved beats generic", map[string]any{"task_id": "42", "alaya_task_id": "P8R-T1"}, hooks.Options{}, true, "P8R-T1", hooks.TaskIDSourceInput},
		{"option beats input", map[string]any{"alaya_task_id": "input-id", "task_id": "42"}, hooks.Options{TaskID: " option-id "}, true, "option-id", hooks.TaskIDSourceOption},
		{"option only", map[string]any{}, hooks.Options{TaskID: "P8R-T1"}, false, "P8R-T1", hooks.TaskIDSourceOption},
		{"wrong typed ignored", map[string]any{"alaya_task_id": 42, "task_id": true}, hooks.Options{}, true, "", ""},
	}
	for _, tc := range cases {
		id, source := hooks.ExplicitTaskID(tc.obj, tc.opts, tc.allowTask)
		if id != tc.wantID || source != tc.wantSource {
			t.Errorf("%s: ExplicitTaskID = (%q, %q), want (%q, %q)", tc.name, id, source, tc.wantID, tc.wantSource)
		}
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
