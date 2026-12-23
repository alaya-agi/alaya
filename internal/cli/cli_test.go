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
	"testing/fstest"

	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/migrations"
	"gopkg.in/yaml.v3"
)

type cliResult struct {
	stdout string
	stderr string
	err    error
}

// runCLI executes the command tree with fully isolated output, environment
// and filesystem hooks so tests can never touch the real user profile.
func runCLI(t *testing.T, sandbox string, env map[string]string, migrationsFS fs.FS, args ...string) cliResult {
	t.Helper()
	var out, errOut bytes.Buffer
	opts := Options{
		Out: &out,
		Err: &errOut,
		LookupEnv: func(key string) (string, bool) {
			if env == nil {
				return "", false
			}
			v, ok := env[key]
			return v, ok
		},
		Migrations:    migrationsFS,
		UserHomeDir:   func() (string, error) { return filepath.Join(sandbox, "fake-home"), nil },
		UserConfigDir: func() (string, error) { return filepath.Join(sandbox, "fake-appdata"), nil },
	}
	cmd := NewRootCommand(opts)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return cliResult{stdout: out.String(), stderr: errOut.String(), err: err}
}

func requireContains(t *testing.T, label, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("%s does not contain %q; got:\n%s", label, want, text)
	}
}

func instanceIDFromOutput(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "instance id:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "instance id:"))
		}
	}
	t.Fatalf("instance id not found in output:\n%s", out)
	return ""
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected %s to exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected %s not to exist, stat err = %v", path, err)
	}
}

