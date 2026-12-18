package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/application/backup"
)

// BackupEngine implements backup.Store for SQLite databases.
//
// Snapshots are produced with VACUUM INTO, which writes a consistent,
// single-file copy even while the source connection is open. Verification
// opens files read-only (mode=ro) so it never changes journal mode or content.
// Restore applies pending migrations to a staged copy, verifies that copy,
// and only then installs it atomically.
type BackupEngine struct {
	db          *sql.DB
	busyTimeout time.Duration
	migrations  fs.FS
	// linkFile installs a verified staged file exclusively. It is nil by
	// default (os.Link) and exists so tests can simulate filesystems where
	// hard links are unavailable.
	linkFile func(oldname, newname string) error
}

// NewBackupEngine creates a backup engine. db may be nil when only VerifyFile
// and RestoreFile are used (restore must not open the target database).
func NewBackupEngine(db *sql.DB, busyTimeout time.Duration, migrationsFS fs.FS) *BackupEngine {
	return &BackupEngine{db: db, busyTimeout: busyTimeout, migrations: migrationsFS}
}

// BackupTo writes a consistent snapshot of the open database to destination.
func (e *BackupEngine) BackupTo(ctx context.Context, destination string) error {
	if e.db == nil {
		return errors.New("sqlite: backup requires an open database")
	}
	dest := strings.TrimSpace(destination)
	if dest == "" {
		return errors.New("sqlite: backup destination is empty")
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return fmt.Errorf("sqlite: resolve backup destination %q: %w", dest, err)
	}
	if _, err := os.Stat(abs); err == nil {
		return fmt.Errorf("sqlite: backup destination %s already exists", abs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("sqlite: inspect backup destination %s: %w", abs, err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return fmt.Errorf("sqlite: create backup directory %s: %w", filepath.Dir(abs), err)
	}
	if _, err := e.db.ExecContext(ctx, `VACUUM INTO ?`, abs); err != nil {
		return fmt.Errorf("sqlite: backup into %s: %w", abs, err)
	}
	return nil
}

// VerifyFile opens path read-only and checks SQLite integrity, foreign keys,
// ALAYA migration history and schema version. It never mutates the file.
func (e *BackupEngine) VerifyFile(ctx context.Context, path string) (backup.FileInfo, error) {
	if e.migrations == nil {
		return backup.FileInfo{}, errors.New("sqlite: migrations filesystem is nil")
	}
	p := strings.TrimSpace(path)
	if p == "" {
		return backup.FileInfo{}, errors.New("sqlite: verify file path is empty")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return backup.FileInfo{}, fmt.Errorf("sqlite: resolve %q: %w", p, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return backup.FileInfo{}, fmt.Errorf("sqlite: file does not exist: %s", abs)
		}
		return backup.FileInfo{}, fmt.Errorf("sqlite: stat %s: %w", abs, err)
	}
	if info.IsDir() {
		return backup.FileInfo{}, fmt.Errorf("sqlite: %s is a directory", abs)
	}

	db, err := openReadOnly(ctx, abs, e.busyTimeout)
	if err != nil {
		return backup.FileInfo{}, err
	}
	defer func() { _ = db.Close() }()

	ok, messages, err := IntegrityCheck(ctx, db)
	if err != nil {
		return backup.FileInfo{}, fmt.Errorf("sqlite: verify %s: %w", abs, err)
	}
	if !ok {
		detail := strings.Join(messages, "; ")
		if detail == "" {
			detail = "unknown integrity failure"
		}
		return backup.FileInfo{}, fmt.Errorf("sqlite: integrity check failed for %s: %s", abs, detail)
	}

	violations, err := countRows(ctx, db, `PRAGMA foreign_key_check`)
	if err != nil {
		return backup.FileInfo{}, fmt.Errorf("sqlite: foreign_key_check failed for %s: %w", abs, err)
	}
	if violations > 0 {
		return backup.FileInfo{}, fmt.Errorf("sqlite: %s has %d foreign key violation(s)", abs, violations)
	}

	exists, err := tableExists(ctx, db, migrationsTable)
	if err != nil {
		return backup.FileInfo{}, err
	}
	if !exists {
		return backup.FileInfo{}, fmt.Errorf("sqlite: %s is not an ALAYA database (missing %s table)", abs, migrationsTable)
	}

	status, err := Status(ctx, db, e.migrations)
	if err != nil {
		return backup.FileInfo{}, err
	}
	return backup.FileInfo{
		Path:              abs,
		SchemaVersion:     status.CurrentVersion,
		LatestVersion:     status.LatestVersion,
		PendingMigrations: len(status.Pending),
		SizeBytes:         info.Size(),
	}, nil
}

// RestoreFile validates sourcePath, stages a copy next to targetPath, applies
// pending migrations, verifies the staged copy and installs it atomically.
// Any failure before installation leaves an existing target database and its
// sidecar files untouched.
//
// Without replace=true the installation is an atomic exclusive operation
// (hard link) that fails with backup.ErrTargetExists if the target appeared
// concurrently. There is deliberately no Stat+Rename fallback: rename replaces
// an existing destination and would reintroduce a TOCTOU overwrite race. If
// the filesystem cannot create hard links the restore fails explicitly with
// backup.ErrExclusiveInstallUnsupported.
//
// Restore is a maintenance operation: every ALAYA process (and any other
// process) that has the target database open must be stopped first. Replacing
// a database file that another process still has open leaves that process on
// the old file: on Windows the rename may fail outright, while on Unix it can
// succeed and the old process may continue writing stale WAL/SHM sidecars
// next to the restored database. The restored database is a single-file
// rollback-journal database; sidecars of the previous database are removed
// only after installation succeeds.
func (e *BackupEngine) RestoreFile(ctx context.Context, sourcePath, targetPath string, replace bool) (backup.RestoreResult, error) {
	if e.migrations == nil {
		return backup.RestoreResult{}, errors.New("sqlite: migrations filesystem is nil")
	}
	source := strings.TrimSpace(sourcePath)
	if source == "" {
		return backup.RestoreResult{}, errors.New("sqlite: backup file path is empty")
	}
	target := strings.TrimSpace(targetPath)
	if target == "" {
		return backup.RestoreResult{}, errors.New("sqlite: target database path is empty")
	}
	sourceAbs, err := filepath.Abs(source)
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: resolve backup path %q: %w", source, err)
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: resolve target path %q: %w", target, err)
	}

	// Explicit overwrite permission is required before touching anything.
	targetExisted := false
	if _, err := os.Stat(targetAbs); err == nil {
		targetExisted = true
		if !replace {
			return backup.RestoreResult{}, fmt.Errorf("%w: %s", backup.ErrTargetExists, targetAbs)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: inspect target database %s: %w", targetAbs, err)
	}

	// Installing a fresh database next to orphaned sidecar files would let
	// SQLite replay a stale WAL or hot journal against the restored file.
	// Refuse without touching anything; the operator must confirm no process
	// is using the sidecars and remove them first.
	if !targetExisted {
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			sidecar := targetAbs + suffix
			if _, err := os.Stat(sidecar); err == nil {
				return backup.RestoreResult{}, fmt.Errorf("sqlite: cannot restore %s: stale sidecar %s exists without a database file; confirm no ALAYA process is using it and remove it first", targetAbs, sidecar)
			} else if !errors.Is(err, os.ErrNotExist) {
				return backup.RestoreResult{}, fmt.Errorf("sqlite: inspect sidecar %s: %w", sidecar, err)
			}
		}
	}

	// Validate the backup file read-only before staging.
	sourceInfo, err := e.VerifyFile(ctx, sourceAbs)
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("verify backup: %w", err)
	}

	dir := filepath.Dir(targetAbs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: create database directory %s: %w", dir, err)
	}

	// Stage a copy in the target directory so installation is a same-volume
	// atomic rename/link.
	stagedFile, err := os.CreateTemp(dir, ".alaya-restore-*.db")
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: create staged database in %s: %w", dir, err)
	}
	stagedPath := stagedFile.Name()
	cleanup := func() {
		_ = os.Remove(stagedPath)
		_ = os.Remove(stagedPath + "-wal")
		_ = os.Remove(stagedPath + "-shm")
		_ = os.Remove(stagedPath + "-journal")
	}
	defer cleanup()

	src, err := os.Open(sourceAbs)
	if err != nil {
		_ = stagedFile.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: open backup %s: %w", sourceAbs, err)
	}
	_, copyErr := io.Copy(stagedFile, src)
	closeSrcErr := src.Close()
	if copyErr != nil {
		_ = stagedFile.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: copy backup %s: %w", sourceAbs, copyErr)
	}
	if closeSrcErr != nil {
		_ = stagedFile.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: close backup %s: %w", sourceAbs, closeSrcErr)
	}
	if err := stagedFile.Sync(); err != nil {
		_ = stagedFile.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: sync staged database: %w", err)
	}
	if err := stagedFile.Close(); err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: close staged database: %w", err)
	}

	// Apply any pending migrations to the staged copy and fold WAL back into a
	// single-file delete-journal database before installation.
	stagedDB, err := Open(ctx, Options{Path: stagedPath, BusyTimeout: e.busyTimeout, Create: false})
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: open staged database: %w", err)
	}
	if _, err := Apply(ctx, stagedDB, e.migrations, nil); err != nil {
		_ = stagedDB.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: migrate staged database: %w", err)
	}
	var journalMode string
	if err := stagedDB.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&journalMode); err != nil {
		_ = stagedDB.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: finalize staged database: %w", err)
	}
	if strings.ToLower(journalMode) != "delete" {
		_ = stagedDB.Close()
		return backup.RestoreResult{}, fmt.Errorf("sqlite: finalize staged database: journal mode is %q, want delete", journalMode)
	}
	if err := stagedDB.Close(); err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: close staged database: %w", err)
	}
	// The staged database is now self-contained; sidecars should already be
	// gone, but remove them if any remain.
	_ = os.Remove(stagedPath + "-wal")
	_ = os.Remove(stagedPath + "-shm")

	// Fully verify the staged copy before it replaces anything.
	stagedInfo, err := e.VerifyFile(ctx, stagedPath)
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: verify staged database: %w", err)
	}
	if stagedInfo.PendingMigrations > 0 {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: verify staged database: %d pending migration(s) remain", stagedInfo.PendingMigrations)
	}

	// Install the verified staged database. Both branches are single atomic
	// file-system operations. A restore without --replace (or to a target that
	// did not exist when restore started) only ever uses the exclusive link
	// path; there is no rename fallback.
	if replace && targetExisted {
		if err := os.Rename(stagedPath, targetAbs); err != nil {
			return backup.RestoreResult{}, fmt.Errorf("sqlite: replace database at %s: %w", targetAbs, err)
		}
	} else {
		if err := e.installExclusive(stagedPath, targetAbs); err != nil {
			return backup.RestoreResult{}, err
		}
		_ = os.Remove(stagedPath)
	}

	// Only after a successful installation remove sidecar files belonging to
	// the previous database so they cannot be applied to the restored file.
	// Any failure before this point leaves the old database and its sidecars
	// intact.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(targetAbs + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return backup.RestoreResult{}, fmt.Errorf("sqlite: database installed at %s but stale sidecar %s%s could not be removed; stop other processes and remove it before opening the database: %w", targetAbs, targetAbs, suffix, err)
		}
	}

	finalInfo, err := e.VerifyFile(ctx, targetAbs)
	if err != nil {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: verify restored database: %w", err)
	}
	if finalInfo.PendingMigrations > 0 {
		return backup.RestoreResult{}, fmt.Errorf("sqlite: verify restored database: %d pending migration(s) remain", finalInfo.PendingMigrations)
	}
	return backup.RestoreResult{
		Source:   sourceInfo,
		Database: finalInfo,
		Replaced: targetExisted,
	}, nil
}

