// Package sqlite implements ALAYA's SQLite storage adapter: connection setup
// with the required pragmas, versioned migrations, instance metadata and
// health probes.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the pure-Go "sqlite" database/sql driver
)

// DriverName is the database/sql driver registered by modernc.org/sqlite.
const DriverName = "sqlite"

// ErrNotExist is returned when opening an existing database that does not exist.
var ErrNotExist = errors.New("sqlite: database file does not exist")

// Options controls how the SQLite database is opened.
type Options struct {
	// Path is the database file path.
	Path string
	// BusyTimeout is how long a connection waits for a lock held by another
	// connection or process before returning SQLITE_BUSY. Zero disables waiting.
	BusyTimeout time.Duration
	// Create allows creating the database file (and its parent directory when
	// needed). When false, opening a missing file returns ErrNotExist instead
	// of silently creating an empty, unmigrated database.
	Create bool
}

// DSN builds the modernc.org/sqlite URI for absPath.
//
// Pragmas are applied to every new connection:
//   - foreign_keys(1): enforce foreign key constraints
//   - journal_mode(WAL): readers do not block the writer, survives restarts
//   - synchronous(NORMAL): durable and fast under WAL
//   - busy_timeout: wait for cross-process locks (multiple ALAYA processes may
//     share one local database)
//
// _txlock=immediate makes every transaction take the write lock at BEGIN so
// lock acquisition respects busy_timeout instead of failing on upgrade.
func DSN(absPath string, busyTimeout time.Duration, create bool) string {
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
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_txlock", "immediate")
	if create {
		q.Add("mode", "rwc")
	} else {
		q.Add("mode", "rw")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Open opens a SQLite database at opts.Path and verifies connectivity.
//
// The pool is limited to a single connection: ALAYA is a local single-process
// modular monolith per invocation, and one connection removes intra-process
// write contention while busy_timeout + immediate transactions handle
// contention with other ALAYA processes sharing the file.
func Open(ctx context.Context, opts Options) (*sql.DB, error) {
	path := strings.TrimSpace(opts.Path)
	if path == "" {
		return nil, errors.New("sqlite: database path is empty")
	}
	if opts.BusyTimeout < 0 {
		return nil, fmt.Errorf("sqlite: busy timeout must be >= 0, got %s", opts.BusyTimeout)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("sqlite: resolve database path %q: %w", path, err)
	}
	if opts.Create {
		if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
			return nil, fmt.Errorf("sqlite: create database directory %s: %w", filepath.Dir(abs), err)
		}
	} else {
		info, err := os.Stat(abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("%w: %s", ErrNotExist, abs)
			}
			return nil, fmt.Errorf("sqlite: stat database %s: %w", abs, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("sqlite: database path %s is a directory", abs)
		}
	}

	db, err := sql.Open(DriverName, DSN(abs, opts.BusyTimeout, opts.Create))
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", abs, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: connect to %s: %w", abs, err)
	}
	return db, nil
}
