package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/buildinfo"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/spf13/cobra"
)

const (
	checkOK   = "ok"
	checkWarn = "warn"
	checkFail = "fail"
)

type doctorResult struct {
	status string
	name   string
	detail string
	hint   string
}

func newDoctorCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check ALAYA environment, configuration and database health",
		Long: "doctor validates configuration, data directory access, SQLite connectivity,\n" +
			"pragmas, integrity, migration state and runtime information.\n\n" +
			"It exits non-zero when any check fails.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			var results []doctorResult
			add := func(status, name, detail, hint string) {
				results = append(results, doctorResult{status: status, name: name, detail: detail, hint: hint})
			}

			loaded, err := e.loadConfig()
			if err != nil {
				add(checkFail, "config", err.Error(), "fix the configuration file, or choose another location with --config / --home")
				return e.finishDoctor(results)
			}
			cfg := loaded.Config
			if loaded.ConfigFileExists {
				add(checkOK, "config", fmt.Sprintf("loaded %s", loaded.ConfigFile), "")
			} else {
				add(checkWarn, "config", fmt.Sprintf("%s not found; built-in defaults in use", loaded.ConfigFile), "run \"alaya init\" to create a configuration file")
			}

			info := buildinfo.Get()
			add(checkOK, "runtime", fmt.Sprintf("%s/%s, %s", runtime.GOOS, runtime.GOARCH, info.GoVersion), "")

			if fi, statErr := os.Stat(cfg.Data.Directory); statErr != nil {
				if errors.Is(statErr, os.ErrNotExist) {
					add(checkFail, "data directory", fmt.Sprintf("%s does not exist", cfg.Data.Directory), "run \"alaya init\" to create the ALAYA data directory")
				} else {
					add(checkFail, "data directory", fmt.Sprintf("%s: %v", cfg.Data.Directory, statErr), "check directory permissions")
				}
			} else if !fi.IsDir() {
				add(checkFail, "data directory", fmt.Sprintf("%s is not a directory", cfg.Data.Directory), "choose another location with --home or data.directory")
			} else if writeErr := probeWritable(cfg.Data.Directory); writeErr != nil {
				add(checkFail, "data directory", fmt.Sprintf("%s is not writable: %v", cfg.Data.Directory, writeErr), "check directory permissions or use --home")
			} else {
				add(checkOK, "data directory", fmt.Sprintf("%s is writable", cfg.Data.Directory), "")
			}

			logger, err := e.newLogger(loaded)
			if err != nil {
				add(checkFail, "logging", err.Error(), "fix logging.level / logging.format in the configuration file")
				return e.finishDoctor(results)
			}
			rt := app.New(loaded, logger)
			if err := rt.OpenDatabase(ctx, false); err != nil {
				if errors.Is(err, ctx.Err()) && ctx.Err() != nil {
					return ctx.Err()
				}
				if errors.Is(err, sqlite.ErrNotExist) {
					add(checkFail, "database", fmt.Sprintf("%s does not exist", cfg.Storage.Path), "run \"alaya init\" to create and migrate the database")
				} else {
					add(checkFail, "database", err.Error(), "verify storage.path and file permissions")
				}
				return e.finishDoctor(results)
			}
			results = append(results, runDatabaseChecks(ctx, rt.DB(), cfg.Storage.Path, e.migrationsFS())...)
			if closeErr := rt.Close(); closeErr != nil {
				add(checkFail, "shutdown", closeErr.Error(), "check for processes or antivirus software holding the database file")
			}
			return e.finishDoctor(results)
		},
	}
}

func runDatabaseChecks(ctx context.Context, db *sql.DB, path string, fsys fs.FS) []doctorResult {
	var results []doctorResult
	add := func(status, name, detail, hint string) {
		results = append(results, doctorResult{status: status, name: name, detail: detail, hint: hint})
	}

	probe, err := sqlite.Inspect(ctx, db, path)
	if err != nil {
		add(checkFail, "database", err.Error(), "verify the database file is readable and not corrupted")
		return results
	}
	add(checkOK, "database", fmt.Sprintf("connected to %s (SQLite %s, %s)", path, probe.SQLiteVersion, humanBytes(probe.SizeBytes)), "")

	if probe.ForeignKeys {
		add(checkOK, "foreign keys", "enforced on this connection", "")
	} else {
		add(checkFail, "foreign keys", "PRAGMA foreign_keys is off", "indicates a driver/DSN problem; check storage.driver is sqlite")
	}
	if probe.JournalMode == "wal" {
		add(checkOK, "journal mode", "wal", "")
	} else {
		add(checkWarn, "journal mode", fmt.Sprintf("%q (expected \"wal\")", probe.JournalMode), "WAL may be unavailable on this filesystem; the database still works")
	}
	if probe.ForeignKeyViolations > 0 {
		add(checkFail, "referential integrity", fmt.Sprintf("%d foreign key violation(s)", probe.ForeignKeyViolations), "inspect data before continuing")
	} else {
		add(checkOK, "referential integrity", "no foreign key violations", "")
	}

	ok, messages, err := sqlite.IntegrityCheck(ctx, db)
	if err != nil {
		add(checkFail, "integrity", err.Error(), "restore the database from backups/ if the file is damaged")
	} else if !ok {
		detail := strings.Join(messages, "; ")
		if len(detail) > 300 {
			detail = detail[:300] + "..."
		}
		add(checkFail, "integrity", detail, "restore the database from backups/")
	} else {
		add(checkOK, "integrity", "ok", "")
	}

	status, err := sqlite.Status(ctx, db, fsys)
	if err != nil {
		add(checkFail, "migrations", err.Error(), "do not edit released migration files; upgrade alaya if the database is newer")
	} else if len(status.Pending) > 0 {
		add(checkFail, "migrations", fmt.Sprintf("schema version %d, %d pending (latest %d)", status.CurrentVersion, len(status.Pending), status.LatestVersion), "run \"alaya init\" to apply pending migrations")
	} else {
		add(checkOK, "migrations", fmt.Sprintf("schema version %d, up to date", status.CurrentVersion), "")
	}
	return results
}

func (e *env) finishDoctor(results []doctorResult) error {
	out := e.out()
	var okCount, warnCount, failCount int
	for _, r := range results {
		label := "[ OK ]"
		switch r.status {
		case checkWarn:
			warnCount++
			label = "[WARN]"
		case checkFail:
			failCount++
			label = "[FAIL]"
		default:
			okCount++
		}
		if _, err := fmt.Fprintf(out, "%s %s: %s\n", label, r.name, r.detail); err != nil {
			return err
		}
		if r.hint != "" {
			if _, err := fmt.Fprintf(out, "       hint: %s\n", r.hint); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintf(out, "\ndoctor: %d ok, %d warning(s), %d failed\n", okCount, warnCount, failCount); err != nil {
		return err
	}
	if failCount > 0 {
		return fmt.Errorf("doctor found %d failing check(s)", failCount)
	}
	return nil
}

func probeWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".alaya-doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if _, err := f.WriteString("ok"); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Remove(name)
}
