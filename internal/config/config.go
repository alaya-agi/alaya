// Package config defines the ALAYA configuration model, load precedence,
// path resolution and validation rules.
//
// Precedence (highest first):
//
//	data directory: --home flag > ALAYA_HOME > config data.directory > OS default
//	config file:    --config flag > ALAYA_CONFIG > <data directory>/config.yaml
//	other keys:     config file > built-in defaults
//
// Relative paths:
//
//	data.directory is resolved relative to the directory containing the config file;
//	storage.path is resolved relative to the data directory.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// CurrentVersion is the only configuration schema version this binary accepts.
const CurrentVersion = 1

// Storage drivers and log formats supported by this build.
const (
	DriverSQLite = "sqlite"
	FormatText   = "text"
	FormatJSON   = "json"
)

// Source describes where an effective value came from.
type Source string

const (
	SourceFlag    Source = "flag"
	SourceEnv     Source = "env"
	SourceConfig  Source = "config"
	SourceDefault Source = "default"
)

// Config is the complete, versioned ALAYA configuration file schema.
type Config struct {
	Version    int              `yaml:"version"`
	Data       DataConfig       `yaml:"data"`
	Storage    StorageConfig    `yaml:"storage"`
	Runtime    RuntimeConfig    `yaml:"runtime"`
	Capture    CaptureConfig    `yaml:"capture"`
	Governance GovernanceConfig `yaml:"governance"`
	Logging    LoggingConfig    `yaml:"logging"`
}

// DataConfig controls where local ALAYA data lives.
type DataConfig struct {
	Directory string `yaml:"directory"`
}

// StorageConfig controls the local persistence layer.
type StorageConfig struct {
	Driver      string `yaml:"driver"`
	Path        string `yaml:"path"`
	BusyTimeout int    `yaml:"busy_timeout"` // milliseconds
}

// RuntimeConfig controls default context projection limits.
type RuntimeConfig struct {
	// MaxContextItems caps the total projected items across Memories,
	// Knowledge and Seeds in one context build; 0 uses built-in behavior (no
	// additional total cap beyond per-section limits).
	MaxContextItems int `yaml:"max_context_items"`
	// MaxContextTokens is the default projected text budget. Token budgets
	// are conservatively enforced as rune budgets (every token spans at least
	// one rune); 0 uses the built-in 4000-rune fallback.
	MaxContextTokens int `yaml:"max_context_tokens"`
}

// CaptureConfig controls what lifecycle data is captured and how long raw
// provider payloads are kept.
type CaptureConfig struct {
	Events      bool `yaml:"events"`
	ToolDetails bool `yaml:"tool_details"`
	RawPayloads bool `yaml:"raw_payloads"`
	// RetentionDays clears stored raw_event payloads on events created more
	// than this many days ago during ingestion. Normalized events and
	// provenance are never deleted; 0 disables automatic deletion.
	RetentionDays int `yaml:"retention_days"`
}

// GovernanceConfig controls which cognitive changes require explicit approval.
type GovernanceConfig struct {
	// RequireSeedApproval must be true: explicit Seed adoption approval is
	// mandatory and automatic adoption is not supported.
	RequireSeedApproval bool `yaml:"require_seed_approval"`
	// RequireKnowledgeReview restricts default Knowledge retrieval and context
	// projection to validated Knowledge when true; explicit status filters
	// still apply.
	RequireKnowledgeReview bool `yaml:"require_knowledge_review"`
}

// LoggingConfig controls structured logging.
type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

// Default returns the built-in defaults. Data.Directory and Storage.Path are
// intentionally empty until Load resolves them into absolute paths.
func Default() Config {
	return Config{
		Version: CurrentVersion,
		Storage: StorageConfig{
			Driver:      DriverSQLite,
			BusyTimeout: 5000,
		},
		Runtime: RuntimeConfig{
			MaxContextItems:  20,
			MaxContextTokens: 8000,
		},
		Capture: CaptureConfig{
			Events:      true,
			ToolDetails: false,
			RawPayloads: false,
		},
		Governance: GovernanceConfig{
			RequireSeedApproval:    true,
			RequireKnowledgeReview: false,
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: FormatText,
		},
	}
}

