package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
	"gopkg.in/yaml.v3"
)

func decodeJSON[T any](t *testing.T, label, text string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%s is not valid JSON: %v\n%s", label, err, text)
	}
	return v
}

func testLoadConfig(t *testing.T, sandbox, home string) *config.Loaded {
	t.Helper()
	loaded, err := config.Load(config.LoadOptions{
		Home:          home,
		LookupEnv:     func(string) (string, bool) { return "", false },
		UserHomeDir:   func() (string, error) { return filepath.Join(sandbox, "fake-home"), nil },
		UserConfigDir: func() (string, error) { return filepath.Join(sandbox, "fake-appdata"), nil },
	})
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	return loaded
}

func ingestForTest(t *testing.T, sandbox, home string, events ...event.LifecycleEvent) []lifecycle.IngestResult {
	t.Helper()
	ctx := context.Background()
	loaded := testLoadConfig(t, sandbox, home)
	rt := app.New(loaded, nil)
	if err := rt.OpenDatabase(ctx, false); err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() {
		if err := rt.Close(); err != nil {
			t.Fatalf("close runtime: %v", err)
		}
	}()
	ingest, err := rt.EventIngestion()
	if err != nil {
		t.Fatalf("event ingestion: %v", err)
	}
	results := make([]lifecycle.IngestResult, 0, len(events))
	for _, evt := range events {
		res, err := ingest.Ingest(ctx, evt)
		if err != nil {
			t.Fatalf("ingest %s: %v", evt.EventType, err)
		}
		results = append(results, res)
	}
	return results
}

type seededLifecycle struct {
	completedTaskID string
	promptEventID   string
}

// seedLifecycleEvents creates a small, deterministic lifecycle history:
//
//	agent-1 (claude-code): session-1 -> task T1 -> prompt -> completed,
//	                       plus explicit task "task-explicit" (correlation corr-cli)
//	agent-2 (codex):       session-2 -> new inferred task
func seedLifecycleEvents(t *testing.T, sandbox, home string) seededLifecycle {
	t.Helper()
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	src := event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"}
	events := []event.LifecycleEvent{
		{
			Source: src, AgentID: "agent-1", SessionID: "session-1",
			EventType: event.EventSessionStarted, OccurredAt: base,
			Payload: json.RawMessage(`{}`),
		},
		{
			Source: src, AgentID: "agent-1", SessionID: "session-1",
			EventType: event.EventTaskStarted, OccurredAt: base.Add(time.Minute),
			Payload: json.RawMessage(`{"title":"Investigate issue","description":"desc","goal":"goal"}`),
		},
		{
			Source: src, AgentID: "agent-1", SessionID: "session-1",
			EventType: event.EventPromptSubmitted, OccurredAt: base.Add(2 * time.Minute),
			Payload: json.RawMessage(`{"prompt":"hello"}`),
		},
		{
			Source: src, AgentID: "agent-1", SessionID: "session-1",
			EventType: event.EventTaskCompleted, OccurredAt: base.Add(3 * time.Minute),
			Payload: json.RawMessage(`{}`),
		},
		{
			Source: src, AgentID: "agent-1", SessionID: "session-1",
			TaskID: "task-explicit", CorrelationID: "corr-cli",
			EventType: event.EventTaskStarted, OccurredAt: base.Add(4 * time.Minute),
			Payload:     json.RawMessage(`{"title":"Explicit task"}`),
			Reliability: event.ReliabilityAuthoritative,
		},
		{
			Source:  event.EventSource{Provider: "codex", Adapter: "codex-jsonl"},
			AgentID: "agent-2", SessionID: "session-2",
			EventType: event.EventTaskStarted, OccurredAt: base.Add(5 * time.Minute),
			Payload:     json.RawMessage(`{"title":"Codex task"}`),
			Reliability: event.ReliabilityInferred,
		},
	}
	results := ingestForTest(t, sandbox, home, events...)
	return seededLifecycle{
		completedTaskID: results[1].Event.TaskID,
		promptEventID:   results[2].Event.ID,
	}
}

