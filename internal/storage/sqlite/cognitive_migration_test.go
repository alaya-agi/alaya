package sqlite

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/migrations"
)

func TestCognitiveMigrationUpgradeFrom0002(t *testing.T) {
	ctx := context.Background()
	body0001, err := fs.ReadFile(migrations.FS, "0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	body0002, err := fs.ReadFile(migrations.FS, "0002_lifecycle_core.sql")
	if err != nil {
		t.Fatalf("read 0002_lifecycle_core.sql: %v", err)
	}
	only0002 := mapFS(map[string]string{
		"0001_init.sql":           string(body0001),
		"0002_lifecycle_core.sql": string(body0002),
	})

	db := openTestDB(t, newTempDBPath(t), true)
	res, err := Apply(ctx, db, only0002, nil)
	if err != nil {
		t.Fatalf("apply 0001+0002: %v", err)
	}
	if len(res.Applied) != 2 || res.SchemaVersion != 2 {
		t.Fatalf("apply result = %+v", res)
	}
	if _, _, _, err := EnsureInstance(ctx, db, time.Now().UTC()); err != nil {
		t.Fatalf("EnsureInstance: %v", err)
	}

	// Existing Phase 2 lifecycle data must survive the upgrade.
	const ts = "2026-01-01T00:00:00.000000000Z"
	stmts := []string{
		`INSERT INTO agents (id, name, provider, version, created_at, metadata) VALUES ('agent-1', 'agent-1', 'claude-code', '1.0.0', '` + ts + `', '{}')`,
		`INSERT INTO sessions (id, agent_id, status, started_at, ended_at, metadata) VALUES ('session-1', 'agent-1', 'active', '` + ts + `', NULL, '{}')`,
		`INSERT INTO tasks (id, session_id, agent_id, title, description, goal, status, started_at, completed_at, metadata) VALUES ('task-1', 'session-1', 'agent-1', 'Task', '', '', 'active', '` + ts + `', NULL, '{}')`,
		`INSERT INTO events (id, protocol_version, source_provider, source_adapter, source_provider_version, agent_id, session_id, task_id, event_type, occurred_at, observed_at, payload, raw_event, correlation_id, idempotency_key, reliability, metadata, created_at)
		 VALUES ('evt-1', '1', 'claude-code', 'jsonl', '', 'agent-1', 'session-1', 'task-1', 'task.started', '` + ts + `', '` + ts + `', '{}', NULL, '', 'sha256:abc', 'observed', '{}', '` + ts + `')`,
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed lifecycle row: %v", err)
		}
	}

	// Before applying, the embedded set reports 0003, 0004 and 0005 as pending.
	status, err := Status(ctx, db, migrations.FS)
	if err != nil {
		t.Fatalf("status before upgrade: %v", err)
	}
	if status.CurrentVersion != 2 || status.LatestVersion != 5 || len(status.Pending) != 3 ||
		status.Pending[0].Version != 3 || status.Pending[1].Version != 4 || status.Pending[2].Version != 5 {
		t.Fatalf("status before upgrade = %+v", status)
	}
	for _, table := range []string{"experiences", "memories", "knowledge", "seeds", "proposals", "cognitive_transitions", "audit_logs"} {
		if tableExistsIn(t, db, table) {
			t.Fatalf("table %s exists before migration 0003", table)
		}
	}

	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("upgrade to 0003: %v", err)
	}
	if len(res.Applied) != 3 || res.Applied[0].Version != 3 || res.Applied[0].Name != "cognitive_state" ||
		res.Applied[1].Version != 4 || res.Applied[1].Name != "cognitive_runtime" ||
		res.Applied[2].Version != 5 || res.Applied[2].Name != "learning_loop" || res.SchemaVersion != 5 {
		t.Fatalf("upgrade result = %+v", res)
	}

	// Existing rows are preserved.
	for table, want := range map[string]int{"agents": 1, "sessions": 1, "tasks": 1, "events": 1} {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM "+table); got != want {
			t.Errorf("%s rows = %d, want %d", table, got, want)
		}
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM tasks WHERE id = 'task-1'`).Scan(&title); err != nil || title != "Task" {
		t.Errorf("preserved task title = %q, err = %v", title, err)
	}

	// New tables and indexes exist.
	tables := []string{
		"experiences", "experience_source_events", "memories", "memory_source_experiences",
		"memory_source_events", "knowledge", "knowledge_source_memories", "seeds",
		"seed_source_experiences", "seed_source_knowledge", "proposals",
		"cognitive_transitions", "audit_logs",
	}
	for _, table := range tables {
		if !tableExistsIn(t, db, table) {
			t.Errorf("table %s missing after migration 0003", table)
		}
	}
	indexes := []string{
		"idx_experiences_task_created", "idx_experience_source_events_event",
		"idx_memories_type_status", "idx_memories_status_created",
		"idx_memory_source_experiences_experience", "idx_memory_source_events_event",
		"idx_knowledge_status_updated", "idx_knowledge_created", "idx_knowledge_source_memories_memory",
		"idx_seeds_status_created", "idx_seeds_origin_created",
		"idx_seed_source_experiences_experience", "idx_seed_source_knowledge_knowledge",
		"idx_proposals_status_created", "idx_proposals_type_created", "idx_proposals_source_task",
		"idx_cognitive_transitions_entity", "idx_cognitive_transitions_created",
		"idx_audit_logs_entity", "idx_audit_logs_action_created",
	}
	for _, index := range indexes {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index); got != 1 {
			t.Errorf("index %s missing", index)
		}
	}

	// Earlier migration checksums are unchanged.
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	for _, version := range []int{1, 2} {
		var checksum string
		if err := db.QueryRow("SELECT checksum FROM schema_migrations WHERE version = ?", version).Scan(&checksum); err != nil {
			t.Fatalf("read %d checksum: %v", version, err)
		}
		if checksum != migs[version-1].Checksum {
			t.Errorf("migration %d checksum changed: %s vs %s", version, checksum, migs[version-1].Checksum)
		}
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM schema_migrations"); got != 5 {
		t.Errorf("schema_migrations rows = %d, want 5", got)
	}

	// Schema-level CHECK and FOREIGN KEY constraints are enforced.
	mustFail := []struct {
		name string
		sql  string
	}{
		{"invalid seed status", `INSERT INTO seeds (id, name, description, disposition, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata) VALUES ('seed-bad', 'n', 'd', 'x', 'experience', 0.5, 0.5, 0.5, 'pending', '[]', '` + ts + `', '` + ts + `', '{}')`},
		{"seed strength out of range", `INSERT INTO seeds (id, name, description, disposition, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata) VALUES ('seed-bad2', 'n', 'd', 'x', 'experience', 1.5, 0.5, 0.5, 'candidate', '[]', '` + ts + `', '` + ts + `', '{}')`},
		{"invalid memory type", `INSERT INTO memories (id, memory_type, content, summary, tags, status, created_at, updated_at, metadata) VALUES ('mem-bad', 'working', 'c', '', '[]', 'active', '` + ts + `', '` + ts + `', '{}')`},
		{"invalid knowledge confidence", `INSERT INTO knowledge (id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata) VALUES ('kn-bad', 't', 'c', '', '', '[]', -0.1, '', 'candidate', '` + ts + `', '` + ts + `', '{}')`},
		{"invalid proposal status", `INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata) VALUES ('prop-bad', 'seed', '{}', NULL, '[]', 'done', '` + ts + `', NULL, '{}')`},
		{"invalid provenance foreign key", `INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata) VALUES ('prop-ok', 'seed', '{}', 'missing-task', '[]', 'pending', '` + ts + `', NULL, '{}')`},
	}
	for _, tc := range mustFail {
		if _, err := db.ExecContext(ctx, tc.sql); err == nil {
			t.Errorf("%s: insert unexpectedly succeeded", tc.name)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO seeds (id, name, description, disposition, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata)
		 VALUES ('seed-ok', 'n', 'd', 'x', 'experience', 0.5, 0.5, 0.5, 'candidate', '[]', '`+ts+`', '`+ts+`', '{}')`); err != nil {
		t.Fatalf("valid seed insert rejected: %v", err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO seed_source_experiences (seed_id, experience_id, position) VALUES ('seed-ok', 'missing-exp', 0)`); err == nil ||
		!strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("provenance FK insert error = %v, want FOREIGN KEY failure", err)
	}

	// Re-applying is a no-op; status is current.
	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil || len(res.Applied) != 0 || res.SchemaVersion != 5 {
		t.Errorf("re-apply result = %+v, err = %v", res, err)
	}
	status, err = Status(ctx, db, migrations.FS)
	if err != nil || status.CurrentVersion != 5 || status.LatestVersion != 5 || len(status.Pending) != 0 {
		t.Errorf("status after upgrade = %+v, err = %v", status, err)
	}
}