// LoadOptions carries command-line flags and injectable environment hooks.
type LoadOptions struct {
	Home       string // --home flag value
	ConfigFile string // --config flag value

	LookupEnv     func(string) (string, bool)
	GOOS          string
	UserHomeDir   func() (string, error)
	UserConfigDir func() (string, error)
}

func (o LoadOptions) withDefaults() LoadOptions {
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.LookupEnv == nil {
		o.LookupEnv = os.LookupEnv
	}
	if o.UserHomeDir == nil {
		o.UserHomeDir = os.UserHomeDir
	}
	if o.UserConfigDir == nil {
		o.UserConfigDir = os.UserConfigDir
	}
	return o
}

// Loaded is the effective configuration plus resolution metadata.
type Loaded struct {
	Config           Config
	ConfigFile       string
	ConfigFileExists bool
	ConfigFileSource Source
	DataDirSource    Source
}

// ValidationError lists every configuration problem found, so the user can fix
// them in one pass.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid configuration: " + strings.Join(e.Problems, "; ")
}

// DefaultDataDir returns the platform-specific default data directory:
// %AppData%\alaya on Windows and ~/.alaya elsewhere.
func DefaultDataDir(goos string, userHomeDir, userConfigDir func() (string, error)) (string, error) {
	if goos == "windows" {
		dir, err := userConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve default data directory: %w", err)
		}
		if strings.TrimSpace(dir) == "" {
			return "", errors.New("resolve default data directory: user config directory is empty")
		}
		return filepath.Join(dir, "alaya"), nil
	}
	home, err := userHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve default data directory: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return "", errors.New("resolve default data directory: home directory is empty")
	}
	return filepath.Join(home, ".alaya"), nil
}

// Load resolves the configuration file, applies flag/environment overrides,
// resolves paths to absolute form and validates the result.
func Load(opts LoadOptions) (*Loaded, error) {
	o := opts.withDefaults()

	defaultDir, err := DefaultDataDir(o.GOOS, o.UserHomeDir, o.UserConfigDir)
	if err != nil {
		return nil, err
	}

	flagHome := strings.TrimSpace(o.Home)
	envHome, envHomeSet := lookupEnv(o, "ALAYA_HOME")
	envHome = strings.TrimSpace(envHome)

	// The config file is located using the flag/env data directory when given,
	// otherwise the OS default. A data.directory inside the file cannot relocate
	// the file that defines it.
	baseDir := defaultDir
	switch {
	case flagHome != "":
		baseDir = flagHome
	case envHomeSet && envHome != "":
		baseDir = envHome
	}
	baseDir, err = resolvePath(baseDir, "", o.UserHomeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve data directory %q: %w", baseDir, err)
	}

	cfgFile := strings.TrimSpace(o.ConfigFile)
	cfgFileSource := SourceFlag
	if cfgFile == "" {
		if envCfg, ok := lookupEnv(o, "ALAYA_CONFIG"); ok && strings.TrimSpace(envCfg) != "" {
			cfgFile = strings.TrimSpace(envCfg)
			cfgFileSource = SourceEnv
		} else {
			cfgFile = filepath.Join(baseDir, "config.yaml")
			cfgFileSource = SourceDefault
		}
	}
	cfgFile, err = resolvePath(cfgFile, "", o.UserHomeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve config file path %q: %w", cfgFile, err)
	}

	cfg := Default()
	cfgExists := false
	data, readErr := os.ReadFile(cfgFile)
	switch {
	case readErr == nil:
		cfgExists = true
		if err := decodeStrict(data, &cfg); err != nil {
			return nil, fmt.Errorf("load config %s: %w", cfgFile, err)
		}
	case errors.Is(readErr, fs.ErrNotExist):
		// Missing config file is fine; defaults plus env overrides apply.
	default:
		return nil, fmt.Errorf("load config %s: %w", cfgFile, readErr)
	}

	dataDir := defaultDir
	dirSource := SourceDefault
	switch {
	case flagHome != "":
		dataDir = baseDir
		dirSource = SourceFlag
	case envHomeSet && envHome != "":
		dataDir = baseDir
		dirSource = SourceEnv
	case strings.TrimSpace(cfg.Data.Directory) != "":
		dataDir, err = resolvePath(cfg.Data.Directory, filepath.Dir(cfgFile), o.UserHomeDir)
		if err != nil {
			return nil, fmt.Errorf("resolve data.directory %q in %s: %w", cfg.Data.Directory, cfgFile, err)
		}
		dirSource = SourceConfig
	}
	cfg.Data.Directory = dataDir

	if strings.TrimSpace(cfg.Storage.Path) == "" {
		cfg.Storage.Path = filepath.Join(dataDir, "alaya.db")
	} else {
		cfg.Storage.Path, err = resolvePath(cfg.Storage.Path, dataDir, o.UserHomeDir)
		if err != nil {
			return nil, fmt.Errorf("resolve storage.path %q in %s: %w", cfg.Storage.Path, cfgFile, err)
		}
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", cfgFile, err)
	}

	return &Loaded{
		Config:           cfg,
		ConfigFile:       cfgFile,
		ConfigFileExists: cfgExists,
		ConfigFileSource: cfgFileSource,
		DataDirSource:    dirSource,
	}, nil
}