func TestConcurrentInitCreatesConfigOnce(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "concurrent home")

	const workers = 6
	results := make([]cliResult, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx] = runCLI(t, sandbox, nil, nil, "--home", home, "init")
		}(i)
	}
	close(start)
	wg.Wait()

	created, unchanged := 0, 0
	instanceIDs := map[string]bool{}
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("worker %d init: %v\nstdout: %s\nstderr: %s", i, res.err, res.stdout, res.stderr)
		}
		requireContains(t, "concurrent init stdout", res.stdout, "ALAYA initialized")
		requireContains(t, "concurrent init stdout", res.stdout, "version 4")
		if strings.Contains(res.stdout, "(created)") {
			created++
		}
		if strings.Contains(res.stdout, "(existing, unchanged)") {
			unchanged++
		}
		instanceIDs[instanceIDFromOutput(t, res.stdout)] = true
	}
	if created != 1 {
		t.Errorf("config marked created %d times, want exactly 1", created)
	}
	if unchanged != workers-1 {
		t.Errorf("config marked unchanged %d times, want %d", unchanged, workers-1)
	}
	if len(instanceIDs) != 1 {
		t.Errorf("instance ids = %v, want exactly one shared id", instanceIDs)
	}

	// The config file is complete, valid YAML with the new raw_payloads default.
	cfgPath := filepath.Join(home, "config.yaml")
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var parsed config.Config
	if err := yaml.Unmarshal(cfgBytes, &parsed); err != nil {
		t.Fatalf("config.yaml is not valid YAML: %v\n%s", err, cfgBytes)
	}
	if parsed.Version != config.CurrentVersion {
		t.Errorf("config version = %d", parsed.Version)
	}
	if parsed.Capture.RawPayloads {
		t.Error("config.yaml raw_payloads = true, want false")
	}
	requireContains(t, "config.yaml", string(cfgBytes), "raw_payloads: false")
	requireContains(t, "config.yaml", string(cfgBytes), "path: alaya.db")

	// No temporary config files were left behind by concurrent creation.
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("read home: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".config-") {
			t.Errorf("temporary config file left behind: %s", entry.Name())
		}
	}

	// A later init keeps the same config bytes and succeeds.
	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("sequential init: %v\n%s", res.err, res.stderr)
	}
	requireContains(t, "sequential init stdout", res.stdout, "existing, unchanged")
	requireContains(t, "sequential init stdout", res.stdout, "version 4 (up to date)")
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config again: %v", err)
	}
	if string(after) != string(cfgBytes) {
		t.Error("sequential init changed config.yaml")
	}

	// Doctor confirms the concurrently initialized database is healthy.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "doctor")
	if res.err != nil {
		t.Fatalf("doctor: %v\n%s", res.err, res.stdout)
	}
	requireContains(t, "doctor stdout", res.stdout, "0 failed")
	requireContains(t, "doctor stdout", res.stdout, "schema version 4, up to date")
}