func overlayFS(t *testing.T, extra map[string]string) fs.FS {
	t.Helper()
	m := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		t.Fatalf("read embedded migrations: %v", err)
	}
	for _, entry := range entries {
		data, err := fs.ReadFile(migrations.FS, entry.Name())
		if err != nil {
			t.Fatalf("read embedded migration %s: %v", entry.Name(), err)
		}
		m[entry.Name()] = &fstest.MapFile{Data: data}
	}
	for name, body := range extra {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func TestVersion(t *testing.T) {
	sandbox := t.TempDir()
	res := runCLI(t, sandbox, nil, nil, "version")
	if res.err != nil {
		t.Fatalf("version: %v", res.err)
	}
	requireContains(t, "stdout", res.stdout, "alaya ")
	requireContains(t, "stdout", res.stdout, "commit:")
	requireContains(t, "stdout", res.stdout, "go: go")
}

func TestInitStatusDoctorConfigShowLifecycle(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "alaya home #1")

	// --- init ---
	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("init: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	for _, want := range []string{"ALAYA initialized", "created", "version 5 (applied 5)", "instance id:", home} {
		requireContains(t, "init stdout", res.stdout, want)
	}
	for _, name := range []string{"config.yaml", "alaya.db", "logs", "backups", "skills"} {
		mustExist(t, filepath.Join(home, name))
	}
	if res.stderr != "" {
		t.Errorf("init stderr = %q, want empty", res.stderr)
	}
	logPath := filepath.Join(home, "logs", "alaya.log")
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read init log: %v", err)
	}
	initLog := string(logBytes)
	for _, want := range []string{"configuration created", "database opened", "runtime stopped"} {
		requireContains(t, "init log", initLog, want)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	requireContains(t, "config.yaml", string(cfgBytes), "version: 1")
	requireContains(t, "config.yaml", string(cfgBytes), "path: alaya.db")
	requireContains(t, "config.yaml", string(cfgBytes), "driver: sqlite")
	id1 := instanceIDFromOutput(t, res.stdout)

	// --- repeated init is safe and preserves config ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("second init: %v", res.err)
	}
	for _, want := range []string{"existing, unchanged", "version 5 (up to date)", id1} {
		requireContains(t, "second init stdout", res.stdout, want)
	}
	if res.stderr != "" {
		t.Errorf("second init stderr = %q, want empty", res.stderr)
	}
	logBytes, err = os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read init log again: %v", err)
	}
	if got := strings.Count(string(logBytes), "database opened"); got != 2 {
		t.Errorf("init log has %d 'database opened' entries after two runs, want 2", got)
	}
	requireContains(t, "second init log", string(logBytes), "configuration kept")
	cfgBytes2, err := os.ReadFile(filepath.Join(home, "config.yaml"))
	if err != nil {
		t.Fatalf("read config again: %v", err)
	}
	if string(cfgBytes) != string(cfgBytes2) {
		t.Error("second init modified existing config.yaml")
	}

	// --- status ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "status")
	if res.err != nil {
		t.Fatalf("status: %v\nstderr: %s", res.err, res.stderr)
	}
	for _, want := range []string{"ALAYA status", "alaya.db (ok", "version 5 (up to date)", "journal: wal", "foreign keys: on", id1, "(flag)"} {
		requireContains(t, "status stdout", res.stdout, want)
	}
	if res.stderr != "" {
		t.Errorf("status stderr = %q, want empty", res.stderr)
	}

	// --- doctor ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "doctor")
	if res.err != nil {
		t.Fatalf("doctor: %v\nstdout: %s\nstderr: %s", res.err, res.stdout, res.stderr)
	}
	for _, want := range []string{"[ OK ] config", "[ OK ] data directory", "[ OK ] database", "[ OK ] integrity", "[ OK ] migrations", "[ OK ] foreign keys", "0 failed"} {
		requireContains(t, "doctor stdout", res.stdout, want)
	}
	if strings.Contains(res.stdout, "[FAIL]") || strings.Contains(res.stdout, "[WARN]") {
		t.Errorf("doctor reported unexpected problems:\n%s", res.stdout)
	}
	if res.stderr != "" {
		t.Errorf("doctor stderr = %q, want empty", res.stderr)
	}

	// --- config show ---
	res = runCLI(t, sandbox, nil, nil, "--home", home, "config", "show")
	if res.err != nil {
		t.Fatalf("config show: %v", res.err)
	}
	var effective config.Config
	if err := yaml.Unmarshal([]byte(res.stdout), &effective); err != nil {
		t.Fatalf("config show output is not valid YAML: %v\n%s", err, res.stdout)
	}
	if effective.Version != config.CurrentVersion {
		t.Errorf("config show version = %d", effective.Version)
	}
	if effective.Data.Directory != home {
		t.Errorf("config show data.directory = %q, want %q", effective.Data.Directory, home)
	}
	if want := filepath.Join(home, "alaya.db"); effective.Storage.Path != want {
		t.Errorf("config show storage.path = %q, want %q", effective.Storage.Path, want)
	}
	if effective.Storage.Driver != config.DriverSQLite || effective.Storage.BusyTimeout != 5000 {
		t.Errorf("config show storage = %+v", effective.Storage)
	}
}

func TestStatusBeforeInit(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "fresh")
	res := runCLI(t, sandbox, nil, nil, "--home", home, "status")
	if res.err != nil {
		t.Fatalf("status: %v", res.err)
	}
	requireContains(t, "status stdout", res.stdout, "not initialized")
	requireContains(t, "status stdout", res.stdout, "alaya init")
	if res.stderr != "" {
		t.Errorf("status stderr = %q, want empty", res.stderr)
	}
	mustNotExist(t, filepath.Join(home, "alaya.db"))
	mustNotExist(t, filepath.Join(home, "logs", "alaya.log"))
	mustNotExist(t, home)
}

func TestDoctorBeforeInit(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "fresh")
	res := runCLI(t, sandbox, nil, nil, "--home", home, "doctor")
	if res.err == nil {
		t.Fatal("doctor should fail before init")
	}
	requireContains(t, "doctor stdout", res.stdout, "[FAIL] data directory")
	requireContains(t, "doctor stdout", res.stdout, "[FAIL] database")
	requireContains(t, "doctor stdout", res.stdout, "hint:")
	requireContains(t, "doctor stdout", res.stdout, "2 failed")
	requireContains(t, "doctor error", res.err.Error(), "doctor found 2 failing check(s)")
	mustNotExist(t, home)
}