// installExclusive atomically installs stagedPath at targetPath only if
// targetPath does not exist. os.Link is atomic and fails when the destination
// exists, so concurrent restores cannot overwrite each other. There is
// deliberately no rename fallback because os.Rename replaces an existing
// destination.
func (e *BackupEngine) installExclusive(stagedPath, targetPath string) error {
	link := e.linkFile
	if link == nil {
		link = os.Link
	}
	return installExclusiveWithLink(link, stagedPath, targetPath)
}

// installExclusiveWithLink is installExclusive with an injectable link
// operation for tests.
func installExclusiveWithLink(link func(oldname, newname string) error, stagedPath, targetPath string) error {
	if err := link(stagedPath, targetPath); err != nil {
		if errors.Is(err, fs.ErrExist) || os.IsExist(err) {
			return fmt.Errorf("%w: %s", backup.ErrTargetExists, targetPath)
		}
		return fmt.Errorf("%w: link %s to %s: %w", backup.ErrExclusiveInstallUnsupported, stagedPath, targetPath, err)
	}
	return nil
}

// openReadOnly opens an existing SQLite file without write permission so
// verification never changes journal mode or content.
func openReadOnly(ctx context.Context, absPath string, busyTimeout time.Duration) (*sql.DB, error) {
	slashPath := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	u := &url.URL{Scheme: "file", Path: slashPath}
	q := u.Query()
	ms := busyTimeout.Milliseconds()
	if ms < 0 {
		ms = 0
	}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", ms))
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("mode", "ro")
	u.RawQuery = q.Encode()

	db, err := sql.Open(DriverName, u.String())
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s read-only: %w", absPath, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: open %s read-only: %w", absPath, err)
	}
	return db, nil
}