func lookupEnv(o LoadOptions, key string) (string, bool) {
	if o.LookupEnv == nil {
		return "", false
	}
	return o.LookupEnv(key)
}

// decodeStrict rejects unknown keys and malformed YAML so typos fail loudly.
func decodeStrict(data []byte, cfg *Config) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("parse yaml: %w", err)
	}
	// A configuration file must contain exactly one YAML document. A trailing
	// document separator with no content is tolerated; any further document is
	// rejected rather than silently ignored.
	for {
		var doc yaml.Node
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("parse yaml: %w", err)
		}
		if isEmptyYAMLDocument(&doc) {
			continue // empty trailing document (e.g. trailing "---" separator)
		}
		return errors.New("parse yaml: multiple YAML documents are not supported")
	}
}

// isEmptyYAMLDocument reports whether a decoded document contains no value
// (for example a trailing "---" separator or a comment-only trailing section).
func isEmptyYAMLDocument(doc *yaml.Node) bool {
	if doc.Kind == 0 {
		return true
	}
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			return true
		}
		if len(doc.Content) == 1 {
			child := doc.Content[0]
			return child.Kind == yaml.ScalarNode && child.Tag == "!!null" && child.Value == ""
		}
	}
	return false
}

// resolvePath expands a leading "~", resolves relative paths against base
// (or the current working directory when base is empty) and cleans the result.
func resolvePath(p, base string, userHomeDir func() (string, error)) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("path is empty")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "~\\") {
		home, err := userHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if strings.TrimSpace(home) == "" {
			return "", errors.New("home directory is empty")
		}
		rest := strings.TrimLeft(p[1:], "/\\")
		if rest == "" {
			p = home
		} else {
			p = filepath.Join(home, rest)
		}
	}
	if !filepath.IsAbs(p) {
		if base == "" {
			abs, err := filepath.Abs(p)
			if err != nil {
				return "", err
			}
			p = abs
		} else {
			p = filepath.Join(base, p)
		}
	}
	return filepath.Clean(p), nil
}

