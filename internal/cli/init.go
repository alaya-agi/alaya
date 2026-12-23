package cli

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/spf13/cobra"
)

func newInitCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Initialize the local ALAYA data directory, configuration and database",
		Long: "init creates the ALAYA data directory layout (data, logs, backups, skills),\n" +
			"writes a default config.yaml when none exists, creates the SQLite database\n" +
			"and applies all pending migrations.\n\n" +
			"It is safe to run repeatedly: existing configuration and data are kept.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			loaded, err := e.loadConfig()
			if err != nil {
				return err
			}
			cfg := loaded.Config

			dataDir := cfg.Data.Directory
			for _, dir := range []string{
				dataDir,
				filepath.Join(dataDir, "logs"),
				filepath.Join(dataDir, "backups"),
				filepath.Join(dataDir, "skills"),
			} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					return fmt.Errorf("create directory %s: %w (check permissions or pass --home to a writable directory)", dir, err)
				}
			}

			logger, err := e.newLogger(loaded)
			if err != nil {
				return err
			}

			configCreated := false
			if !loaded.ConfigFileExists {
				homeDir, _ := e.userHomeDir()
				template := config.Template(cfg, homeDir)
				created, err := config.CreateNew(loaded.ConfigFile, template)
				if err != nil {
					return fmt.Errorf("write default config: %w", err)
				}
				configCreated = created
				if created {
					logger.Info("configuration created", "path", loaded.ConfigFile)
				} else {
					logger.Info("configuration kept", "path", loaded.ConfigFile)
				}
			} else {
				logger.Info("configuration kept", "path", loaded.ConfigFile)
			}

			res, instanceID, initializedAt, err := initDatabase(ctx, cfg, loaded, logger, e.migrationsFS())
			if err != nil {
				return err
			}

			configState := "existing, unchanged"
			if configCreated {
				configState = "created"
			}
			migrationState := "up to date"
			switch {
			case len(res.Applied) > 0:
				migrationState = fmt.Sprintf("applied %d", len(res.Applied))
			case res.Skipped > 0:
				migrationState = fmt.Sprintf("up to date (%d already applied)", res.Skipped)
			}

			out := e.out()
			fmt.Fprintln(out, "ALAYA initialized")
			fmt.Fprintf(out, "  data directory: %s\n", cfg.Data.Directory)
			fmt.Fprintf(out, "  config file:    %s (%s)\n", loaded.ConfigFile, configState)
			fmt.Fprintf(out, "  database:       %s\n", cfg.Storage.Path)
			fmt.Fprintf(out, "  schema:         version %d (%s)\n", res.SchemaVersion, migrationState)
			fmt.Fprintf(out, "  instance id:    %s\n", instanceID)
			fmt.Fprintf(out, "  initialized at: %s\n", initializedAt.Format(time.RFC3339))
			return nil
		},
	}
}

// initDatabase opens the database, applies migrations and ensures instance
// metadata. Concurrent first-time initialization can leave an individual
// connection read-only while another process is setting up the fresh file, so
// transient initialization errors retry with a fresh connection within the
// configured busy timeout.
func initDatabase(ctx context.Context, cfg config.Config, loaded *config.Loaded, logger *slog.Logger, fsys fs.FS) (sqlite.ApplyResult, string, time.Time, error) {
	timeout := time.Duration(cfg.Storage.BusyTimeout) * time.Millisecond
	deadline := time.Now().Add(timeout)
	backoff := 10 * time.Millisecond
	for {
		rt := app.New(loaded, logger)
		var (
			res           sqlite.ApplyResult
			instanceID    string
			initializedAt time.Time
			err           error
		)
		if openErr := rt.OpenDatabase(ctx, true); openErr != nil {
			err = openErr
		} else {
			res, err = sqlite.Apply(ctx, rt.DB(), fsys, logger)
			if err == nil {
				instanceID, initializedAt, _, err = sqlite.EnsureInstance(ctx, rt.DB(), time.Now().UTC())
			}
		}
		closeErr := rt.Close()
		if err == nil {
			err = closeErr
		} else if closeErr != nil {
			// Keep the initialization error; Close failure is secondary.
			logger.Warn("database close failed during init retry", "error", closeErr)
		}
		if err == nil {
			return res, instanceID, initializedAt, nil
		}
		if timeout <= 0 || !sqlite.IsTransientInitError(err) || !time.Now().Before(deadline) {
			return res, instanceID, initializedAt, err
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return res, instanceID, initializedAt, ctx.Err()
		case <-timer.C:
		}
		if backoff < 200*time.Millisecond {
			backoff *= 2
			if backoff > 200*time.Millisecond {
				backoff = 200 * time.Millisecond
			}
		}
	}
}