func TestInitWithInvalidConfigFailsExplicitly(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "bad")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfgPath := filepath.Join(home, "config.yaml")
	original := "version: 99\n"
	if err := os.WriteFile(cfgPath, []byte(original), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err == nil {
		t.Fatal("init should fail with invalid config")
	}
	for _, want := range []string{"invalid configuration", "unsupported config version 99", cfgPath} {
		requireContains(t, "init error", res.err.Error(), want)
	}
	if res.stdout != "" {
		t.Errorf("stdout should be empty on failure, got: %s", res.stdout)
	}
	mustNotExist(t, filepath.Join(home, "alaya.db"))
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(after) != original {
		t.Error("invalid config was overwritten")
	}
}

func TestInitKeepsModifiedConfig(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "kept")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	cfgPath := filepath.Join(home, "config.yaml")
	custom := "version: 1\nlogging:\n  level: debug\n  format: json\n"
	if err := os.WriteFile(cfgPath, []byte(custom), 0o600); err != nil {
		t.Fatalf("rewrite config: %v", err)
	}
	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("second init: %v\n%s", res.err, res.stderr)
	}
	requireContains(t, "second init stdout", res.stdout, "existing, unchanged")
	after, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(after) != custom {
		t.Errorf("init overwrote customized config:\n%s", after)
	}
	if res.stderr != "" {
		t.Errorf("second init stderr = %q, want empty", res.stderr)
	}
	logBytes, err := os.ReadFile(filepath.Join(home, "logs", "alaya.log"))
	if err != nil {
		t.Fatalf("read init log: %v", err)
	}
	requireContains(t, "init log", string(logBytes), "\"msg\":\"database opened\"")
}

