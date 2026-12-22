package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/task"
)

func runCLIWithInput(t *testing.T, sandbox string, migrationsFS fs.FS, input string, args ...string) cliResult {
	t.Helper()
	return runCLIWithInputEnv(t, sandbox, nil, migrationsFS, input, args...)
}

func runCLIWithInputEnv(t *testing.T, sandbox string, env map[string]string, migrationsFS fs.FS, input string, args ...string) cliResult {
	t.Helper()
	var out, errOut bytes.Buffer
	opts := Options{
		Out: &out,
		Err: &errOut,
		In:  strings.NewReader(input),
		LookupEnv: func(key string) (string, bool) {
			if env == nil {
				return "", false
			}
			value, ok := env[key]
			return value, ok
		},
		Migrations: migrationsFS,
		UserHomeDir: func() (string, error) {
			return filepath.Join(sandbox, "fake-home"), nil
		},
		UserConfigDir: func() (string, error) {
			return filepath.Join(sandbox, "fake-appdata"), nil
		},
	}
	cmd := NewRootCommand(opts)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return cliResult{stdout: out.String(), stderr: errOut.String(), err: err}
}

func runHookOK(t *testing.T, sandbox, home, provider, input string) {
	t.Helper()
	res := runCLIWithInput(t, sandbox, nil, input, "--home", home, "hook", provider)
	if res.err != nil {
		t.Fatalf("hook %s: %v\nstderr: %s", provider, res.err, res.stderr)
	}
	if res.stdout != "" {
		t.Errorf("hook %s stdout = %q, want empty", provider, res.stdout)
	}
	if res.stderr != "" {
		t.Errorf("hook %s stderr = %q, want empty", provider, res.stderr)
	}
}

func listHookEvents(t *testing.T, sandbox, home, session string) []event.LifecycleEvent {
	t.Helper()
	res := runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--session", session, "--limit", "100", "--json")
	if res.err != nil {
		t.Fatalf("event list: %v\nstderr: %s", res.err, res.stderr)
	}
	return decodeJSON[[]event.LifecycleEvent](t, "event list --json", res.stdout)
}

func listHookTasks(t *testing.T, sandbox, home string) []task.Task {
	t.Helper()
	res := runCLI(t, sandbox, nil, nil, "--home", home, "task", "list", "--limit", "100", "--json")
	if res.err != nil {
		t.Fatalf("task list: %v\nstderr: %s", res.err, res.stderr)
	}
	return decodeJSON[[]task.Task](t, "task list --json", res.stdout)
}

func decodeHookPayload(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode payload %s: %v", raw, err)
	}
	return out
}

