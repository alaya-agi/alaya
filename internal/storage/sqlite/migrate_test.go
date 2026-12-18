package sqlite

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/alaya-agi/alaya/migrations"
)

func mapFS(files map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body)}
	}
	return m
}

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	return openTestDB(t, filepath.Join(t.TempDir(), "alaya.db"), true)
}

func countRowsIn(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

func TestEmbeddedMigrationsApply(t *testing.T) {
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("LoadMigrations(embedded): %v", err)
	}
	if len(migs) == 0 {
		t.Fatal("no embedded migrations")
	}
	if migs[0].Version != 1 {
		t.Errorf("first migration version = %d, want 1", migs[0].Version)
	}
	for i := 1; i < len(migs); i++ {
		if migs[i].Version <= migs[i-1].Version {
			t.Errorf("migrations not strictly ascending: %d then %d", migs[i-1].Version, migs[i].Version)
		}
	}

	ctx := context.Background()
	db := newDB(t)
	res, err := Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	latest := migs[len(migs)-1].Version
	if len(res.Applied) != len(migs) || res.SchemaVersion != latest {
		t.Errorf("Apply result = %+v, want %d applied and schema %d", res, len(migs), latest)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM schema_migrations"); got != len(migs) {
		t.Errorf("schema_migrations rows = %d, want %d", got, len(migs))
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='alaya_meta'"); got != 1 {
		t.Errorf("alaya_meta table missing")
	}
	status, err := Status(ctx, db, migrations.FS)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.CurrentVersion != latest || status.LatestVersion != latest || len(status.Pending) != 0 {
		t.Errorf("Status = %+v", status)
	}
}

func TestApplyIdempotent(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	fsys := mapFS(map[string]string{
		"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY);",
		"0002_more.sql": "CREATE TABLE beta (id TEXT PRIMARY KEY);\nINSERT INTO beta (id) VALUES ('b1');",
	})

	res, err := Apply(ctx, db, fsys, nil)
	if err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if len(res.Applied) != 2 || res.SchemaVersion != 2 {
		t.Fatalf("first Apply = %+v", res)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM beta WHERE id = 'b1'"); got != 1 {
		t.Errorf("beta seed row count = %d, want 1", got)
	}

	res, err = Apply(ctx, db, fsys, nil)
	if err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if len(res.Applied) != 0 || res.Skipped != 0 || res.SchemaVersion != 2 {
		t.Errorf("second Apply = %+v, want nothing applied and schema 2", res)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM schema_migrations"); got != 2 {
		t.Errorf("schema_migrations rows = %d, want 2", got)
	}
	status, err := Status(ctx, db, fsys)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.CurrentVersion != 2 || status.LatestVersion != 2 || len(status.Pending) != 0 {
		t.Errorf("Status = %+v", status)
	}
	if len(status.Applied) != 2 || status.Applied[0].Version != 1 || status.Applied[1].Version != 2 {
		t.Errorf("Status.Applied = %+v", status.Applied)
	}
}

func TestStatusDoesNotMutateFreshDatabase(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	fsys := mapFS(map[string]string{"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY);"})

	status, err := Status(ctx, db, fsys)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.CurrentVersion != 0 || status.LatestVersion != 1 || len(status.Pending) != 1 {
		t.Errorf("Status = %+v", status)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations'"); got != 0 {
		t.Error("Status created schema_migrations table")
	}
}

func TestModifiedMigrationRejected(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	original := mapFS(map[string]string{"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY);"})
	if _, err := Apply(ctx, db, original, nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	modified := mapFS(map[string]string{"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY, extra TEXT);"})
	if _, err := Status(ctx, db, modified); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("Status error = %v, want checksum mismatch", err)
	}
	if _, err := Apply(ctx, db, modified, nil); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("Apply error = %v, want checksum mismatch", err)
	}
}

