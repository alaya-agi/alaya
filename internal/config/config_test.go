package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func fakeDirs(home, configDir string) (func() (string, error), func() (string, error)) {
	return func() (string, error) { return home, nil }, func() (string, error) { return configDir, nil }
}

func noEnv(string) (string, bool) { return "", false }

func envMap(kv map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := kv[key]
		return v, ok
	}
}

func writeTestConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func TestDefault(t *testing.T) {
	cfg := Default()
	if cfg.Version != CurrentVersion {
		t.Errorf("Version = %d, want %d", cfg.Version, CurrentVersion)
	}
	if cfg.Storage.Driver != DriverSQLite || cfg.Storage.BusyTimeout != 5000 {
		t.Errorf("Storage = %+v", cfg.Storage)
	}
	if cfg.Runtime.MaxContextItems != 20 || cfg.Runtime.MaxContextTokens != 8000 {
		t.Errorf("Runtime = %+v", cfg.Runtime)
	}
	if !cfg.Capture.Events || cfg.Capture.ToolDetails || cfg.Capture.RawPayloads || cfg.Capture.RetentionDays != 0 {
		t.Errorf("Capture = %+v (raw_payloads must default to false)", cfg.Capture)
	}
	if cfg.Governance.RequireSeedApproval || cfg.Governance.RequireKnowledgeReview {
		t.Errorf("Governance = %+v", cfg.Governance)
	}
	if cfg.Logging.Level != "info" || cfg.Logging.Format != FormatText {
		t.Errorf("Logging = %+v", cfg.Logging)
	}
}

func TestGovernanceSeedApprovalValuesAccepted(t *testing.T) {
	for _, want := range []bool{false, true} {
		t.Run(fmt.Sprintf("require_seed_approval=%t", want), func(t *testing.T) {
			home, configDir := t.TempDir(), t.TempDir()
			homeFn, configFn := fakeDirs(home, configDir)
			cfgPath := filepath.Join(home, ".alaya", "config.yaml")
			writeTestConfig(t, cfgPath, fmt.Sprintf("version: 1\ngovernance:\n  require_seed_approval: %t\n", want))
			loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if loaded.Config.Governance.RequireSeedApproval != want {
				t.Errorf("RequireSeedApproval = %t, want %t", loaded.Config.Governance.RequireSeedApproval, want)
			}
		})
	}
}