func initHookHome(t *testing.T, sandbox string) string {
	t.Helper()
	home := filepath.Join(sandbox, "phase6-home")
	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("init: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	return home
}

func TestHookClaudeCLIFlow(t *testing.T) {
	sandbox := t.TempDir()
	home := initHookHome(t, sandbox)

	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cli","hook_event_name":"SessionStart","cwd":"/repo","source":"startup","model":"claude-sonnet-4-5","transcript_path":"/home/u/t.jsonl"}`)
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cli","hook_event_name":"UserPromptSubmit","prompt_id":"p1","prompt":"Fix the parser"}`)
	preTool := `{"session_id":"sess-cli","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"tu-1","tool_input":{"command":"go test ./..."}}`
	runHookOK(t, sandbox, home, "claude", preTool)
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cli","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"tu-1","tool_response":{"stdout":"ok"}}`)
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cli","hook_event_name":"Stop","prompt_id":"p1","stop_hook_active":false,"last_assistant_message":"Parser fixed."}`)

	// Re-delivering the same tool hook must deduplicate through the stable key.
	runHookOK(t, sandbox, home, "claude", preTool)

	events := listHookEvents(t, sandbox, home, "sess-cli")
	if len(events) != 5 {
		t.Fatalf("events = %d, want 5 (duplicate hook must not add a row)", len(events))
	}
	byType := make(map[string]event.LifecycleEvent, len(events))
	for _, evt := range events {
		byType[string(evt.EventType)] = evt
		if evt.Source.Provider != "claude-code" || evt.Source.Adapter != "claude-hooks" || evt.AgentID != "claude-code" {
			t.Errorf("event envelope = %+v", evt)
		}
		if evt.Reliability != event.ReliabilityObserved || evt.ProtocolVersion != event.ProtocolVersion || evt.ID == "" {
			t.Errorf("event core fields = %+v", evt)
		}
		if len(evt.RawEvent) != 0 {
			t.Errorf("raw_event stored with raw_payloads disabled: %s", evt.RawEvent)
		}
		if evt.Metadata["provider_event"] == "" {
			t.Errorf("provider_event metadata missing: %v", evt.Metadata)
		}
	}
	for _, want := range []string{"session.started", "prompt.submitted", "tool.started", "tool.completed", "task.completed"} {
		if _, ok := byType[want]; !ok {
			t.Errorf("missing event %q in %v", want, byType)
		}
	}
	start := byType["session.started"]
	if start.TaskID != "" {
		t.Errorf("session.started unexpectedly has task %q", start.TaskID)
	}
	startPayload := decodeHookPayload(t, start.Payload)
	if startPayload["source"] != "startup" || startPayload["model"] != "claude-sonnet-4-5" || startPayload["cwd"] != "/repo" {
		t.Errorf("session.started payload = %v", startPayload)
	}
	if _, exists := startPayload["transcript_path"]; exists {
		t.Errorf("transcript_path leaked into payload: %v", startPayload)
	}
	prompt := byType["prompt.submitted"]
	if prompt.TaskID == "" {
		t.Fatal("prompt.submitted did not correlate to a task")
	}
	if p := decodeHookPayload(t, prompt.Payload); p["prompt"] != "Fix the parser" {
		t.Errorf("prompt payload = %v", p)
	}
	toolStart := byType["tool.started"]
	toolDone := byType["tool.completed"]
	if toolStart.TaskID != prompt.TaskID || toolDone.TaskID != prompt.TaskID {
		t.Errorf("tool task ids = %q/%q, want %q", toolStart.TaskID, toolDone.TaskID, prompt.TaskID)
	}
	if p := decodeHookPayload(t, toolStart.Payload); p["tool_name"] != "Bash" || p["tool_input"] != nil {
		t.Errorf("tool.started payload = %v", p)
	}
	if p := decodeHookPayload(t, toolDone.Payload); p["tool_name"] != "Bash" || p["tool_response"] != nil {
		t.Errorf("tool.completed payload = %v", p)
	}
	if toolStart.IdempotencyKey != "claude-code:tool.started:sess-cli:tu-1" {
		t.Errorf("tool.started key = %q", toolStart.IdempotencyKey)
	}
	done := byType["task.completed"]
	if done.TaskID != prompt.TaskID {
		t.Errorf("task.completed task = %q, want %q", done.TaskID, prompt.TaskID)
	}
	if p := decodeHookPayload(t, done.Payload); p["last_assistant_message"] != "Parser fixed." {
		t.Errorf("task.completed payload = %v", p)
	}
}

