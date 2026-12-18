package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTestDB(t *testing.T, path string, create bool) *sql.DB {
	t.Helper()
	db, err := Open(context.Background(), Options{Path: path, BusyTimeout: 5 * time.Second, Create: create})
	if err != nil {
		t.Fatalf("Open(%q, create=%v): %v", path, create, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestOpenCreateAndPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alaya.db")
	db := openTestDB(t, path, true)

	var journal string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if strings.ToLower(journal) != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}
	var fk int
	if err := db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
	var busy int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if busy != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busy)
	}
	var synchronous int
	if err := db.QueryRow("PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("synchronous: %v", err)
	}
	if synchronous != 1 { // NORMAL
		t.Errorf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}

	// Multi-statement Exec must work inside transactions/migrations and foreign
	// keys must actually be enforced.
	_, err := db.Exec("CREATE TABLE parent (id TEXT PRIMARY KEY);" +
		"CREATE TABLE child (id TEXT PRIMARY KEY, parent_id TEXT NOT NULL REFERENCES parent(id));" +
		"INSERT INTO child (id, parent_id) VALUES ('c1', 'missing');")
	if err == nil {
		t.Fatal("expected foreign key violation")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
		t.Errorf("unexpected error: %v", err)
	}
	if _, err := db.Exec("INSERT INTO parent (id) VALUES ('p1'); INSERT INTO child (id, parent_id) VALUES ('c1', 'p1');"); err != nil {
		t.Fatalf("valid insert failed: %v", err)
	}
}

func TestOpenExistingRequired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	db, err := Open(context.Background(), Options{Path: path, BusyTimeout: time.Second, Create: false})
	if err == nil {
		_ = db.Close()
		t.Fatal("expected error opening missing database without Create")
	}
	if !errors.Is(err, ErrNotExist) {
		t.Errorf("error = %v, want ErrNotExist", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("missing database was created: stat err = %v", statErr)
	}
}

func TestOpenPathWithSpecialCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dir with space #1", "alaya#test.db")
	db := openTestDB(t, path, true)
	if _, err := db.Exec("CREATE TABLE t (v TEXT); INSERT INTO t (v) VALUES ('ok');"); err != nil {
		t.Fatalf("exec: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := Open(context.Background(), Options{Path: path, BusyTimeout: time.Second, Create: false})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	var v string
	if err := reopened.QueryRow("SELECT v FROM t").Scan(&v); err != nil {
		t.Fatalf("select: %v", err)
	}
	if v != "ok" {
		t.Errorf("v = %q, want ok", v)
	}
}

func TestOpenValidationErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := Open(ctx, Options{Path: "  ", Create: true}); err == nil {
		t.Error("expected error for empty path")
	}
	if _, err := Open(ctx, Options{Path: filepath.Join(t.TempDir(), "x.db"), BusyTimeout: -time.Second, Create: true}); err == nil {
		t.Error("expected error for negative busy timeout")
	}
	dir := t.TempDir()
	if _, err := Open(ctx, Options{Path: dir, Create: false}); err == nil {
		t.Error("expected error when database path is a directory")
	}
}

func TestZeroBusyTimeoutAllowed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zero.db")
	db, err := Open(context.Background(), Options{Path: path, BusyTimeout: 0, Create: true})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	var busy int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busy); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}
	if busy != 0 {
		t.Errorf("busy_timeout = %d, want 0", busy)
	}
}
