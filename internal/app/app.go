// Package app is the composition root for ALAYA processes. It wires loaded
// configuration, structured logging and storage together and owns the
// lifecycle of long-lived resources (open once, close deterministically).
//
// CLI commands and the MCP server both start from this package so they share
// the same startup and shutdown behavior.
package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/application/backup"
	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/alaya-agi/alaya/migrations"
)

// Runtime owns the resources of one ALAYA process.
type Runtime struct {
	Config *config.Loaded
	Logger *slog.Logger

	db     *sql.DB
	dbPath string
}

// New creates a Runtime from loaded configuration and a logger. If logger is
// nil, log output is discarded.
func New(loaded *config.Loaded, logger *slog.Logger) *Runtime {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Runtime{Config: loaded, Logger: logger}
}

// OpenDatabase opens the configured SQLite database. When create is false an
// uninitialized database returns sqlite.ErrNotExist instead of being created.
func (r *Runtime) OpenDatabase(ctx context.Context, create bool) error {
	if r.db != nil {
		return nil
	}
	cfg := r.Config.Config
	busyTimeout := time.Duration(cfg.Storage.BusyTimeout) * time.Millisecond
	db, err := sqlite.Open(ctx, sqlite.Options{
		Path:        cfg.Storage.Path,
		BusyTimeout: busyTimeout,
		Create:      create,
	})
	if err != nil {
		return err
	}
	mode := "read-write"
	if create {
		mode = "read-write-create"
	}
	r.db = db
	r.dbPath = cfg.Storage.Path
	r.Logger.Info("database opened", "path", cfg.Storage.Path, "mode", mode, "busy_timeout_ms", cfg.Storage.BusyTimeout)
	return nil
}

// DB returns the open database handle, or nil if OpenDatabase has not succeeded.
func (r *Runtime) DB() *sql.DB { return r.db }

// LifecycleQueries returns the read-side lifecycle service backed by the open
// database. It fails when the database has not been opened.
func (r *Runtime) LifecycleQueries() (*lifecycle.QueryService, error) {
	store, err := r.lifecycleStore()
	if err != nil {
		return nil, err
	}
	return lifecycle.NewQueryService(store), nil
}

// EventIngestion returns the idempotent lifecycle event ingestion service
// backed by the open database.
func (r *Runtime) EventIngestion() (*lifecycle.IngestionService, error) {
	store, err := r.lifecycleStore()
	if err != nil {
		return nil, err
	}
	return lifecycle.NewIngestionService(store, r.Logger, lifecycle.IngestionOptions{
		PreserveRawPayloads: r.Config.Config.Capture.RawPayloads,
		RawRetentionDays:    r.Config.Config.Capture.RetentionDays,
	}), nil
}

// Cognitive returns the cognitive application service (proposals, review,
// Seed inspection, retrieval, context projection and activation records)
// backed by the open database. Runtime limits and knowledge review policy come
// from the loaded configuration.
func (r *Runtime) Cognitive() (*cognitive.Service, error) {
	if r.db == nil {
		return nil, errors.New("app: database is not open")
	}
	cfg := r.Config.Config
	return cognitive.NewServiceWithOptions(sqlite.NewCognitiveStore(r.db), r.Logger, cognitive.ServiceOptions{
		MaxContextItems:        cfg.Runtime.MaxContextItems,
		DefaultMaxChars:        cfg.Runtime.MaxContextTokens,
		RequireKnowledgeReview: cfg.Governance.RequireKnowledgeReview,
		RequireSeedApproval:    cfg.Governance.RequireSeedApproval,
	}), nil
}

func (r *Runtime) lifecycleStore() (lifecycle.Store, error) {
	if r.db == nil {
		return nil, errors.New("app: database is not open")
	}
	return sqlite.NewLifecycleStore(r.db), nil
}

// Backups returns the backup service. fsys supplies the migration set used to
// verify and upgrade restored databases; nil selects the embedded migrations.
// The database does not need to be open (restore must not open the target).
func (r *Runtime) Backups(fsys fs.FS) (*backup.Service, error) {
	cfg := r.Config.Config
	if strings.TrimSpace(cfg.Storage.Path) == "" {
		return nil, errors.New("app: storage.path is empty")
	}
	if fsys == nil {
		fsys = migrations.FS
	}
	busyTimeout := time.Duration(cfg.Storage.BusyTimeout) * time.Millisecond
	engine := sqlite.NewBackupEngine(r.db, busyTimeout, fsys)
	backupDir := filepath.Join(cfg.Data.Directory, "backups")
	return backup.NewService(engine, backupDir, cfg.Storage.Path), nil
}

// Close releases owned resources. It is safe to call more than once.
func (r *Runtime) Close() error {
	if r.db == nil {
		return nil
	}
	path := r.dbPath
	err := r.db.Close()
	r.db = nil
	r.dbPath = ""
	if err != nil {
		r.Logger.Error("database close failed", "path", path, "error", err)
		return fmt.Errorf("close database %s: %w", path, err)
	}
	r.Logger.Info("runtime stopped", "reason", "shutdown")
	return nil
}