func TestHookCodexCLIFlow(t *testing.T) {
	sandbox := t.TempDir()
	home := initHookHome(t, sandbox)

	runHookOK(t, sandbox, home, "codex", `{"session_id":"sess-codex","hook_event_name":"SessionStart","cwd":"/work","model":"gpt-5-codex","permission_mode":"default","source":"startup"}`)
	runHookOK(t, sandbox, home, "codex", `{"session_id":"sess-codex","hook_event_name":"UserPromptSubmit","turn_id":"turn-1","prompt":"Refactor parser"}`)
	preTool := `{"session_id":"sess-codex","hook_event_name":"PreToolUse","turn_id":"turn-1","tool_name":"Bash","tool_use_id":"call-1","tool_input":{"command":"go build ./..."}}`
	runHookOK(t, sandbox, home, "codex", preTool)
	runHookOK(t, sandbox, home, "codex", `{"session_id":"sess-codex","hook_event_name":"Stop","turn_id":"turn-1","stop_hook_active":false,"last_assistant_message":"Refactor done."}`)
	runHookOK(t, sandbox, home, "codex", `{"session_id":"sess-codex","hook_event_name":"UserPromptSubmit","turn_id":"turn-2","prompt":"Second task"}`)
	runHookOK(t, sandbox, home, "codex", `{"session_id":"sess-codex","hook_event_name":"Interrupt","turn_id":"turn-2","permission_mode":"plan"}`)

	runHookOK(t, sandbox, home, "codex", preTool)

	events := listHookEvents(t, sandbox, home, "sess-codex")
	if len(events) != 6 {
		t.Fatalf("events = %d, want 6", len(events))
	}
	var prompts, interrupts []event.LifecycleEvent
	byType := make(map[string]event.LifecycleEvent)
	for _, evt := range events {
		if evt.Source.Provider != "codex" || evt.Source.Adapter != "codex-hooks" || evt.AgentID != "codex" || evt.Reliability != event.ReliabilityObserved {
			t.Errorf("event envelope = %+v", evt)
		}
		if len(evt.RawEvent) != 0 {
			t.Errorf("raw_event stored with raw_payloads disabled: %s", evt.RawEvent)
		}
		byType[string(evt.EventType)] = evt
		if evt.EventType == event.EventPromptSubmitted {
			prompts = append(prompts, evt)
		}
		if evt.EventType == event.EventTaskAborted {
			interrupts = append(interrupts, evt)
		}
	}
	for _, want := range []string{"session.started", "tool.started", "task.completed", "task.aborted"} {
		if _, ok := byType[want]; !ok {
			t.Errorf("missing event %q in %v", want, byType)
		}
	}
	if len(prompts) != 2 || len(interrupts) != 1 {
		t.Fatalf("prompts=%d interrupts=%d, want 2/1", len(prompts), len(interrupts))
	}
	startPayload := decodeHookPayload(t, byType["session.started"].Payload)
	if startPayload["model"] != "gpt-5-codex" || startPayload["permission_mode"] != "default" || startPayload["source"] != "startup" {
		t.Errorf("session.started payload = %v", startPayload)
	}
	for _, p := range prompts {
		payload := decodeHookPayload(t, p.Payload)
		if payload["turn_id"] == "" || payload["prompt"] == "" {
			t.Errorf("prompt payload = %v", payload)
		}
		if p.TaskID == "" {
			t.Errorf("prompt event without task: %+v", p)
		}
	}
	var turn1Task, turn2Task string
	for _, p := range prompts {
		if decodeHookPayload(t, p.Payload)["turn_id"] == "turn-1" {
			turn1Task = p.TaskID
		} else {
			turn2Task = p.TaskID
		}
	}
	if turn1Task == "" || turn2Task == "" || turn1Task == turn2Task {
		t.Errorf("task correlation = %q / %q, want distinct non-empty tasks", turn1Task, turn2Task)
	}
	if byType["tool.started"].TaskID != turn1Task || byType["task.completed"].TaskID != turn1Task {
		t.Errorf("turn-1 correlation mismatch: tool=%q completed=%q want %q", byType["tool.started"].TaskID, byType["task.completed"].TaskID, turn1Task)
	}
	if interrupts[0].TaskID != turn2Task {
		t.Errorf("interrupt task = %q, want %q", interrupts[0].TaskID, turn2Task)
	}
	if p := decodeHookPayload(t, byType["tool.started"].Payload); p["tool_name"] != "Bash" || p["turn_id"] != "turn-1" || p["tool_input"] != nil {
		t.Errorf("tool.started payload = %v", p)
	}
	if byType["tool.started"].IdempotencyKey != "codex:tool.started:sess-codex:call-1" {
		t.Errorf("tool key = %q", byType["tool.started"].IdempotencyKey)
	}
}

