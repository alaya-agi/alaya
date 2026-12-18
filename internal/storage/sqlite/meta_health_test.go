package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/migrations"
)

func TestEnsureInstanceIdempotent(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	first := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
	id, at, created, err := EnsureInstance(ctx, db, first)
	if err != nil {
		t.Fatalf("EnsureInstance first: %v", err)
	}
	if !created || id == "" || !at.Equal(first) {
		t.Fatalf("first = id %q at %v created %v", id, at, created)
	}
	id2, at2, created2, err := EnsureInstance(ctx, db, first.Add(time.Hour))
	if err != nil {
		t.Fatalf("EnsureInstance second: %v", err)
	}
	if created2 || id2 != id || !at2.Equal(first) {
		t.Errorf("second = id %q at %v created %v; want existing id %q at %v", id2, at2, created2, id, first)
	}
	rid, rat, ok, err := ReadInstance(ctx, db)
	if err != nil {
		t.Fatalf("ReadInstance: %v", err)
	}
	if !ok || rid != id || !rat.Equal(first) {
		t.Errorf("ReadInstance = id %q at %v ok %v", rid, rat, ok)
	}
}

func TestReadInstanceBeforeInit(t *testing.T) {
	db := newDB(t)
	_, _, ok, err := ReadInstance(context.Background(), db)
	if err != nil {
		t.Fatalf("ReadInstance: %v", err)
	}
	if ok {
		t.Error("ok = true on unmigrated database")
	}
}

func TestInspectAndIntegrity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "alaya.db")
	db := openTestDB(t, path, true)
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	probe, err := Inspect(ctx, db, path)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if probe.SQLiteVersion == "" {
		t.Error("SQLiteVersion is empty")
	}
	if probe.JournalMode != "wal" {
		t.Errorf("JournalMode = %q, want wal", probe.JournalMode)
	}
	if !probe.ForeignKeys {
		t.Error("ForeignKeys = false")
	}
	if probe.ForeignKeyViolations != 0 {
		t.Errorf("ForeignKeyViolations = %d, want 0", probe.ForeignKeyViolations)
	}
	if probe.SizeBytes <= 0 {
		t.Errorf("SizeBytes = %d, want > 0", probe.SizeBytes)
	}

	ok, messages, err := IntegrityCheck(ctx, db)
	if err != nil {
		t.Fatalf("IntegrityCheck: %v", err)
	}
	if !ok || len(messages) != 1 || messages[0] != "ok" {
		t.Errorf("IntegrityCheck = ok %v messages %v", ok, messages)
	}
}