func TestDatabaseNewerThanBuildRejected(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	v2 := mapFS(map[string]string{
		"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY);",
		"0002_more.sql": "CREATE TABLE beta (id TEXT PRIMARY KEY);",
	})
	if _, err := Apply(ctx, db, v2, nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	olderBuild := mapFS(map[string]string{"0001_init.sql": "CREATE TABLE alpha (id TEXT PRIMARY KEY);"})
	if _, err := Status(ctx, db, olderBuild); err == nil || !strings.Contains(err.Error(), "newer than this build supports") {
		t.Errorf("Status error = %v, want newer-than-build error", err)
	}
	if _, err := Apply(ctx, db, olderBuild, nil); err == nil || !strings.Contains(err.Error(), "newer than this build supports") {
		t.Errorf("Apply error = %v, want newer-than-build error", err)
	}
}

func TestFailedMigrationRollsBack(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	good := "CREATE TABLE alpha (id TEXT PRIMARY KEY);"
	broken := mapFS(map[string]string{
		"0001_init.sql":  good,
		"0002_gamma.sql": "CREATE TABLE gamma (id TEXT PRIMARY KEY);\nTHIS IS NOT VALID SQL;",
	})
	res, err := Apply(ctx, db, broken, nil)
	if err == nil {
		t.Fatal("expected failing migration")
	}
	if !strings.Contains(err.Error(), "apply migration 0002_gamma") {
		t.Errorf("error = %v, want migration context", err)
	}
	if len(res.Applied) != 1 || res.SchemaVersion != 1 {
		t.Errorf("partial result = %+v, want 1 applied", res)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='gamma'"); got != 0 {
		t.Error("failed migration left table gamma behind; transaction did not roll back")
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM schema_migrations"); got != 1 {
		t.Errorf("schema_migrations rows = %d, want 1", got)
	}
	status, err := Status(ctx, db, broken)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if status.CurrentVersion != 1 || len(status.Pending) != 1 || status.Pending[0].Version != 2 {
		t.Errorf("Status = %+v", status)
	}

	// Fixing the migration file before it was ever applied is allowed and
	// completes the upgrade.
	fixed := mapFS(map[string]string{
		"0001_init.sql":  good,
		"0002_gamma.sql": "CREATE TABLE gamma (id TEXT PRIMARY KEY);",
	})
	res, err = Apply(ctx, db, fixed, nil)
	if err != nil {
		t.Fatalf("Apply fixed: %v", err)
	}
	if len(res.Applied) != 1 || res.SchemaVersion != 2 {
		t.Errorf("result = %+v", res)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='gamma'"); got != 1 {
		t.Error("gamma table missing after fixed migration")
	}
}

func TestLoadMigrationsRejectsBadFiles(t *testing.T) {
	cases := []struct {
		name string
		fsys fstest.MapFS
		want string
	}{
		{"bad name", mapFS(map[string]string{"bad.sql": "CREATE TABLE x (id TEXT);"}), "does not match NNNN_name.sql"},
		{"zero version", mapFS(map[string]string{"0000_zero.sql": "CREATE TABLE x (id TEXT);"}), "invalid version"},
		{"duplicate", mapFS(map[string]string{
			"0001_a.sql": "CREATE TABLE a (id TEXT);",
			"0001_b.sql": "CREATE TABLE b (id TEXT);",
		}), "duplicate migration version 1"},
		{"empty", mapFS(map[string]string{"0001_empty.sql": "   \n"}), "is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadMigrations(tc.fsys); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
	if _, err := LoadMigrations(nil); err == nil {
		t.Error("expected error for nil filesystem")
	}
}

func TestLoadMigrationsSortsByVersion(t *testing.T) {
	fsys := mapFS(map[string]string{
		"0010_ten.sql": "CREATE TABLE ten (id TEXT);",
		"0002_two.sql": "CREATE TABLE two (id TEXT);",
		"0001_one.sql": "CREATE TABLE one (id TEXT);",
	})
	migs, err := LoadMigrations(fsys)
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	if len(migs) != 3 || migs[0].Version != 1 || migs[1].Version != 2 || migs[2].Version != 10 {
		t.Errorf("order = %+v", migs)
	}
	for _, m := range migs {
		if len(m.Checksum) != 64 {
			t.Errorf("migration %d checksum length = %d, want 64 hex chars", m.Version, len(m.Checksum))
		}
	}
}

var _ fs.FS = fstest.MapFS{}