// Validate checks every constraint and reports all problems at once.
func (c Config) Validate() error {
	var problems []string
	if c.Version != CurrentVersion {
		problems = append(problems, fmt.Sprintf("version: unsupported config version %d (supported: %d)", c.Version, CurrentVersion))
	}
	if strings.TrimSpace(c.Data.Directory) == "" {
		problems = append(problems, "data.directory: must not be empty")
	}
	if c.Storage.Driver != DriverSQLite {
		problems = append(problems, fmt.Sprintf("storage.driver: unsupported driver %q (supported: %q)", c.Storage.Driver, DriverSQLite))
	}
	if strings.TrimSpace(c.Storage.Path) == "" {
		problems = append(problems, "storage.path: must not be empty")
	}
	if c.Storage.BusyTimeout < 0 {
		problems = append(problems, fmt.Sprintf("storage.busy_timeout: must be >= 0 milliseconds, got %d", c.Storage.BusyTimeout))
	}
	if c.Runtime.MaxContextItems < 0 {
		problems = append(problems, fmt.Sprintf("runtime.max_context_items: must be >= 0 (0 uses built-in defaults), got %d", c.Runtime.MaxContextItems))
	}
	if c.Runtime.MaxContextTokens < 0 {
		problems = append(problems, fmt.Sprintf("runtime.max_context_tokens: must be >= 0 (0 uses built-in defaults), got %d", c.Runtime.MaxContextTokens))
	}
	if c.Capture.RetentionDays < 0 {
		problems = append(problems, fmt.Sprintf("capture.retention_days: must be >= 0 (0 means no automatic deletion), got %d", c.Capture.RetentionDays))
	}
	if !c.Governance.RequireSeedApproval {
		problems = append(problems, "governance.require_seed_approval: must be true (explicit Seed adoption approval is required; automatic adoption is not supported)")
	}
	switch c.Logging.Level {
	case "debug", "info", "warn", "error":
	default:
		problems = append(problems, fmt.Sprintf("logging.level: unsupported level %q (supported: debug, info, warn, error)", c.Logging.Level))
	}
	switch c.Logging.Format {
	case FormatText, FormatJSON:
	default:
		problems = append(problems, fmt.Sprintf("logging.format: unsupported format %q (supported: text, json)", c.Logging.Format))
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

// Template returns the configuration persisted by "alaya init". Paths that
// live under the user's home directory are written with "~" so the file stays
// stable; storage.path is stored relative to the data directory.
func Template(cfg Config, homeDir string) Config {
	t := cfg
	t.Version = CurrentVersion
	t.Storage.Driver = DriverSQLite
	t.Storage.Path = "alaya.db"
	if runtime.GOOS != "windows" && strings.TrimSpace(homeDir) != "" {
		rel, err := filepath.Rel(homeDir, cfg.Data.Directory)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Data.Directory = filepath.Join("~", rel)
		}
	}
	return t
}

func renderFile(cfg Config) ([]byte, error) {
	body, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("encode config: %w", err)
	}
	header := "# ALAYA configuration (version 1)\n" +
		"# Generated by alaya init. Unknown keys are rejected on load.\n"
	return append([]byte(header), body...), nil
}

// WriteFile atomically writes (or replaces) the configuration file, creating
// parent directories as needed.
func WriteFile(path string, cfg Config) error {
	content, err := renderFile(cfg)
	if err != nil {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml.tmp")
	if err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(content); err != nil {
		cleanup()
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		cleanup()
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

// CreateNew writes the configuration to path only if path does not already
// exist. It returns created=true when this call created the file and false
// when another caller or process created it first. The complete content is
// written to a temporary file before being published, so concurrent callers
// never observe a partially written config.yaml and an existing file is
// never overwritten.
func CreateNew(path string, cfg Config) (created bool, err error) {
	content, err := renderFile(cfg)
	if err != nil {
		return false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, fmt.Errorf("create config directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml.tmp")
	if err != nil {
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	tmpName := tmp.Name()
	removeTmp := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		removeTmp()
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		_ = tmp.Close()
		removeTmp()
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		removeTmp()
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	defer removeTmp()

	// Publish atomically without clobbering a concurrently created file.
	linkErr := os.Link(tmpName, path)
	if linkErr == nil {
		return true, nil
	}
	if errors.Is(linkErr, fs.ErrExist) || os.IsExist(linkErr) {
		return false, nil
	}
	// Filesystems without hard-link support: fall back to an exclusive create.
	f, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(openErr, fs.ErrExist) || os.IsExist(openErr) {
		return false, nil
	}
	if openErr != nil {
		return false, fmt.Errorf("write config %s: %w", path, openErr)
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return false, fmt.Errorf("write config %s: %w", path, err)
	}
	return true, nil
}
