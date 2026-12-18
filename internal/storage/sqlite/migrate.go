package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const migrationsTable = "schema_migrations"

var migrationFilePattern = regexp.MustCompile(`^(\d{4})_([a-z0-9][a-z0-9_]*)\.sql$`)

// Migration is one parsed, immutable SQL migration file.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

// AppliedMigration is a row recorded in schema_migrations.
type AppliedMigration struct {
	Version   int
	Name      string
	Checksum  string
	AppliedAt time.Time
}

// MigrationStatus describes the schema version of a database relative to the
// migrations embedded in the running binary. Computing status never mutates
// the database.
type MigrationStatus struct {
	CurrentVersion int
	LatestVersion  int
	Applied        []AppliedMigration
	Pending        []Migration
}

// ApplyResult reports what Apply did.
type ApplyResult struct {
	Applied       []Migration
	Skipped       int
	SchemaVersion int
}

// LoadMigrations parses and orders every NNNN_name.sql file in fsys.
func LoadMigrations(fsys fs.FS) ([]Migration, error) {
	if fsys == nil {
		return nil, errors.New("migrations filesystem is nil")
	}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	seen := make(map[int]string)
	var out []Migration
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		filename := entry.Name()
		match := migrationFilePattern.FindStringSubmatch(filename)
		if match == nil {
			return nil, fmt.Errorf("migration file %q does not match NNNN_name.sql", filename)
		}
		version, err := strconv.Atoi(match[1])
		if err != nil || version <= 0 {
			return nil, fmt.Errorf("migration file %q has an invalid version (must be 0001-9999)", filename)
		}
		if previous, dup := seen[version]; dup {
			return nil, fmt.Errorf("duplicate migration version %d: %s and %s", version, previous, filename)
		}
		seen[version] = filename

		body, err := fs.ReadFile(fsys, filename)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", filename, err)
		}
		if strings.TrimSpace(string(body)) == "" {
			return nil, fmt.Errorf("migration %s is empty", filename)
		}
		sum := sha256.Sum256(body)
		out = append(out, Migration{
			Version:  version,
			Name:     match[2],
			SQL:      string(body),
			Checksum: hex.EncodeToString(sum[:]),
		})
	}
	if len(out) == 0 {
		return nil, errors.New("no migrations found")
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Status compares the database with the migrations known to this build.
// It fails if an applied migration's checksum no longer matches (a released
// migration was edited) or if the database is newer than this build supports.
func Status(ctx context.Context, db *sql.DB, fsys fs.FS) (MigrationStatus, error) {
	migs, err := LoadMigrations(fsys)
	if err != nil {
		return MigrationStatus{}, err
	}
	applied, err := readApplied(ctx, db)
	if err != nil {
		return MigrationStatus{}, err
	}
	return buildStatus(migs, applied)
}

// Apply runs every pending migration in its own transaction and records it in
// schema_migrations. It is idempotent and safe to call concurrently: each
// migration re-checks schema_migrations after acquiring the write lock.
func Apply(ctx context.Context, db *sql.DB, fsys fs.FS, logger *slog.Logger) (ApplyResult, error) {
	migs, err := LoadMigrations(fsys)
	if err != nil {
		return ApplyResult{}, err
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if err := ensureMigrationsTable(ctx, db); err != nil {
		return ApplyResult{}, err
	}
	applied, err := readApplied(ctx, db)
	if err != nil {
		return ApplyResult{}, err
	}
	status, err := buildStatus(migs, applied)
	if err != nil {
		return ApplyResult{}, err
	}

	result := ApplyResult{SchemaVersion: status.CurrentVersion}
	for _, m := range status.Pending {
		appliedNow, err := applyOne(ctx, db, m)
		if err != nil {
			return result, fmt.Errorf("apply migration %04d_%s: %w", m.Version, m.Name, err)
		}
		if !appliedNow {
			// Another process applied this migration concurrently; applyOne
			// already verified its checksum.
			result.Skipped++
			if m.Version > result.SchemaVersion {
				result.SchemaVersion = m.Version
			}
			continue
		}
		result.Applied = append(result.Applied, m)
		result.SchemaVersion = m.Version
		logger.Info("migration applied", "version", m.Version, "name", m.Name)
	}
	return result, nil
}

func buildStatus(migs []Migration, applied []AppliedMigration) (MigrationStatus, error) {
	status := MigrationStatus{LatestVersion: migs[len(migs)-1].Version, Applied: applied}
	known := make(map[int]Migration, len(migs))
	for _, m := range migs {
		known[m.Version] = m
	}
	appliedSet := make(map[int]bool, len(applied))
	for _, a := range applied {
		m, ok := known[a.Version]
		if !ok {
			return MigrationStatus{}, fmt.Errorf("database schema version %d (%s) is newer than this build supports (latest: %d); upgrade alaya", a.Version, a.Name, status.LatestVersion)
		}
		if m.Checksum != a.Checksum {
			return MigrationStatus{}, fmt.Errorf("migration %04d_%s was modified after it was applied (checksum mismatch); applied migrations are immutable", a.Version, m.Name)
		}
		appliedSet[a.Version] = true
		if a.Version > status.CurrentVersion {
			status.CurrentVersion = a.Version
		}
	}
	for _, m := range migs {
		if !appliedSet[m.Version] {
			status.Pending = append(status.Pending, m)
		}
	}
	return status, nil
}

func applyOne(ctx context.Context, db *sql.DB, m Migration) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var checksum string
	err = tx.QueryRowContext(ctx, `SELECT checksum FROM schema_migrations WHERE version = ?`, m.Version).Scan(&checksum)
	switch {
	case err == nil:
		if checksum != m.Checksum {
			return false, fmt.Errorf("migration %04d_%s was modified after it was applied (checksum mismatch); applied migrations are immutable", m.Version, m.Name)
		}
		return false, nil
	case !errors.Is(err, sql.ErrNoRows):
		return false, err
	}

	if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)`,
		m.Version, m.Name, m.Checksum, time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

const createMigrationsTableSQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    INTEGER PRIMARY KEY,
	name       TEXT NOT NULL,
	checksum   TEXT NOT NULL,
	applied_at TEXT NOT NULL
)`

func ensureMigrationsTable(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, createMigrationsTableSQL); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}
	return nil
}

func readApplied(ctx context.Context, db *sql.DB) ([]AppliedMigration, error) {
	exists, err := tableExists(ctx, db, migrationsTable)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT version, name, checksum, applied_at FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	defer rows.Close()

	var out []AppliedMigration
	for rows.Next() {
		var a AppliedMigration
		var appliedAt string
		if err := rows.Scan(&a.Version, &a.Name, &a.Checksum, &appliedAt); err != nil {
			return nil, fmt.Errorf("read schema_migrations: %w", err)
		}
		t, err := time.Parse(time.RFC3339Nano, appliedAt)
		if err != nil {
			return nil, fmt.Errorf("schema_migrations version %d has invalid applied_at %q: %w", a.Version, appliedAt, err)
		}
		a.AppliedAt = t
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	return out, nil
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count); err != nil {
		return false, fmt.Errorf("inspect sqlite schema: %w", err)
	}
	return count > 0, nil
}
