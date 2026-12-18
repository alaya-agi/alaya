package cli

import (
	"errors"
	"fmt"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/application/backup"
	"github.com/spf13/cobra"
)

func newBackupCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Create and restore SQLite database backups",
		Long: "backup creates consistent SQLite snapshots with VACUUM INTO and restores\n" +
			"backups explicitly. A restored database is verified before success is\n" +
			"reported, and an existing database is only replaced with --replace.",
	}
	cmd.AddCommand(newBackupCreateCmd(e), newBackupRestoreCmd(e))
	return cmd
}

func newBackupCreateCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "create",
		Short: "Create a consistent database backup under <data directory>/backups",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			rt, err := e.openExistingRuntime(ctx)
			if err != nil {
				return err
			}
			svc, err := rt.Backups(e.migrationsFS())
			if err != nil {
				_ = rt.Close()
				return err
			}
			res, createErr := svc.Create(ctx)
			closeErr := rt.Close()
			if createErr != nil {
				return createErr
			}
			if closeErr != nil {
				return closeErr
			}
			out := e.out()
			fmt.Fprintln(out, "Backup created")
			fmt.Fprintf(out, "  file:           %s\n", res.Path)
			fmt.Fprintf(out, "  schema version: %d (up to date)\n", res.Info.SchemaVersion)
			fmt.Fprintf(out, "  size:           %s\n", humanBytes(res.Info.SizeBytes))
			fmt.Fprintln(out, "  integrity:      ok")
			return nil
		},
	}
}

func newBackupRestoreCmd(e *env) *cobra.Command {
	var replace bool
	cmd := &cobra.Command{
		Use:   "restore <file>",
		Short: "Restore the database from a backup file",
		Long: "restore validates <file> read-only, applies pending migrations to a staged\n" +
			"copy, verifies it and installs the result atomically.\n\n" +
			"An existing database is never overwritten unless --replace is passed.\n" +
			"Stop every ALAYA process that has the target database open before\n" +
			"restoring. Without --replace the install is a single exclusive atomic\n" +
			"operation; if the filesystem cannot guarantee that (for example hard\n" +
			"links are unsupported) restore fails explicitly instead of falling back\n" +
			"to an overwrite-capable rename.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			loaded, logger, err := e.loadAndLog()
			if err != nil {
				return err
			}
			// The target database is deliberately not opened here: restore
			// replaces the file on disk and verifies it afterwards.
			rt := app.New(loaded, logger)
			svc, err := rt.Backups(e.migrationsFS())
			if err != nil {
				return err
			}
			res, err := svc.Restore(ctx, args[0], replace)
			if err != nil {
				if errors.Is(err, backup.ErrTargetExists) {
					return fmt.Errorf("%w\nhint: pass --replace to overwrite the existing database (consider running \"alaya backup create\" first)", err)
				}
				if errors.Is(err, backup.ErrExclusiveInstallUnsupported) {
					return fmt.Errorf("%w\nhint: this filesystem cannot install the database atomically without overwriting; stop other ALAYA processes and pass --replace, or restore to a different path", err)
				}
				return err
			}
			out := e.out()
			fmt.Fprintln(out, "Backup restored")
			fmt.Fprintf(out, "  source:         %s\n", res.Source.Path)
			fmt.Fprintf(out, "  database:       %s\n", res.Database.Path)
			if res.Source.SchemaVersion != res.Database.SchemaVersion {
				fmt.Fprintf(out, "  schema:         upgraded from version %d to version %d\n", res.Source.SchemaVersion, res.Database.SchemaVersion)
			} else {
				fmt.Fprintf(out, "  schema:         version %d (up to date)\n", res.Database.SchemaVersion)
			}
			fmt.Fprintf(out, "  size:           %s\n", humanBytes(res.Database.SizeBytes))
			fmt.Fprintln(out, "  integrity:      ok")
			if res.Replaced {
				fmt.Fprintln(out, "  replaced:       existing database replaced")
			} else {
				fmt.Fprintln(out, "  replaced:       no (database did not exist)")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&replace, "replace", false, "overwrite an existing database")
	return cmd
}
