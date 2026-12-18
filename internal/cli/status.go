package cli

import (
	"errors"
	"fmt"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/buildinfo"
	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/spf13/cobra"
)

func newStatusCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Report ALAYA runtime and database status",
		Args:  cobra.NoArgs,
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
			out := e.out()

			fmt.Fprintln(out, "ALAYA status")
			fmt.Fprintf(out, "  version:        %s\n", buildinfo.Get().Version)
			fmt.Fprintf(out, "  data directory: %s (%s)\n", cfg.Data.Directory, loaded.DataDirSource)
			fmt.Fprintf(out, "  config file:    %s (%s)\n", loaded.ConfigFile, configFileState(loaded))

			rt := app.New(loaded, logger)
			if err := rt.OpenDatabase(ctx, false); err != nil {
				if errors.Is(err, sqlite.ErrNotExist) {
					fmt.Fprintf(out, "  database:       %s (not initialized)\n", cfg.Storage.Path)
					fmt.Fprintf(out, "\nRun \"alaya init\" to initialize ALAYA.\n")
					return nil
				}
				return err
			}

			probe, probeErr := sqlite.Inspect(ctx, rt.DB(), cfg.Storage.Path)
			mig, migErr := sqlite.Status(ctx, rt.DB(), e.migrationsFS())
			instanceID, initializedAt, hasInstance, metaErr := sqlite.ReadInstance(ctx, rt.DB())
			closeErr := rt.Close()
			if probeErr != nil {
				return probeErr
			}
			if migErr != nil {
				return migErr
			}
			if metaErr != nil {
				return metaErr
			}
			if closeErr != nil {
				return closeErr
			}

			fmt.Fprintf(out, "  database:       %s (ok, %s)\n", cfg.Storage.Path, humanBytes(probe.SizeBytes))
			fmt.Fprintf(out, "  sqlite:         %s (journal: %s, foreign keys: %s)\n", probe.SQLiteVersion, probe.JournalMode, onOff(probe.ForeignKeys))
			if len(mig.Pending) > 0 {
				fmt.Fprintf(out, "  schema:         version %d (%d pending; run \"alaya init\" to apply)\n", mig.CurrentVersion, len(mig.Pending))
			} else {
				fmt.Fprintf(out, "  schema:         version %d (up to date)\n", mig.CurrentVersion)
			}
			if hasInstance {
				fmt.Fprintf(out, "  instance:       %s (initialized %s)\n", instanceID, initializedAt.UTC().Format("2006-01-02T15:04:05Z"))
			}
			return nil
		},
	}
}

func configFileState(loaded *config.Loaded) string {
	if loaded.ConfigFileExists {
		return fmt.Sprintf("%s, loaded", loaded.ConfigFileSource)
	}
	return fmt.Sprintf("%s, not found; built-in defaults in use", loaded.ConfigFileSource)
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