func rewriteHookConfig(t *testing.T, home, old, new string) {
	t.Helper()
	path := filepath.Join(home, "config.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, old) {
		t.Fatalf("config does not contain %q:\n%s", old, text)
	}
	updated := strings.Replace(text, old, new, 1)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestHookCLICaptureFlagsAndRedaction(t *testing.T) {
	sandbox := t.TempDir()
	home := initHookHome(t, sandbox)

	// Defaults: tool_details=false, raw_payloads=false.
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cap","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"cap-1","tool_input":{"command":"curl -H 'Authorization: Bearer abcdefghijklmnop123456' https://user:pass12345@example.com/x","api_key":"plain-secret-value"},"transcript_path":"/home/u/t.jsonl"}`)
	events := listHookEvents(t, sandbox, home, "sess-cap")
	if len(events) != 1 {
		t.Fatalf("events = %d, want 1", len(events))
	}
	payload := decodeHookPayload(t, events[0].Payload)
	if _, exists := payload["tool_input"]; exists {
		t.Errorf("tool_input captured with tool_details disabled: %v", payload)
	}
	if len(events[0].RawEvent) != 0 {
		t.Errorf("raw_event stored with raw_payloads disabled: %s", events[0].RawEvent)
	}

	// Enable tool details and raw payloads.
	rewriteHookConfig(t, home, "tool_details: false", "tool_details: true")
	rewriteHookConfig(t, home, "raw_payloads: false", "raw_payloads: true")
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cap","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"cap-2","tool_input":{"command":"curl -H 'Authorization: Bearer abcdefghijklmnop123456' https://user:pass12345@example.com/x","api_key":"plain-secret-value"},"transcript_path":"/home/u/t.jsonl"}`)

	events = listHookEvents(t, sandbox, home, "sess-cap")
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	var second event.LifecycleEvent
	for _, evt := range events {
		if evt.IdempotencyKey == "claude-code:tool.started:sess-cap:cap-2" {
			second = evt
		}
	}
	if second.ID == "" {
		t.Fatalf("cap-2 event not found in %+v", events)
	}
	payload = decodeHookPayload(t, second.Payload)
	if _, exists := payload["transcript_path"]; exists {
		t.Errorf("transcript_path leaked into payload: %v", payload)
	}
	tool, ok := payload["tool_input"].(map[string]any)
	if !ok {
		t.Fatalf("tool_input = %#v", payload["tool_input"])
	}
	if tool["api_key"] != "[REDACTED]" {
		t.Errorf("payload api_key = %v", tool["api_key"])
	}
	command, _ := tool["command"].(string)
	if strings.Contains(command, "abcdefghijklmnop123456") || strings.Contains(command, "pass12345") {
		t.Errorf("payload command not redacted: %q", command)
	}
	if !strings.Contains(command, "Bearer [REDACTED]") || !strings.Contains(command, "user:[REDACTED]@") {
		t.Errorf("payload redaction markers missing: %q", command)
	}
	if len(second.RawEvent) == 0 {
		t.Fatal("raw_event missing with raw_payloads enabled")
	}
	var raw map[string]any
	if err := json.Unmarshal(second.RawEvent, &raw); err != nil {
		t.Fatalf("decode raw_event: %v", err)
	}
	if raw["transcript_path"] != "/home/u/t.jsonl" {
		t.Errorf("raw_event transcript_path = %v", raw["transcript_path"])
	}
	rawTool, _ := raw["tool_input"].(map[string]any)
	if rawTool["api_key"] != "[REDACTED]" {
		t.Errorf("raw_event api_key = %v", rawTool["api_key"])
	}
	if rawCommand, _ := rawTool["command"].(string); strings.Contains(rawCommand, "abcdefghijklmnop123456") {
		t.Errorf("raw_event command not redacted: %q", rawCommand)
	}

	// capture.events=false skips ingestion silently and must not touch the
	// database: even with the database files removed the hook succeeds
	// silently and does not recreate them.
	rewriteHookConfig(t, home, "events: true", "events: false")
	runHookOK(t, sandbox, home, "claude", `{"session_id":"sess-cap","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"cap-3","tool_input":{"command":"echo skipped"}}`)
	if got := len(listHookEvents(t, sandbox, home, "sess-cap")); got != 2 {
		t.Errorf("events after capture.events=false = %d, want 2", got)
	}
	for _, name := range []string{"alaya.db", "alaya.db-wal", "alaya.db-shm"} {
		if err := os.Remove(filepath.Join(home, name)); err != nil && !os.IsNotExist(err) {
			t.Fatalf("remove %s: %v", name, err)
		}
	}
	res := runCLIWithInput(t, sandbox, nil, `{"session_id":"sess-cap","hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"cap-4","tool_input":{"command":"echo skipped"}}`, "--home", home, "hook", "claude", "--strict")
	if res.err != nil || res.stdout != "" || res.stderr != "" {
		t.Errorf("events=false without database = %+v, want silent success", res)
	}
	if _, err := os.Stat(filepath.Join(home, "alaya.db")); !os.IsNotExist(err) {
		t.Errorf("events=false touched database: stat err = %v", err)
	}
}

