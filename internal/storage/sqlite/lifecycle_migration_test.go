package sqlite

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/migrations"
)

func newTempDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "alaya.db")
}

func TestLifecycleMigrationUpgradeFrom0001(t *testing.T) {
	ctx := context.Background()
	body0001, err := fs.ReadFile(migrations.FS, "0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	only0001 := mapFS(map[string]string{"0001_init.sql": string(body0001)})

	path := newTempDBPath(t)
	db := openTestDB(t, path, true)

	// Existing Phase 1 database: only migration 0001 applied.
	res, err := Apply(ctx, db, only0001, nil)
	if err != nil {
		t.Fatalf("apply 0001: %v", err)
	}
	if len(res.Applied) != 1 || res.SchemaVersion != 1 {
		t.Fatalf("apply 0001 result = %+v", res)
	}
	instanceID, _, created, err := EnsureInstance(ctx, db, time.Now().UTC())
	if err != nil || !created {
		t.Fatalf("EnsureInstance: created=%v err=%v", created, err)
	}
	for _, table := range []string{"agents", "sessions", "tasks", "events"} {
		if tableExistsIn(t, db, table) {
			t.Fatalf("table %s exists before migration 0002", table)
		}
	}

	// The new build reports migration 0002 as pending without mutating anything.
	status, err := Status(ctx, db, migrations.FS)
	if err != nil {
		t.Fatalf("status before upgrade: %v", err)
	}
	if status.CurrentVersion != 1 || status.LatestVersion != 5 || len(status.Pending) != 4 ||
		status.Pending[0].Version != 2 || status.Pending[1].Version != 3 ||
		status.Pending[2].Version != 4 || status.Pending[3].Version != 5 {
		t.Fatalf("status before upgrade = %+v", status)
	}

	// Applying the embedded migrations upgrades in place and preserves 0001 data.
	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if len(res.Applied) != 4 || res.Applied[0].Version != 2 || res.Applied[0].Name != "lifecycle_core" ||
		res.Applied[1].Version != 3 || res.Applied[1].Name != "cognitive_state" ||
		res.Applied[2].Version != 4 || res.Applied[2].Name != "cognitive_runtime" ||
		res.Applied[3].Version != 5 || res.Applied[3].Name != "learning_loop" || res.SchemaVersion != 5 {
		t.Fatalf("upgrade result = %+v", res)
	}
	storedID, _, ok, err := ReadInstance(ctx, db)
	if err != nil || !ok || storedID != instanceID {
		t.Errorf("instance metadata lost in upgrade: id=%q ok=%v err=%v", storedID, ok, err)
	}
	for _, table := range []string{"agents", "sessions", "tasks", "events"} {
		if !tableExistsIn(t, db, table) {
			t.Errorf("table %s missing after migration 0002", table)
		}
	}
	// Indexes required by common lookup patterns exist.
	indexes := []string{
		"idx_sessions_agent_started",
		"idx_sessions_status",
		"idx_tasks_session_status_started",
		"idx_tasks_agent_started",
		"idx_tasks_status",
		"idx_events_task_occurred",
		"idx_events_session_occurred",
		"idx_events_agent_occurred",
		"idx_events_type_occurred",
		"idx_events_correlation",
		"idx_events_occurred",
	}
	for _, index := range indexes {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index); got != 1 {
			t.Errorf("index %s missing", index)
		}
	}
	// events.idempotency_key is unique at the schema level.
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'sqlite_autoindex_events_1'"); got != 1 {
		t.Errorf("UNIQUE idempotency_key auto-index missing")
	}

	// Applied migration history keeps the original 0001 checksum unchanged.
	var checksum0001 string
	if err := db.QueryRow("SELECT checksum FROM schema_migrations WHERE version = 1").Scan(&checksum0001); err != nil {
		t.Fatalf("read 0001 checksum: %v", err)
	}
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	if checksum0001 != migs[0].Checksum {
		t.Errorf("0001 checksum changed: %s vs %s", checksum0001, migs[0].Checksum)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM schema_migrations"); got != 5 {
		t.Errorf("schema_migrations rows = %d, want 5", got)
	}

	// Re-applying is a no-op and status is up to date.
	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("re-apply: %v", err)
	}
	if len(res.Applied) != 0 || res.Skipped != 0 || res.SchemaVersion != 5 {
		t.Errorf("re-apply result = %+v", res)
	}
	status, err = Status(ctx, db, migrations.FS)
	if err != nil || status.CurrentVersion != 5 || status.LatestVersion != 5 || len(status.Pending) != 0 {
		t.Errorf("status after upgrade = %+v, err = %v", status, err)
	}
}

func TestLifecycleMigrationSchemaConstraints(t *testing.T) {
	ctx := context.Background()
	db := newDB(t)
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	now := "2026-02-01T10:00:00.000000000Z"
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	mustExec("INSERT INTO agents (id, name, provider, created_at) VALUES ('a1', 'A', 'claude-code', ?)", now)
	mustExec("INSERT INTO sessions (id, agent_id, status, started_at) VALUES ('s1', 'a1', 'active', ?)", now)

	// Invalid enum values are rejected by CHECK constraints.
	if _, err := db.Exec("INSERT INTO sessions (id, agent_id, status, started_at) VALUES ('s2', 'a1', 'paused', ?)", now); err == nil {
		t.Error("invalid session status accepted")
	}
	if _, err := db.Exec("INSERT INTO tasks (id, agent_id, title, status, started_at) VALUES ('t1', 'a1', 'T', 'running', ?)", now); err == nil {
		t.Error("invalid task status accepted")
	}
	// Foreign keys are enforced.
	if _, err := db.Exec("INSERT INTO sessions (id, agent_id, status, started_at) VALUES ('s3', 'missing-agent', 'active', ?)", now); err == nil {
		t.Error("session with unknown agent accepted")
	}
	// events.reliability is constrained and tasks.session_id is nullable.
	mustExec("INSERT INTO tasks (id, agent_id, title, status, started_at) VALUES ('t1', 'a1', 'No session task', 'active', ?)", now)
	mustExec("INSERT INTO events (id, protocol_version, source_provider, source_adapter, agent_id, event_type, occurred_at, observed_at, payload, idempotency_key, reliability, created_at) VALUES ('e1', '1', 'claude-code', 'jsonl', 'a1', 'session.started', ?, ?, '{}', 'idem-1', 'observed', ?)", now, now, now)
	if _, err := db.Exec("INSERT INTO events (id, protocol_version, source_provider, source_adapter, agent_id, event_type, occurred_at, observed_at, payload, idempotency_key, reliability, created_at) VALUES ('e2', '1', 'claude-code', 'jsonl', 'a1', 'session.started', ?, ?, '{}', 'idem-2', 'trusted', ?)", now, now, now); err == nil {
		t.Error("invalid reliability accepted")
	}
	// Duplicate idempotency keys are rejected by the UNIQUE constraint.
	if _, err := db.Exec("INSERT INTO events (id, protocol_version, source_provider, source_adapter, agent_id, event_type, occurred_at, observed_at, payload, idempotency_key, reliability, created_at) VALUES ('e3', '1', 'claude-code', 'jsonl', 'a1', 'session.started', ?, ?, '{}', 'idem-1', 'observed', ?)", now, now, now); err == nil {
		t.Error("duplicate idempotency_key accepted")
	}
}

func tableExistsIn(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&count); err != nil {
		t.Fatalf("tableExists(%s): %v", name, err)
	}
	return count > 0
}
