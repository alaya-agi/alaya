// Package backup implements ALAYA's database backup and restore use cases.
//
// Persistence is accessed through the Store port; internal/storage/sqlite
// provides the SQLite-safe implementation (VACUUM INTO snapshots, read-only
// verification and staged restore with pending migrations applied before the
// restored file replaces the live database).
package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrTargetExists is returned when restoring would overwrite an existing
// database without explicit permission (replace=false).
var ErrTargetExists = errors.New("backup: target database already exists")

// ErrExclusiveInstallUnsupported is returned when the target filesystem
// cannot atomically install a restored database without overwriting an
// existing one (for example because hard links are not supported). ALAYA
// never falls back to an overwrite-capable rename for a no-replace restore;
// callers must pass --replace explicitly or restore to a different path.
var ErrExclusiveInstallUnsupported = errors.New("backup: atomic exclusive installation is not supported on this filesystem")

// FileInfo describes a verified ALAYA database file on disk.
type FileInfo struct {
	Path              string `json:"path"`
	SchemaVersion     int    `json:"schema_version"`
	LatestVersion     int    `json:"latest_version"`
	PendingMigrations int    `json:"pending_migrations"`
	SizeBytes         int64  `json:"size_bytes"`
}

// RestoreResult describes a completed restore.
type RestoreResult struct {
	Source   FileInfo `json:"source"`
	Database FileInfo `json:"database"`
	Replaced bool     `json:"replaced"`
}

// CreateResult describes a completed backup.
type CreateResult struct {
	Path string   `json:"path"`
	Info FileInfo `json:"info"`
}

// Store is the persistence and file-system port used by the backup Service.
type Store interface {
	// BackupTo writes a consistent snapshot of the open database to dest.
	// It must fail if dest already exists.
	BackupTo(ctx context.Context, dest string) error
	// VerifyFile opens path read-only and validates integrity, foreign keys
	// and migration state. It must never modify the file.
	VerifyFile(ctx context.Context, path string) (FileInfo, error)
	// RestoreFile validates sourcePath, installs it at targetPath (applying
	// pending migrations to a staged copy first) and verifies the resulting
	// database. When replace is false and targetPath exists it returns
	// ErrTargetExists without modifying targetPath.
	RestoreFile(ctx context.Context, sourcePath, targetPath string, replace bool) (RestoreResult, error)
}

// Service implements backup creation and restore.
type Service struct {
	store     Store
	backupDir string
	dbPath    string
	now       func() time.Time
	newID     func() string
}

// NewService creates a backup service. backupDir is where Create writes new
// snapshots; dbPath is the live database restored by Restore.
func NewService(store Store, backupDir, dbPath string) *Service {
	return &Service{
		store:     store,
		backupDir: backupDir,
		dbPath:    dbPath,
		now:       func() time.Time { return time.Now().UTC() },
		newID:     func() string { return uuid.NewString() },
	}
}

// Create takes a consistent SQLite-safe snapshot of the open database into
// the backup directory and verifies the resulting file. The snapshot name is
// alaya-<UTC timestamp>-<short id>.db.
func (s *Service) Create(ctx context.Context) (CreateResult, error) {
	if s.store == nil {
		return CreateResult{}, errors.New("backup: store is nil")
	}
	dir := strings.TrimSpace(s.backupDir)
	if dir == "" {
		return CreateResult{}, errors.New("backup: backup directory is empty")
	}
	if err := ctx.Err(); err != nil {
		return CreateResult{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return CreateResult{}, fmt.Errorf("create backup directory %s: %w", dir, err)
	}
	suffix := strings.ReplaceAll(s.newID(), "-", "")
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	if suffix == "" {
		suffix = "00000000"
	}
	name := fmt.Sprintf("alaya-%s-%s.db", s.now().UTC().Format("20060102T150405Z"), suffix)
	dest := filepath.Join(dir, name)
	if err := s.store.BackupTo(ctx, dest); err != nil {
		return CreateResult{}, fmt.Errorf("create backup: %w", err)
	}
	info, err := s.store.VerifyFile(ctx, dest)
	if err != nil {
		_ = os.Remove(dest)
		return CreateResult{}, fmt.Errorf("verify backup %s: %w", dest, err)
	}
	if info.PendingMigrations > 0 {
		_ = os.Remove(dest)
		return CreateResult{}, fmt.Errorf("verify backup %s: %d pending migration(s) remain", dest, info.PendingMigrations)
	}
	return CreateResult{Path: dest, Info: info}, nil
}

// Restore validates sourcePath and installs it as the database at dbPath.
// Existing databases are only overwritten when replace is true.
func (s *Service) Restore(ctx context.Context, sourcePath string, replace bool) (RestoreResult, error) {
	if s.store == nil {
		return RestoreResult{}, errors.New("backup: store is nil")
	}
	source := strings.TrimSpace(sourcePath)
	if source == "" {
		return RestoreResult{}, errors.New("backup: backup file path is required")
	}
	target := strings.TrimSpace(s.dbPath)
	if target == "" {
		return RestoreResult{}, errors.New("backup: database path is empty")
	}
	if err := ctx.Err(); err != nil {
		return RestoreResult{}, err
	}
	return s.store.RestoreFile(ctx, source, target, replace)
}
