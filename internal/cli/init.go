package cli

import (
	"fmt"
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
			logger, err := e.newLogger(loaded)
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

			rt := app.New(loaded, logger)
			if err := rt.OpenDatabase(ctx, true); err != nil {
				return err
			}
			res, applyErr := sqlite.Apply(ctx, rt.DB(), e.migrationsFS(), logger)
			var instanceID string
			var initializedAt time.Time
			var metaErr error
			if applyErr == nil {
				instanceID, initializedAt, _, metaErr = sqlite.EnsureInstance(ctx, rt.DB(), time.Now().UTC())
			}
			closeErr := rt.Close()
			if applyErr != nil {
				return applyErr
			}
			if metaErr != nil {
				return metaErr
			}
			if closeErr != nil {
				return closeErr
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
