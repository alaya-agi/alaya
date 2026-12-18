// Package app is the composition root for ALAYA processes. It wires loaded
// configuration, structured logging and storage together and owns the
// lifecycle of long-lived resources (open once, close deterministically).
//
// CLI commands and the future MCP server both start from this package so they
// share the same startup and shutdown behavior.
package app

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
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
