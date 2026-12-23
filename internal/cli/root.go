// Package cli implements the alaya command-line interface. Handlers stay thin:
// configuration, storage and lifecycle work live in the packages they call.
package cli

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/logging"
	"github.com/alaya-agi/alaya/migrations"
	"github.com/spf13/cobra"
)

// Options customizes a root command. Zero values select production behavior
// (stdout/stderr, process environment, embedded migrations).
type Options struct {
	Out       io.Writer
	Err       io.Writer
	In        io.Reader
	LookupEnv func(string) (string, bool)

	// Migrations overrides the embedded migration filesystem (tests).
	Migrations fs.FS

	// Hooks passed through to config.Load (tests).
	GOOS          string
	UserHomeDir   func() (string, error)
	UserConfigDir func() (string, error)
}

type env struct {
	opts       Options
	home       string
	configFile string
}

func (e *env) out() io.Writer {
	if e.opts.Out != nil {
		return e.opts.Out
	}
	return os.Stdout
}

func (e *env) errOut() io.Writer {
	if e.opts.Err != nil {
		return e.opts.Err
	}
	return os.Stderr
}

func (e *env) in() io.Reader {
	if e.opts.In != nil {
		return e.opts.In
	}
	return os.Stdin
}

func (e *env) migrationsFS() fs.FS {
	if e.opts.Migrations != nil {
		return e.opts.Migrations
	}
	return migrations.FS
}

func (e *env) userHomeDir() (string, error) {
	if e.opts.UserHomeDir != nil {
		return e.opts.UserHomeDir()
	}
	return os.UserHomeDir()
}

// lookupEnv reads key from the injected environment lookup, falling back to
// the process environment like config.Load does.
func (e *env) lookupEnv(key string) string {
	lookup := e.opts.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	value, _ := lookup(key)
	return strings.TrimSpace(value)
}

func (e *env) loadConfig() (*config.Loaded, error) {
	return config.Load(config.LoadOptions{
		Home:          e.home,
		ConfigFile:    e.configFile,
		LookupEnv:     e.opts.LookupEnv,
		GOOS:          e.opts.GOOS,
		UserHomeDir:   e.opts.UserHomeDir,
		UserConfigDir: e.opts.UserConfigDir,
	})
}

// logFileName is the structured log file inside <data dir>/logs.
const logFileName = "alaya.log"

// newLogger builds the structured logger for <data dir>/logs/alaya.log.
// Uninitialized data directories are never created just to log: when the data
// directory does not exist (or the logs directory cannot be created), records
// are discarded and only command output is shown.
func (e *env) newLogger(loaded *config.Loaded) (*slog.Logger, error) {
	cfg := loaded.Config
	if info, err := os.Stat(cfg.Data.Directory); err != nil || !info.IsDir() {
		return logging.New(cfg.Logging, io.Discard)
	}
	logDir := filepath.Join(cfg.Data.Directory, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return logging.New(cfg.Logging, io.Discard)
	}
	return logging.NewFile(cfg.Logging, filepath.Join(logDir, logFileName))
}

// Execute runs the CLI with production defaults and the given context. The
// context is cancelled on SIGINT/SIGTERM by the caller.
func Execute(ctx context.Context) error {
	return NewRootCommand(Options{}).ExecuteContext(ctx)
}

// NewRootCommand builds the alaya command tree.
func NewRootCommand(opts Options) *cobra.Command {
	e := &env{opts: opts}
	root := &cobra.Command{
		Use:   "alaya",
		Short: "ALAYA — the cognitive layer for AI Agents",
		Long: "ALAYA is a local-first cognitive layer for AI Agents.\n\n" +
			"Phase 1 provides local initialization, configuration, database migrations\n" +
			"and environment/database diagnostics. Phase 2 adds the core domain\n" +
			"(agents, sessions, tasks, lifecycle events), inspection commands and\n" +
			"database backup/restore. Phase 3 adds the cognitive state layer\n" +
			"(experiences, memories, knowledge, Seeds), proposal review and Seed\n" +
			"inspection. Phase 4 adds retrieval, context projection and Seed\n" +
			"activation recording. Phase 5 adds the MCP server over stdio. Phase 6 adds\n" +
			"Claude Code and Codex lifecycle hook capture (alaya hook) and the Agent Skill.\n" +
			"Phase 7 adds the cognitive learning loop: evaluation proposals and records,\n" +
			"governed Seed adoption/rejection/retirement and the Task A -> Task B workflow.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(e.out())
	root.SetErr(e.errOut())
	root.PersistentFlags().StringVar(&e.home, "home", "", "override the ALAYA data directory (default: platform user data directory or $ALAYA_HOME)")
	root.PersistentFlags().StringVar(&e.configFile, "config", "", "use this configuration file (default: $ALAYA_CONFIG or <data directory>/config.yaml)")
	root.AddCommand(
		newVersionCmd(e),
		newInitCmd(e),
		newStatusCmd(e),
		newDoctorCmd(e),
		newConfigCmd(e),
		newAgentCmd(e),
		newSessionCmd(e),
		newTaskCmd(e),
		newEventCmd(e),
		newProposalCmd(e),
		newSeedCmd(e),
		newMemoryCmd(e),
		newKnowledgeCmd(e),
		newContextCmd(e),
		newActivationCmd(e),
		newEvaluationCmd(e),
		newServeCmd(e),
		newHookCmd(e),
		newInstallCmd(e),
		newBackupCmd(e),
	)
	return root
}