func TestHookCLIFailOpenAndStrict(t *testing.T) {
	sandbox := t.TempDir()
	uninitHome := filepath.Join(sandbox, "uninitialized")
	validInput := `{"session_id":"sess-x","hook_event_name":"SessionStart","source":"startup"}`

	res := runCLIWithInput(t, sandbox, nil, validInput, "--home", uninitHome, "hook", "claude")
	if res.err != nil || res.stdout != "" || !strings.Contains(res.stderr, "not initialized") {
		t.Errorf("uninitialized fail-open = %+v, want nil error, empty stdout, stderr hint", res)
	}
	strictRes := runCLIWithInput(t, sandbox, nil, validInput, "--home", uninitHome, "hook", "claude", "--strict")
	if strictRes.err == nil || !strings.Contains(strictRes.err.Error(), "not initialized") || strictRes.stdout != "" {
		t.Errorf("uninitialized strict = %+v", strictRes)
	}

	home := initHookHome(t, sandbox)
	badRes := runCLIWithInput(t, sandbox, nil, "{", "--home", home, "hook", "claude")
	if badRes.err != nil || badRes.stdout != "" || !strings.Contains(badRes.stderr, "alaya hook claude:") {
		t.Errorf("malformed fail-open = %+v", badRes)
	}
	badStrict := runCLIWithInput(t, sandbox, nil, "{", "--home", home, "hook", "claude", "--strict")
	if badStrict.err == nil || !strings.Contains(badStrict.err.Error(), "not valid JSON") || badStrict.stdout != "" {
		t.Errorf("malformed strict = %+v", badStrict)
	}
	emptyStrict := runCLIWithInput(t, sandbox, nil, "   ", "--home", home, "hook", "codex", "--strict")
	if emptyStrict.err == nil || !strings.Contains(emptyStrict.err.Error(), "empty") {
		t.Errorf("empty strict = %+v", emptyStrict)
	}
	missingSession := runCLIWithInput(t, sandbox, nil, `{"hook_event_name":"Stop"}`, "--home", home, "hook", "codex", "--strict")
	if missingSession.err == nil || !strings.Contains(missingSession.err.Error(), "session_id is required") {
		t.Errorf("missing session strict = %+v", missingSession)
	}
	if events := listHookEvents(t, sandbox, home, "sess-x"); len(events) != 0 {
		t.Errorf("malformed runs stored events: %+v", events)
	}

	// Pending migration: fail open unless strict.
	pendingFS := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	pendingRes := runCLIWithInput(t, sandbox, pendingFS, validInput, "--home", home, "hook", "claude")
	if pendingRes.err != nil || pendingRes.stdout != "" || !strings.Contains(pendingRes.stderr, "pending migration") {
		t.Errorf("pending migration fail-open = %+v", pendingRes)
	}
	pendingStrict := runCLIWithInput(t, sandbox, pendingFS, validInput, "--home", home, "hook", "claude", "--strict")
	if pendingStrict.err == nil || !strings.Contains(pendingStrict.err.Error(), "pending migration") {
		t.Errorf("pending migration strict = %+v", pendingStrict)
	}
	if events := listHookEvents(t, sandbox, home, "sess-x"); len(events) != 0 {
		t.Errorf("pending migration stored events: %+v", events)
	}
}

func TestReadHookInputBoundary(t *testing.T) {
	exact := bytes.Repeat([]byte("a"), hookMaxInputBytes)
	data, err := readHookInput(bytes.NewReader(exact), hookMaxInputBytes)
	if err != nil || len(data) != hookMaxInputBytes {
		t.Fatalf("exact limit = len %d, err %v; want %d bytes", len(data), err, hookMaxInputBytes)
	}
	over := bytes.Repeat([]byte("a"), hookMaxInputBytes+1)
	if _, err := readHookInput(bytes.NewReader(over), hookMaxInputBytes); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("over limit error = %v, want exceeds", err)
	}
	if _, err := readHookInput(strings.NewReader("  \n\t"), hookMaxInputBytes); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Errorf("empty error = %v, want empty", err)
	}
}