func TestLoadDefaultsUnix(t *testing.T) {
	home, configDir := t.TempDir(), t.TempDir()
	homeFn, configFn := fakeDirs(home, configDir)
	loaded, err := Load(LoadOptions{
		LookupEnv:     noEnv,
		GOOS:          "linux",
		UserHomeDir:   homeFn,
		UserConfigDir: configFn,
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantDir := filepath.Join(home, ".alaya")
	if loaded.Config.Data.Directory != wantDir {
		t.Errorf("data dir = %q, want %q", loaded.Config.Data.Directory, wantDir)
	}
	if want := filepath.Join(wantDir, "alaya.db"); loaded.Config.Storage.Path != want {
		t.Errorf("storage path = %q, want %q", loaded.Config.Storage.Path, want)
	}
	if loaded.DataDirSource != SourceDefault || loaded.ConfigFileSource != SourceDefault {
		t.Errorf("sources = %q/%q", loaded.DataDirSource, loaded.ConfigFileSource)
	}
	if loaded.ConfigFileExists {
		t.Error("ConfigFileExists = true for missing file")
	}
	if loaded.ConfigFile != filepath.Join(wantDir, "config.yaml") {
		t.Errorf("config file = %q", loaded.ConfigFile)
	}
}

func TestLoadDefaultsWindows(t *testing.T) {
	home, configDir := t.TempDir(), t.TempDir()
	homeFn, configFn := fakeDirs(home, configDir)
	loaded, err := Load(LoadOptions{
		LookupEnv:     noEnv,
		GOOS:          "windows",
		UserHomeDir:   homeFn,
		UserConfigDir: configFn,
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantDir := filepath.Join(configDir, "alaya")
	if loaded.Config.Data.Directory != wantDir {
		t.Errorf("data dir = %q, want %q", loaded.Config.Data.Directory, wantDir)
	}
}

func TestLoadFromFileResolvesPaths(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	configDir := filepath.Join(base, "appdata")
	homeFn, configFn := fakeDirs(home, configDir)
	dataDir := filepath.Join(base, "custom-data")
	configFile := filepath.Join(home, ".alaya", "config.yaml")
	content := fmt.Sprintf(strings.Join([]string{
		"version: 1",
		"data:",
		"  directory: %q",
		"storage:",
		"  path: data/store.sqlite",
		"  busy_timeout: 2500",
		"runtime:",
		"  max_context_items: 5",
		"  max_context_tokens: 1000",
		"capture:",
		"  tool_details: true",
		"  raw_payloads: true",
		"  retention_days: 30",
		"governance:",
		"  require_seed_approval: true",
		"  require_knowledge_review: true",
		"logging:",
		"  level: debug",
		"  format: json",
		"",
	}, "\n"), dataDir)
	writeTestConfig(t, configFile, content)

	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cfg := loaded.Config
	if cfg.Data.Directory != dataDir {
		t.Errorf("data dir = %q, want %q", cfg.Data.Directory, dataDir)
	}
	if want := filepath.Join(dataDir, "data", "store.sqlite"); cfg.Storage.Path != want {
		t.Errorf("storage path = %q, want %q", cfg.Storage.Path, want)
	}
	if cfg.Storage.BusyTimeout != 2500 {
		t.Errorf("busy timeout = %d", cfg.Storage.BusyTimeout)
	}
	if cfg.Runtime.MaxContextItems != 5 || cfg.Runtime.MaxContextTokens != 1000 {
		t.Errorf("runtime = %+v", cfg.Runtime)
	}
	if !cfg.Capture.ToolDetails || !cfg.Capture.RawPayloads || cfg.Capture.RetentionDays != 30 {
		t.Errorf("capture = %+v", cfg.Capture)
	}
	if !cfg.Governance.RequireSeedApproval || !cfg.Governance.RequireKnowledgeReview {
		t.Errorf("governance = %+v", cfg.Governance)
	}
	if cfg.Logging.Level != "debug" || cfg.Logging.Format != FormatJSON {
		t.Errorf("logging = %+v", cfg.Logging)
	}
	if !loaded.ConfigFileExists || loaded.DataDirSource != SourceConfig {
		t.Errorf("metadata = %+v", loaded)
	}
}

func TestLoadPrecedence(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	configDir := filepath.Join(base, "appdata")
	homeFn, configFn := fakeDirs(home, configDir)
	defaultDir := filepath.Join(home, ".alaya")

	dirA := filepath.Join(base, "from-config")
	writeTestConfig(t, filepath.Join(defaultDir, "config.yaml"), fmt.Sprintf("version: 1\ndata:\n  directory: %q\nlogging:\n  level: debug\n", dirA))

	// 1. Config file data.directory applies when no flag/env override is set.
	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("config only: %v", err)
	}
	if loaded.Config.Data.Directory != dirA || loaded.DataDirSource != SourceConfig {
		t.Errorf("config only: dir=%q source=%q", loaded.Config.Data.Directory, loaded.DataDirSource)
	}
	if loaded.Config.Logging.Level != "debug" {
		t.Errorf("config only: logging level = %q", loaded.Config.Logging.Level)
	}

	// 2. ALAYA_HOME relocates the data directory and the config file lookup.
	dirB := filepath.Join(base, "env-home")
	dirC := filepath.Join(base, "ignored-by-env")
	writeTestConfig(t, filepath.Join(dirB, "config.yaml"), fmt.Sprintf("version: 1\ndata:\n  directory: %q\nlogging:\n  level: warn\n", dirC))
	env := envMap(map[string]string{"ALAYA_HOME": dirB})
	loaded, err = Load(LoadOptions{LookupEnv: env, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("env: %v", err)
	}
	if loaded.Config.Data.Directory != dirB || loaded.DataDirSource != SourceEnv {
		t.Errorf("env: dir=%q source=%q", loaded.Config.Data.Directory, loaded.DataDirSource)
	}
	if loaded.ConfigFile != filepath.Join(dirB, "config.yaml") || !loaded.ConfigFileExists {
		t.Errorf("env: config file = %q exists=%v", loaded.ConfigFile, loaded.ConfigFileExists)
	}
	if loaded.Config.Logging.Level != "warn" {
		t.Errorf("env: logging level = %q, want warn from %s", loaded.Config.Logging.Level, loaded.ConfigFile)
	}

	// 3. --home flag wins over ALAYA_HOME.
	dirD := filepath.Join(base, "flag-home")
	loaded, err = Load(LoadOptions{Home: dirD, LookupEnv: env, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("flag: %v", err)
	}
	if loaded.Config.Data.Directory != dirD || loaded.DataDirSource != SourceFlag {
		t.Errorf("flag: dir=%q source=%q", loaded.Config.Data.Directory, loaded.DataDirSource)
	}
	if loaded.ConfigFileExists {
		t.Errorf("flag: expected missing config at %s", loaded.ConfigFile)
	}

	// 4. --config selects a config file whose data.directory then applies.
	dirE := filepath.Join(base, "cfg-dir")
	dirF := filepath.Join(base, "cfg-target")
	cfgE := filepath.Join(dirE, "custom.yaml")
	writeTestConfig(t, cfgE, fmt.Sprintf("version: 1\ndata:\n  directory: %q\n", dirF))
	loaded, err = Load(LoadOptions{ConfigFile: cfgE, LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("config flag: %v", err)
	}
	if loaded.Config.Data.Directory != dirF || loaded.DataDirSource != SourceConfig {
		t.Errorf("config flag: dir=%q source=%q", loaded.Config.Data.Directory, loaded.DataDirSource)
	}
	if loaded.ConfigFile != cfgE || loaded.ConfigFileSource != SourceFlag {
		t.Errorf("config flag: file=%q source=%q", loaded.ConfigFile, loaded.ConfigFileSource)
	}

	// 5. ALAYA_CONFIG selects the config file; --config overrides it.
	cfgG := filepath.Join(base, "envcfg.yaml")
	dirG := filepath.Join(base, "envcfg-target")
	writeTestConfig(t, cfgG, fmt.Sprintf("version: 1\ndata:\n  directory: %q\n", dirG))
	envCfg := envMap(map[string]string{"ALAYA_CONFIG": cfgG})
	loaded, err = Load(LoadOptions{LookupEnv: envCfg, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("ALAYA_CONFIG: %v", err)
	}
	if loaded.Config.Data.Directory != dirG || loaded.ConfigFileSource != SourceEnv {
		t.Errorf("ALAYA_CONFIG: dir=%q source=%q", loaded.Config.Data.Directory, loaded.ConfigFileSource)
	}
	loaded, err = Load(LoadOptions{ConfigFile: cfgE, LookupEnv: envCfg, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("config flag over env: %v", err)
	}
	if loaded.ConfigFile != cfgE || loaded.ConfigFileSource != SourceFlag {
		t.Errorf("config flag over env: file=%q source=%q", loaded.ConfigFile, loaded.ConfigFileSource)
	}
}

func TestLoadTildeExpansion(t *testing.T) {
	home := t.TempDir()
	configDir := t.TempDir()
	homeFn, configFn := fakeDirs(home, configDir)
	cfgPath := filepath.Join(home, ".alaya", "config.yaml")
	writeTestConfig(t, cfgPath, "version: 1\ndata:\n  directory: ~/.alaya-custom\nstorage:\n  path: ~/dbs/alaya.db\n")

	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(home, ".alaya-custom"); loaded.Config.Data.Directory != want {
		t.Errorf("data dir = %q, want %q", loaded.Config.Data.Directory, want)
	}
	if want := filepath.Join(home, "dbs", "alaya.db"); loaded.Config.Storage.Path != want {
		t.Errorf("storage path = %q, want %q", loaded.Config.Storage.Path, want)
	}
}

func TestLoadRelativeDataDirAgainstConfigFile(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	configDir := filepath.Join(base, "appdata")
	homeFn, configFn := fakeDirs(home, configDir)
	cfgPath := filepath.Join(base, "cfg", "config.yaml")
	writeTestConfig(t, cfgPath, "version: 1\ndata:\n  directory: ../data-dir\n")

	loaded, err := Load(LoadOptions{ConfigFile: cfgPath, LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(base, "data-dir"); loaded.Config.Data.Directory != want {
		t.Errorf("data dir = %q, want %q", loaded.Config.Data.Directory, want)
	}
}

func TestEmptyConfigFileUsesDefaults(t *testing.T) {
	home, configDir := t.TempDir(), t.TempDir()
	homeFn, configFn := fakeDirs(home, configDir)
	writeTestConfig(t, filepath.Join(home, ".alaya", "config.yaml"), "")
	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.ConfigFileExists {
		t.Error("ConfigFileExists = false")
	}
	if loaded.Config.Storage.BusyTimeout != 5000 || loaded.Config.Logging.Level != "info" {
		t.Errorf("defaults not applied: %+v", loaded.Config)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantSub string
	}{
		{"version", "version: 2\n", "unsupported config version 2"},
		{"driver", "version: 1\nstorage:\n  driver: postgres\n", "unsupported driver \"postgres\""},
		{"busy timeout", "version: 1\nstorage:\n  busy_timeout: -1\n", "storage.busy_timeout"},
		{"level", "version: 1\nlogging:\n  level: verbose\n", "logging.level"},
		{"format", "version: 1\nlogging:\n  format: xml\n", "logging.format"},
		{"retention", "version: 1\ncapture:\n  retention_days: -1\n", "capture.retention_days"},
		{"context items", "version: 1\nruntime:\n  max_context_items: -1\n", "runtime.max_context_items"},
		{"context tokens", "version: 1\nruntime:\n  max_context_tokens: -1\n", "runtime.max_context_tokens"},
		{"unknown key", "version: 1\nbogus: 1\n", "bogus"},
		{"malformed", "version: [1\n", "parse yaml"},
		{"multiple documents", "version: 1\n---\nlogging:\n  level: debug\n", "multiple YAML documents"},
		{"second document malformed", "version: 1\n---\n[unterminated\n", "parse yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home, configDir := t.TempDir(), t.TempDir()
			homeFn, configFn := fakeDirs(home, configDir)
			cfgPath := filepath.Join(home, ".alaya", "config.yaml")
			writeTestConfig(t, cfgPath, tc.yaml)
			_, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
			if err == nil {
				t.Fatalf("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error %q does not contain %q", err, tc.wantSub)
			}
			if !strings.Contains(err.Error(), cfgPath) {
				t.Errorf("error %q does not name config file %q", err, cfgPath)
			}
		})
	}
}

func TestValidationReportsAllProblems(t *testing.T) {
	home, configDir := t.TempDir(), t.TempDir()
	homeFn, configFn := fakeDirs(home, configDir)
	cfgPath := filepath.Join(home, ".alaya", "config.yaml")
	writeTestConfig(t, cfgPath, "version: 9\nstorage:\n  driver: mysql\nlogging:\n  level: loud\n  format: xml\n")

	_, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err == nil {
		t.Fatal("expected validation error")
	}
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("error type = %T, want *ValidationError: %v", err, err)
	}
	if len(verr.Problems) != 4 {
		t.Errorf("problems = %d (%v), want 4", len(verr.Problems), verr.Problems)
	}
}

func TestTemplateRoundTrip(t *testing.T) {
	home := t.TempDir()
	homeFn, configFn := fakeDirs(home, t.TempDir())
	dataDir := filepath.Join(home, ".alaya")
	cfg := Default()
	cfg.Data.Directory = dataDir
	cfg.Storage.Path = filepath.Join(dataDir, "alaya.db")
	cfg.Logging.Level = "debug"

	tpl := Template(cfg, home)
	wantTemplateDir := filepath.Join("~", ".alaya")
	if runtime.GOOS == "windows" {
		wantTemplateDir = dataDir
	}
	if tpl.Data.Directory != wantTemplateDir {
		t.Errorf("template data dir = %q, want %q", tpl.Data.Directory, wantTemplateDir)
	}
	if tpl.Storage.Path != "alaya.db" {
		t.Errorf("template storage path = %q, want alaya.db", tpl.Storage.Path)
	}

	path := filepath.Join(home, ".alaya", "config.yaml")
	if err := WriteFile(path, tpl); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.HasPrefix(string(raw), "# ALAYA configuration") {
		t.Errorf("missing header comment: %q", string(raw[:40]))
	}

	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("Load round trip: %v", err)
	}
	if loaded.Config.Data.Directory != dataDir {
		t.Errorf("data dir = %q, want %q", loaded.Config.Data.Directory, dataDir)
	}
	if want := filepath.Join(dataDir, "alaya.db"); loaded.Config.Storage.Path != want {
		t.Errorf("storage path = %q, want %q", loaded.Config.Storage.Path, want)
	}
	if loaded.Config.Logging.Level != "debug" {
		t.Errorf("logging level = %q, want debug", loaded.Config.Logging.Level)
	}
	if loaded.DataDirSource != SourceConfig {
		t.Errorf("data dir source = %q, want config", loaded.DataDirSource)
	}
}

func TestDefaultDataDirErrors(t *testing.T) {
	fail := func() (string, error) { return "", errors.New("boom") }
	if _, err := DefaultDataDir("linux", fail, nil); err == nil {
		t.Error("expected error when UserHomeDir fails")
	}
	if _, err := DefaultDataDir("windows", nil, fail); err == nil {
		t.Error("expected error when UserConfigDir fails")
	}
	empty := func() (string, error) { return "", nil }
	if _, err := DefaultDataDir("windows", nil, empty); err == nil {
		t.Error("expected error for empty config dir")
	}
}

func TestYAMLDocumentBoundary(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	homeFn, configFn := fakeDirs(home, t.TempDir())

	cfgPath := filepath.Join(home, ".alaya", "config.yaml")
	writeTestConfig(t, cfgPath, "version: 1\n---\n")
	loaded, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("trailing document separator should be tolerated: %v", err)
	}
	if loaded.Config.Version != 1 {
		t.Errorf("version = %d, want 1", loaded.Config.Version)
	}

	writeTestConfig(t, cfgPath, "version: 1\n---\n# comment only\n")
	loaded, err = Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn})
	if err != nil {
		t.Fatalf("empty trailing document should be tolerated: %v", err)
	}
	if loaded.Config.Version != 1 {
		t.Errorf("version = %d, want 1", loaded.Config.Version)
	}

	writeTestConfig(t, cfgPath, "version: 1\n---\nversion: 1\n")
	if _, err := Load(LoadOptions{LookupEnv: noEnv, GOOS: "linux", UserHomeDir: homeFn, UserConfigDir: configFn}); err == nil || !strings.Contains(err.Error(), "multiple YAML documents") {
		t.Errorf("second document error = %v, want multiple YAML documents", err)
	}
}

func TestCreateNewIsExclusiveAndAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.yaml")
	cfg := Default()
	cfg.Data.Directory = filepath.Join(dir, "data")
	cfg.Storage.Path = "alaya.db"
	cfg.Logging.Level = "debug"

	created, err := CreateNew(path, cfg)
	if err != nil || !created {
		t.Fatalf("first CreateNew = created %v, err %v; want created true", created, err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !strings.HasPrefix(string(first), "# ALAYA configuration") {
		t.Errorf("missing header: %q", first[:40])
	}
	var decoded Config
	if err := decodeStrict(first, &decoded); err != nil {
		t.Fatalf("created config is not valid: %v", err)
	}
	if decoded.Logging.Level != "debug" || decoded.Storage.Path != "alaya.db" {
		t.Errorf("decoded = %+v", decoded)
	}

	other := Default()
	other.Data.Directory = filepath.Join(dir, "other")
	created, err = CreateNew(path, other)
	if err != nil || created {
		t.Fatalf("second CreateNew = created %v, err %v; want created false, nil", created, err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if string(after) != string(first) {
		t.Error("CreateNew overwrote an existing config")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.yaml" {
		t.Errorf("leftover temp files in config dir: %v", entries)
	}
}

func TestCreateNewConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	cfg := Default()
	cfg.Data.Directory = filepath.Join(dir, "data")

	const workers = 8
	var wg sync.WaitGroup
	results := make([]bool, workers)
	errs := make([]error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = CreateNew(path, cfg)
		}(i)
	}
	close(start)
	wg.Wait()

	createdCount := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Errorf("worker %d: %v", i, errs[i])
		}
		if results[i] {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Errorf("created count = %d, want exactly 1", createdCount)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var decoded Config
	if err := decodeStrict(raw, &decoded); err != nil {
		t.Fatalf("config corrupted by concurrent creation: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("leftover temp files: %v", entries)
	}
}
