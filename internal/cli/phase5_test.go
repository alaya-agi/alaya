package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestServeCLIOverStdio(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase5")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stderr syncBuffer
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	opts := Options{
		Out: stdoutW,
		Err: &stderr,
		In:  stdinR,
		UserHomeDir: func() (string, error) {
			return filepath.Join(sandbox, "fake-home"), nil
		},
		UserConfigDir: func() (string, error) {
			return filepath.Join(sandbox, "fake-appdata"), nil
		},
	}
	cmd := NewRootCommand(opts)
	cmd.SetArgs([]string{"--home", home, "serve", "--provider", "claude-code"})
	done := make(chan error, 1)
	go func() { done <- cmd.ExecuteContext(ctx) }()

	client := sdk.NewClient(&sdk.Implementation{Name: "cli-test-client", Version: "0.1.0"}, nil)
	clientCtx, clientCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer clientCancel()
	session, err := client.Connect(clientCtx, &sdk.IOTransport{Reader: stdoutR, Writer: stdinW}, nil)
	if err != nil {
		cancel()
		t.Fatalf("client connect: %v\nstderr: %s", err, stderr.String())
	}

	tools, err := session.ListTools(clientCtx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(tools.Tools) != 7 {
		t.Fatalf("tools = %d, want 7", len(tools.Tools))
	}

	res, err := session.CallTool(clientCtx, &sdk.CallToolParams{
		Name: "alaya_submit_event",
		Arguments: map[string]any{
			"event_type": "task.started",
			"agent_id":   "claude-code",
			"session_id": "sess-cli",
			"payload":    map[string]any{"title": "CLI task"},
		},
	})
	if err != nil {
		t.Fatalf("CallTool submit_event: %v", err)
	}
	if res.IsError {
		t.Fatalf("submit_event returned tool error: %v", res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out struct {
		Duplicate bool `json:"duplicate"`
		Event     struct {
			ID        string `json:"id"`
			TaskID    string `json:"task_id"`
			EventType string `json:"event_type"`
			Source    struct {
				Provider string `json:"provider"`
				Adapter  string `json:"adapter"`
			} `json:"source"`
		} `json:"event"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode submit_event output: %v (raw=%s)", err, raw)
	}
	if out.Duplicate || out.Event.ID == "" || out.Event.TaskID == "" {
		t.Errorf("submit_event output = %+v", out)
	}
	if out.Event.Source.Provider != "claude-code" || out.Event.Source.Adapter != "alaya-mcp" {
		t.Errorf("submit_event source = %+v, want provider claude-code / adapter alaya-mcp", out.Event.Source)
	}

	if err := session.Close(); err != nil {
		t.Errorf("session close: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve exit error: %v\nstderr: %s", err, stderr.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop after client disconnect")
	}
	if stderr.String() != "" {
		t.Errorf("serve stderr = %q, want empty", stderr.String())
	}
	logBytes, err := os.ReadFile(filepath.Join(home, "logs", "alaya.log"))
	if err != nil {
		t.Fatalf("read serve log: %v", err)
	}
	logs := string(logBytes)
	for _, want := range []string{"database opened", "mcp server starting", "runtime stopped"} {
		if !strings.Contains(logs, want) {
			t.Errorf("serve log missing %q: %q", want, logs)
		}
	}
}

func TestServeCLIGuardsAndHelp(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "phase5-guards")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}

	fresh := filepath.Join(sandbox, "fresh")
	res := runCLI(t, sandbox, nil, nil, "--home", fresh, "serve")
	if res.err == nil {
		t.Fatal("serve on an uninitialized home should fail")
	}
	requireContains(t, "uninitialized serve", res.err.Error(), "not initialized")
	requireContains(t, "uninitialized serve", res.err.Error(), "alaya init")
	mustNotExist(t, fresh)

	pendingFS := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})
	res = runCLI(t, sandbox, nil, pendingFS, "--home", home, "serve")
	if res.err == nil {
		t.Fatal("serve with pending migrations should fail")
	}
	requireContains(t, "pending serve", res.err.Error(), "pending migration")
	requireContains(t, "pending serve", res.err.Error(), "alaya init")

	res = runCLI(t, sandbox, nil, nil, "--help")
	if res.err != nil {
		t.Fatalf("help: %v", res.err)
	}
	requireContains(t, "help", res.stdout, "serve")
	serveHelp := runCLI(t, sandbox, nil, nil, "--home", home, "serve", "--help")
	if serveHelp.err != nil {
		t.Fatalf("serve help: %v", serveHelp.err)
	}
	requireContains(t, "serve help", serveHelp.stdout, "--provider")
}