func TestHookCLIHelpAndSkill(t *testing.T) {
	sandbox := t.TempDir()
	home := initHookHome(t, sandbox)

	rootHelp := runCLI(t, sandbox, nil, nil, "--home", home, "--help")
	if rootHelp.err != nil {
		t.Fatalf("root help: %v", rootHelp.err)
	}
	for _, want := range []string{"hook", "hook events", "Phase 6"} {
		requireContains(t, "root help", rootHelp.stdout, want)
	}
	hookHelp := runCLI(t, sandbox, nil, nil, "--home", home, "hook", "--help")
	if hookHelp.err != nil {
		t.Fatalf("hook help: %v", hookHelp.err)
	}
	for _, want := range []string{"claude", "codex", "fail-open", "stdin"} {
		requireContains(t, "hook help", hookHelp.stdout, want)
	}
	claudeHelp := runCLI(t, sandbox, nil, nil, "--home", home, "hook", "claude", "--help")
	if claudeHelp.err != nil {
		t.Fatalf("hook claude help: %v", claudeHelp.err)
	}
	for _, want := range []string{"--strict", "--task-id", "Claude Code", "stdin"} {
		requireContains(t, "hook claude help", claudeHelp.stdout, want)
	}

	skillPath := filepath.Join("..", "..", "skills", "alaya", "SKILL.md")
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill %s: %v", skillPath, err)
	}
	text := string(skill)
	for _, want := range []string{
		"name: alaya",
		"SOUL.md",
		"not a substitute for Runtime Governance",
		"alaya_get_context",
		"task_id",
		"task_description",
		"alaya_submit_experience",
		"summary",
		"alaya_propose_learning",
		"proposals",
		"pending",
		"secrets",
		"observed facts",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("skills/alaya/SKILL.md missing %q", want)
		}
	}

	soulPath := filepath.Join("..", "..", "skills", "alaya", "SOUL.md")
	soul, err := os.ReadFile(soulPath)
	if err != nil {
		t.Fatalf("read soul %s: %v", soulPath, err)
	}
	for _, want := range []string{
		"A Thoughtful Cognitive Companion",
		"Intellectual Honesty",
		"Cognitive Boundaries",
		"Governance Boundaries",
		"Never bypass Runtime validation.",
	} {
		if !strings.Contains(string(soul), want) {
			t.Errorf("skills/alaya/SOUL.md missing %q", want)
		}
	}
}

func TestHookExplicitTaskIDAssociation(t *testing.T) {
	sandbox := t.TempDir()
	home := initHookHome(t, sandbox)

	// --task-id applies to every hook event and creates the explicit task row.
	res := runCLIWithInput(t, sandbox, nil,
		`{"session_id":"sess-flag","hook_event_name":"UserPromptSubmit","prompt":"Flag task"}`,
		"--home", home, "hook", "claude", "--task-id", "P8R-HOOK-FLAG")
	if res.err != nil || res.stdout != "" || res.stderr != "" {
		t.Fatalf("hook --task-id = %+v", res)
	}
	events := listHookEvents(t, sandbox, home, "sess-flag")
	if len(events) != 1 || events[0].TaskID != "P8R-HOOK-FLAG" ||
		events[0].Metadata["alaya.task.id_source"] != "hook_option" {
		t.Fatalf("flag hook events = %+v", events)
	}

	// The reserved alaya_task_id input field provides the same association.
	res = runCLIWithInput(t, sandbox, nil,
		`{"session_id":"sess-input","hook_event_name":"UserPromptSubmit","prompt":"Input task","task_id":"ignored","alaya_task_id":"P8R-HOOK-INPUT"}`,
		"--home", home, "hook", "claude")
	if res.err != nil || res.stdout != "" || res.stderr != "" {
		t.Fatalf("hook alaya_task_id = %+v", res)
	}
	events = listHookEvents(t, sandbox, home, "sess-input")
	if len(events) != 1 || events[0].TaskID != "P8R-HOOK-INPUT" ||
		events[0].Metadata["alaya.task.id_source"] != "hook_input" {
		t.Fatalf("input hook events = %+v", events)
	}

	// ALAYA_TASK_ID applies when the flag is absent.
	res = runCLIWithInputEnv(t, sandbox, map[string]string{"ALAYA_TASK_ID": "P8R-HOOK-ENV"}, nil,
		`{"session_id":"sess-env","hook_event_name":"UserPromptSubmit","turn_id":"turn-env","prompt":"Env task"}`,
		"--home", home, "hook", "codex")
	if res.err != nil || res.stdout != "" || res.stderr != "" {
		t.Fatalf("hook ALAYA_TASK_ID = %+v", res)
	}
	events = listHookEvents(t, sandbox, home, "sess-env")
	if len(events) != 1 || events[0].TaskID != "P8R-HOOK-ENV" ||
		events[0].Metadata["alaya.task.id_source"] != "hook_option" {
		t.Fatalf("env hook events = %+v", events)
	}

	tasks := listHookTasks(t, sandbox, home)
	byID := make(map[string]task.Task, len(tasks))
	for _, item := range tasks {
		byID[item.ID] = item
	}
	for _, wantID := range []string{"P8R-HOOK-FLAG", "P8R-HOOK-INPUT", "P8R-HOOK-ENV"} {
		item, ok := byID[wantID]
		if !ok {
			t.Fatalf("explicit task %q missing from %+v", wantID, tasks)
		}
		if item.Metadata["alaya.task.origin"] != "explicit" {
			t.Errorf("task %q origin metadata = %v", wantID, item.Metadata)
		}
	}
}