func TestInitJSONLogsGoToFile(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "json-logs")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cfg := "version: 1\nlogging:\n  level: info\n  format: json\n"
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	res := runCLI(t, sandbox, nil, nil, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("init: %v\n%s", res.err, res.stderr)
	}
	requireContains(t, "init stdout", res.stdout, "ALAYA initialized")
	if res.stderr != "" {
		t.Errorf("init stderr = %q, want empty", res.stderr)
	}

	data, err := os.ReadFile(filepath.Join(home, "logs", "alaya.log"))
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("log file is empty")
	}
	seen := map[string]bool{}
	for _, line := range lines {
		var entry struct {
			Msg string `json:"msg"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		seen[entry.Msg] = true
	}
	for _, want := range []string{"configuration kept", "database opened", "runtime stopped"} {
		if !seen[want] {
			t.Errorf("JSON log missing %q; entries = %v", want, seen)
		}
	}
}

func TestEnvHomeAndFlagPrecedence(t *testing.T) {
	sandbox := t.TempDir()
	envHome := filepath.Join(sandbox, "env-home")
	flagHome := filepath.Join(sandbox, "flag-home")
	env := map[string]string{"ALAYA_HOME": envHome}

	res := runCLI(t, sandbox, env, nil, "init")
	if res.err != nil {
		t.Fatalf("init via ALAYA_HOME: %v\n%s", res.err, res.stdout)
	}
	requireContains(t, "init stdout", res.stdout, envHome)
	mustExist(t, filepath.Join(envHome, "alaya.db"))
	mustExist(t, filepath.Join(envHome, "config.yaml"))

	res = runCLI(t, sandbox, env, nil, "config", "show")
	if res.err != nil {
		t.Fatalf("config show via ALAYA_HOME: %v", res.err)
	}
	var effective config.Config
	if err := yaml.Unmarshal([]byte(res.stdout), &effective); err != nil {
		t.Fatalf("yaml: %v\n%s", err, res.stdout)
	}
	if effective.Data.Directory != envHome {
		t.Errorf("data.directory = %q, want %q", effective.Data.Directory, envHome)
	}
	requireContains(t, "config show stdout", res.stdout, "source: env")

	// --home overrides ALAYA_HOME.
	res = runCLI(t, sandbox, env, nil, "--home", flagHome, "init")
	if res.err != nil {
		t.Fatalf("init via flag: %v\n%s", res.err, res.stdout)
	}
	requireContains(t, "init stdout", res.stdout, flagHome)
	mustExist(t, filepath.Join(flagHome, "alaya.db"))
	mustExist(t, filepath.Join(envHome, "alaya.db"))
}

func TestConfigShowRejectsUnknownKey(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "unknown-key")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.yaml"), []byte("version: 1\nunknown_key: true\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	res := runCLI(t, sandbox, nil, nil, "--home", home, "config", "show")
	if res.err == nil {
		t.Fatal("expected error for unknown config key")
	}
	requireContains(t, "error", res.err.Error(), "unknown_key")
	if strings.TrimSpace(res.stdout) != "" {
		t.Errorf("stdout should be empty on failure, got: %s", res.stdout)
	}
}

func TestDoctorAndStatusDetectPendingMigrations(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "pending")
	if res := runCLI(t, sandbox, nil, nil, "--home", home, "init"); res.err != nil {
		t.Fatalf("init: %v", res.err)
	}
	extra := overlayFS(t, map[string]string{
		"0006_pending.sql": "CREATE TABLE pending_table (id TEXT PRIMARY KEY);",
	})

	res := runCLI(t, sandbox, nil, extra, "--home", home, "status")
	if res.err != nil {
		t.Fatalf("status: %v", res.err)
	}
	requireContains(t, "status stdout", res.stdout, "1 pending")
	requireContains(t, "status stdout", res.stdout, "alaya init")

	res = runCLI(t, sandbox, nil, extra, "--home", home, "doctor")
	if res.err == nil {
		t.Fatal("doctor should fail with pending migrations")
	}
	requireContains(t, "doctor stdout", res.stdout, "[FAIL] migrations")
	requireContains(t, "doctor stdout", res.stdout, "1 pending")
	requireContains(t, "doctor stdout", res.stdout, "schema version 5, 1 pending")

	res = runCLI(t, sandbox, nil, extra, "--home", home, "init")
	if res.err != nil {
		t.Fatalf("init with pending migration: %v\n%s", res.err, res.stdout)
	}
	requireContains(t, "init stdout", res.stdout, "version 6")
	requireContains(t, "init stdout", res.stdout, "applied 1")

	res = runCLI(t, sandbox, nil, extra, "--home", home, "doctor")
	if res.err != nil {
		t.Fatalf("doctor after upgrade: %v\n%s\n%s", res.err, res.stdout, res.stderr)
	}
	requireContains(t, "doctor stdout", res.stdout, "version 6, up to date")
}

func TestCancelledContextIsHonored(t *testing.T) {
	sandbox := t.TempDir()
	home := filepath.Join(sandbox, "cancelled")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var out, errOut bytes.Buffer
	cmd := NewRootCommand(Options{
		Out:           &out,
		Err:           &errOut,
		LookupEnv:     func(string) (string, bool) { return "", false },
		UserHomeDir:   func() (string, error) { return filepath.Join(sandbox, "fake-home"), nil },
		UserConfigDir: func() (string, error) { return filepath.Join(sandbox, "fake-appdata"), nil },
	})
	cmd.SetArgs([]string{"--home", home, "init"})
	err := cmd.ExecuteContext(ctx)
	if err == nil {
		t.Fatal("expected cancelled context to abort init")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "context canceled") {
		t.Errorf("error = %v, want context canceled", err)
	}
}