func TestInspectionCommands(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "inspect")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seed := seedLifecycleEvents(t, sandbox, home)

	// --- agent list ---
	res := runCLI(t, sandbox, nil, nil, "--home", home, "agent", "list")
	if res.err != nil {
		t.Fatalf("agent list: %v\nstderr: %s", res.err, res.stderr)
	}
	for _, want := range []string{"ID", "PROVIDER", "agent-1", "claude-code", "agent-2", "codex"} {
		requireContains(t, "agent list stdout", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "agent", "list", "--json")
	if res.err != nil {
		t.Fatalf("agent list --json: %v", res.err)
	}
	agents := decodeJSON[[]agent.Agent](t, "agent list --json", res.stdout)
	if len(agents) != 2 || agents[0].ID != "agent-1" || agents[0].Provider != "claude-code" || agents[1].ID != "agent-2" {
		t.Errorf("agents = %+v", agents)
	}

	// --- session list ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "session", "list")
	if res.err != nil {
		t.Fatalf("session list: %v\nstderr: %s", res.err, res.stderr)
	}
	for _, want := range []string{"ID", "AGENT", "STATUS", "STARTED_AT", "ENDED_AT", "session-1", "session-2", "active"} {
		requireContains(t, "session list stdout", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "session", "list", "--agent", "agent-2")
	if res.err != nil {
		t.Fatalf("session list filter: %v", res.err)
	}
	requireContains(t, "session list filter stdout", res.stdout, "session-2")
	if strings.Contains(res.stdout, "session-1") {
		t.Errorf("session list --agent agent-2 included session-1:\n%s", res.stdout)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "session", "list", "--json")
	if res.err != nil {
		t.Fatalf("session list --json: %v", res.err)
	}
	sessions := decodeJSON[[]session.Session](t, "session list --json", res.stdout)
	if len(sessions) != 2 || sessions[0].Status != "active" {
		t.Errorf("sessions = %+v", sessions)
	}

	// --- task list ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "task", "list")
	if res.err != nil {
		t.Fatalf("task list: %v\nstderr: %s", res.err, res.stderr)
	}
	for _, want := range []string{"ID", "TITLE", "STATUS", "STARTED_AT", "COMPLETED_AT", "Investigate issue", "completed", "Explicit task", "Codex task", seed.completedTaskID} {
		requireContains(t, "task list stdout", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "task", "list", "--status", "completed", "--json")
	if res.err != nil {
		t.Fatalf("task list filter: %v", res.err)
	}
	completedTasks := decodeJSON[[]task.Task](t, "task list filter --json", res.stdout)
	if len(completedTasks) != 1 || completedTasks[0].ID != seed.completedTaskID || completedTasks[0].Title != "Investigate issue" || completedTasks[0].Status != task.StatusCompleted {
		t.Errorf("completed tasks = %+v", completedTasks)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "task", "list", "--agent", "agent-2", "--json")
	if res.err != nil {
		t.Fatalf("task list agent filter: %v", res.err)
	}
	agentTwoTasks := decodeJSON[[]task.Task](t, "task list agent filter --json", res.stdout)
	if len(agentTwoTasks) != 1 || agentTwoTasks[0].Title != "Codex task" || agentTwoTasks[0].AgentID != "agent-2" {
		t.Errorf("agent-2 tasks = %+v", agentTwoTasks)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "task", "list", "--status", "bogus")
	if res.err == nil {
		t.Fatal("task list accepted an invalid status")
	}
	requireContains(t, "task list invalid status", res.err.Error(), "unsupported task status")

	// --- event list ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list")
	if res.err != nil {
		t.Fatalf("event list: %v\nstderr: %s", res.err, res.stderr)
	}
	for _, want := range []string{"TYPE", "RELIABILITY", "session.started", "task.completed", "prompt.submitted", "inferred", "authoritative"} {
		requireContains(t, "event list stdout", res.stdout, want)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--type", "prompt.submitted", "--json")
	if res.err != nil {
		t.Fatalf("event list type filter: %v", res.err)
	}
	prompts := decodeJSON[[]event.LifecycleEvent](t, "event list type filter --json", res.stdout)
	if len(prompts) != 1 || prompts[0].ID != seed.promptEventID || prompts[0].EventType != event.EventPromptSubmitted {
		t.Errorf("prompt events = %+v", prompts)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--task", seed.completedTaskID, "--json")
	if res.err != nil {
		t.Fatalf("event list task filter: %v", res.err)
	}
	taskEvents := decodeJSON[[]event.LifecycleEvent](t, "event list task filter --json", res.stdout)
	if len(taskEvents) != 3 {
		t.Errorf("task events = %d, want 3", len(taskEvents))
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--session", "session-2", "--json")
	if res.err != nil {
		t.Fatalf("event list session filter: %v", res.err)
	}
	sessionTwoEvents := decodeJSON[[]event.LifecycleEvent](t, "event list session filter --json", res.stdout)
	if len(sessionTwoEvents) != 1 || sessionTwoEvents[0].AgentID != "agent-2" {
		t.Errorf("session-2 events = %+v", sessionTwoEvents)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--agent", "agent-2", "--json")
	if res.err != nil {
		t.Fatalf("event list agent filter: %v", res.err)
	}
	agentTwoEvents := decodeJSON[[]event.LifecycleEvent](t, "event list agent filter --json", res.stdout)
	if len(agentTwoEvents) != 1 || agentTwoEvents[0].EventType != event.EventTaskStarted {
		t.Errorf("agent-2 events = %+v", agentTwoEvents)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--correlation", "corr-cli", "--json")
	if res.err != nil {
		t.Fatalf("event list correlation filter: %v", res.err)
	}
	corrEvents := decodeJSON[[]event.LifecycleEvent](t, "event list correlation filter --json", res.stdout)
	if len(corrEvents) != 1 || corrEvents[0].TaskID != "task-explicit" {
		t.Errorf("correlation events = %+v", corrEvents)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--limit", "2", "--json")
	if res.err != nil {
		t.Fatalf("event list limit: %v", res.err)
	}
	limited := decodeJSON[[]event.LifecycleEvent](t, "event list limit --json", res.stdout)
	if len(limited) != 2 {
		t.Errorf("limited events = %d, want 2", len(limited))
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--json")
	if res.err != nil {
		t.Fatalf("event list all: %v", res.err)
	}
	allEvents := decodeJSON[[]event.LifecycleEvent](t, "event list all --json", res.stdout)
	if len(allEvents) != 6 {
		t.Fatalf("all events = %d, want 6", len(allEvents))
	}
	if allEvents[0].AgentID != "agent-2" || allEvents[len(allEvents)-1].EventType != event.EventSessionStarted {
		t.Errorf("event ordering unexpected: first=%+v last=%+v", allEvents[0], allEvents[len(allEvents)-1])
	}
	if allEvents[0].Reliability != event.ReliabilityInferred || allEvents[0].Metadata[lifecycle.MetaCorrelationBasis] != string(lifecycle.BasisNewTask) {
		t.Errorf("event reliability/metadata not preserved: %+v", allEvents[0])
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--type", "no.such.type")
	if res.err != nil {
		t.Fatalf("event list empty: %v", res.err)
	}
	requireContains(t, "event list empty stdout", res.stdout, "No events found.")
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--type", "no.such.type", "--json")
	if res.err != nil {
		t.Fatalf("event list empty json: %v", res.err)
	}
	if strings.TrimSpace(res.stdout) != "[]" {
		t.Errorf("empty JSON output = %q, want []", res.stdout)
	}
}

func TestRawPayloadCaptureFollowsConfig(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "raw-policy")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}

	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	src := event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"}

	// Default raw_payloads is false: the raw provider event is not persisted.
	ingestForTest(t, sandbox, home, event.LifecycleEvent{
		Source: src, AgentID: "agent-1", SessionID: "session-1",
		EventType: event.EventPromptSubmitted, OccurredAt: base,
		Payload:  json.RawMessage(`{"prompt":"captured?"}`),
		RawEvent: json.RawMessage(`{"provider":"raw-1","secret":"s1"}`),
	})
	res := runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--json")
	if res.err != nil {
		t.Fatalf("event list --json: %v", res.err)
	}
	events := decodeJSON[[]event.LifecycleEvent](t, "event list --json", res.stdout)
	if len(events) != 1 || len(events[0].RawEvent) != 0 {
		t.Fatalf("events with raw_payloads=false = %+v", events)
	}
	var payload struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil || payload.Prompt != "captured?" {
		t.Errorf("normalized payload = %s, err = %v", events[0].Payload, err)
	}

	// Explicitly enabling capture.raw_payloads retains raw provider events.
	cfgPath := filepath.Join(home, "config.yaml")
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	updated := strings.Replace(string(cfgBytes), "raw_payloads: false", "raw_payloads: true", 1)
	if updated == string(cfgBytes) {
		t.Fatalf("config.yaml did not contain raw_payloads: false\n%s", cfgBytes)
	}
	if err := os.WriteFile(cfgPath, []byte(updated), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	ingestForTest(t, sandbox, home, event.LifecycleEvent{
		Source: src, AgentID: "agent-1", SessionID: "session-1",
		EventType: event.EventPromptSubmitted, OccurredAt: base.Add(time.Minute),
		Payload:  json.RawMessage(`{"prompt":"captured!"}`),
		RawEvent: json.RawMessage(`{"provider":"raw-2","secret":"s2"}`),
	})
	res = runCLI(t, sandbox, nil, nil, "--home", home, "event", "list", "--json")
	if res.err != nil {
		t.Fatalf("event list --json after enabling: %v", res.err)
	}
	events = decodeJSON[[]event.LifecycleEvent](t, "event list --json after enabling", res.stdout)
	if len(events) != 2 {
		t.Fatalf("events = %d, want 2", len(events))
	}
	var raw struct {
		Provider string `json:"provider"`
		Secret   string `json:"secret"`
	}
	if err := json.Unmarshal(events[0].RawEvent, &raw); err != nil || raw.Provider != "raw-2" || raw.Secret != "s2" {
		t.Errorf("newest raw event = %s, err = %v", events[0].RawEvent, err)
	}
	if len(events[1].RawEvent) != 0 {
		t.Errorf("older event raw event = %s, want none", events[1].RawEvent)
	}
}

func TestInspectionCommandsRequireInitAndCurrentSchema(t *testing.T) {
	sandbox := t.TempDir()
	freshHome := filepath.Join(sandbox, "fresh")
	res := runCLI(t, sandbox, nil, nil, "--home", freshHome, "agent", "list")
	if res.err == nil {
		t.Fatal("agent list before init should fail")
	}
	requireContains(t, "uninitialized error", res.err.Error(), "not initialized")
	requireContains(t, "uninitialized error", res.err.Error(), "alaya init")
	mustNotExist(t, filepath.Join(freshHome, "alaya.db"))

	// Pending migration blocks inspection and backup creation with a clear hint.
	home := filepath.Join(sandbox, "pending")
	if initRes := runCLI(t, sandbox, nil, nil, "--home", home, "init"); initRes.err != nil {
		t.Fatalf("init: %v", initRes.err)
	}
	pendingFS := overlayFS(t, map[string]string{
		"0005_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	for _, args := range [][]string{
		{"--home", home, "task", "list"},
		{"--home", home, "event", "list"},
		{"--home", home, "backup", "create"},
	} {
		res = runCLI(t, sandbox, nil, pendingFS, args...)
		if res.err == nil {
			t.Fatalf("%v should fail with pending migrations", args)
		}
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "pending migration")
		requireContains(t, "pending error "+strings.Join(args, " "), res.err.Error(), "alaya init")
	}
}

func TestBackupAndRestoreCLI(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "backup-home")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	seed := seedLifecycleEvents(t, sandbox, home)

	// --- backup create ---
	res := runCLI(t, sandbox, nil, nil, "--home", home, "backup", "create")
	if res.err != nil {
		t.Fatalf("backup create: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	for _, want := range []string{"Backup created", "schema version: 4 (up to date)", "integrity:      ok", filepath.Join(home, "backups")} {
		requireContains(t, "backup create stdout", res.stdout, want)
	}
	backupPath := ""
	for _, line := range strings.Split(res.stdout, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "file:") {
			backupPath = strings.TrimSpace(strings.TrimPrefix(line, "file:"))
		}
	}
	if backupPath == "" {
		t.Fatalf("backup file path not found in output:\n%s", res.stdout)
	}
	mustExist(t, backupPath)

	// Mutate the live database after the backup.
	extra := event.LifecycleEvent{
		Source:     event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"},
		AgentID:    "agent-1",
		SessionID:  "session-1",
		EventType:  event.EventPromptSubmitted,
		OccurredAt: time.Date(2026, 2, 1, 10, 10, 0, 0, time.UTC),
		Payload:    json.RawMessage(`{"prompt":"after backup"}`),
	}
	ingestForTest(t, sandbox, home, extra)

	countEvents := func(h string) int {
		t.Helper()
		r := runCLI(t, sandbox, nil, nil, "--home", h, "event", "list", "--json")
		if r.err != nil {
			t.Fatalf("event list --json: %v\nstderr: %s", r.err, r.stderr)
		}
		return len(decodeJSON[[]event.LifecycleEvent](t, "event list --json", r.stdout))
	}
	if got := countEvents(home); got != 7 {
		t.Fatalf("events after mutation = %d, want 7", got)
	}

	// --- restore without --replace must fail and keep the live database ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "backup", "restore", backupPath)
	if res.err == nil {
		t.Fatal("backup restore without --replace should fail for an existing database")
	}
	requireContains(t, "restore no-replace error", res.err.Error(), "already exists")
	requireContains(t, "restore no-replace error", res.err.Error(), "--replace")
	if got := countEvents(home); got != 7 {
		t.Errorf("events after refused restore = %d, want 7", got)
	}

	// --- restore with --replace ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "backup", "restore", backupPath, "--replace")
	if res.err != nil {
		t.Fatalf("backup restore --replace: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	for _, want := range []string{"Backup restored", "schema:         version 4 (up to date)", "integrity:      ok", "existing database replaced"} {
		requireContains(t, "restore stdout", res.stdout, want)
	}
	if got := countEvents(home); got != 6 {
		t.Errorf("events after restore = %d, want 6", got)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "task", "list", "--json")
	if res.err != nil {
		t.Fatalf("task list after restore: %v", res.err)
	}
	restoredTasks := decodeJSON[[]task.Task](t, "restored tasks", res.stdout)
	if len(restoredTasks) != 3 {
		t.Fatalf("restored tasks = %+v", restoredTasks)
	}
	foundCompleted := false
	for _, tk := range restoredTasks {
		if tk.ID == seed.completedTaskID && tk.Status == task.StatusCompleted {
			foundCompleted = true
		}
	}
	if !foundCompleted {
		t.Errorf("restored completed task %s missing: %+v", seed.completedTaskID, restoredTasks)
	}

	// Doctor confirms the restored database is healthy and up to date.
	res = runCLI(t, sandbox, nil, nil, "--home", home, "doctor")
	if res.err != nil {
		t.Fatalf("doctor after restore: %v\n%s", res.err, res.stdout)
	}
	if strings.Contains(res.stdout, "[FAIL]") || strings.Contains(res.stdout, "[WARN]") {
		t.Errorf("doctor after restore reported problems:\n%s", res.stdout)
	}
	requireContains(t, "doctor after restore stdout", res.stdout, "schema version 4, up to date")

	// --- restore to a fresh home (database does not exist) ---
	freshHome := filepath.Join(sandbox, "restored-home")
	res = runCLI(t, sandbox, nil, nil, "--home", freshHome, "backup", "restore", backupPath)
	if res.err != nil {
		t.Fatalf("restore to fresh home: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	requireContains(t, "restore fresh stdout", res.stdout, "Backup restored")
	requireContains(t, "restore fresh stdout", res.stdout, "no (database did not exist)")
	requireContains(t, "restore fresh stdout", res.stdout, "version 4 (up to date)")
	mustExist(t, filepath.Join(freshHome, "alaya.db"))
	if got := countEvents(freshHome); got != 6 {
		t.Errorf("events in fresh restored home = %d, want 6", got)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", freshHome, "status")
	if res.err != nil {
		t.Fatalf("status in fresh restored home: %v", res.err)
	}
	for _, want := range []string{"alaya.db (ok", "version 4 (up to date)"} {
		requireContains(t, "fresh status stdout", res.stdout, want)
	}

	// --- restore rejects an invalid backup even with --replace ---
	garbage := filepath.Join(sandbox, "garbage.db")
	if err := os.WriteFile(garbage, []byte("not a database"), 0o600); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	res = runCLI(t, sandbox, nil, nil, "--home", home, "backup", "restore", garbage, "--replace")
	if res.err == nil {
		t.Fatal("restore of garbage backup should fail")
	}
	requireContains(t, "restore garbage error", res.err.Error(), "verify backup")
	if got := countEvents(home); got != 6 {
		t.Errorf("events after invalid restore = %d, want 6", got)
	}
}
