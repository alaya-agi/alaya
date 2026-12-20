package sqlite

import (
	"context"
	"io/fs"
	"testing"

	"github.com/alaya-agi/alaya/migrations"
)

func TestCognitiveRuntimeMigrationUpgradeFrom0003(t *testing.T) {
	ctx := context.Background()
	files := make(map[string]string, 3)
	for _, name := range []string{"0001_init.sql", "0002_lifecycle_core.sql", "0003_cognitive_state.sql"} {
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		files[name] = string(body)
	}
	db := openTestDB(t, newTempDBPath(t), true)
	res, err := Apply(ctx, db, mapFS(files), nil)
	if err != nil {
		t.Fatalf("apply 0001-0003: %v", err)
	}
	if len(res.Applied) != 3 || res.SchemaVersion != 3 {
		t.Fatalf("apply result = %+v", res)
	}

	const ts = "2026-08-01T10:00:00.000000000Z"
	seedStatements := []string{
		`INSERT INTO memories (id, memory_type, content, summary, tags, status, created_at, updated_at, metadata)
		 VALUES ('mem-1', 'episodic', 'Parser failed on JSON quotes', 'quote bug', '["parser","json"]', 'active', '` + ts + `', '` + ts + `', '{}')`,
		`INSERT INTO knowledge (id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata)
		 VALUES ('kn-1', 'Quote escaping', 'Escape quotes before parsing', 'JSON needs escaped quotes', 'parser', '["event:evt-1"]', 0.8, '', 'supported', '` + ts + `', '` + ts + `', '{}')`,
		`INSERT INTO seeds (id, name, description, disposition, applicability, expected_effect, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata)
		 VALUES ('seed-1', 'Check quotes', 'Verify quoting first', 'inspect input', 'parser', 'fewer failures', 'experience', 0.7, 0.6, 0.5, 'active', '[]', '` + ts + `', '` + ts + `', '{}')`,
	}
	for _, stmt := range seedStatements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed pre-0004 row: %v", err)
		}
	}

	status, err := Status(ctx, db, migrations.FS)
	if err != nil {
		t.Fatalf("status before upgrade: %v", err)
	}
	if status.CurrentVersion != 3 || status.LatestVersion != 5 || len(status.Pending) != 2 ||
		status.Pending[0].Version != 4 || status.Pending[1].Version != 5 {
		t.Fatalf("status before upgrade = %+v", status)
	}
	for _, table := range []string{"seed_activations", "memory_fts", "knowledge_fts"} {
		if tableExistsIn(t, db, table) {
			t.Fatalf("table %s exists before migration 0004", table)
		}
	}

	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("upgrade to 0004: %v", err)
	}
	if len(res.Applied) != 2 || res.Applied[0].Version != 4 || res.Applied[0].Name != "cognitive_runtime" ||
		res.Applied[1].Version != 5 || res.Applied[1].Name != "learning_loop" || res.SchemaVersion != 5 {
		t.Fatalf("upgrade result = %+v", res)
	}
	for _, table := range []string{"seed_activations", "memory_fts", "knowledge_fts"} {
		if !tableExistsIn(t, db, table) {
			t.Errorf("table %s missing after migration 0004", table)
		}
	}
	for _, index := range []string{
		"idx_seed_activations_seed_created",
		"idx_seed_activations_task_created",
		"idx_seed_activations_created",
	} {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index); got != 1 {
			t.Errorf("index %s missing", index)
		}
	}
	for _, trigger := range []string{
		"memories_fts_after_insert", "memories_fts_after_update", "memories_fts_after_delete",
		"knowledge_fts_after_insert", "knowledge_fts_after_update", "knowledge_fts_after_delete",
	} {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = ?", trigger); got != 1 {
			t.Errorf("trigger %s missing", trigger)
		}
	}

	// Existing rows are backfilled into the FTS tables.
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM memory_fts"); got != 1 {
		t.Errorf("memory_fts rows after backfill = %d, want 1", got)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM knowledge_fts"); got != 1 {
		t.Errorf("knowledge_fts rows after backfill = %d, want 1", got)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?`, `"parser"`); got != 1 {
		t.Errorf("memory_fts backfill match = %d, want 1", got)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, `"quotes"`); got != 1 {
		t.Errorf("knowledge_fts backfill match = %d, want 1", got)
	}

	// Triggers keep FTS rows in sync on insert/update/delete.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO memories (id, memory_type, content, summary, tags, status, created_at, updated_at, metadata)
		 VALUES ('mem-2', 'procedural', 'Backup before migration', 'backup', '["backup"]', 'active', '`+ts+`', '`+ts+`', '{}')`); err != nil {
		t.Fatalf("insert mem-2: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?`, `"backup"`); got != 1 {
		t.Errorf("insert trigger match = %d, want 1", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE memories SET content = 'Parser checks escaped quotes' WHERE id = 'mem-1'`); err != nil {
		t.Fatalf("update mem-1: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?`, `"failed"`); got != 0 {
		t.Errorf("stale FTS entry after update = %d, want 0", got)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?`, `"escaped"`); got != 1 {
		t.Errorf("updated FTS entry = %d, want 1", got)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM memories WHERE id = 'mem-2'`); err != nil {
		t.Fatalf("delete mem-2: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM memory_fts WHERE memory_fts MATCH ?`, `"backup"`); got != 0 {
		t.Errorf("stale FTS entry after delete = %d, want 0", got)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO knowledge (id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata)
		 VALUES ('kn-2', 'Backup first', 'Always back up before restore', '', '', '["event:evt-2"]', 0.6, '', 'validated', '`+ts+`', '`+ts+`', '{}')`); err != nil {
		t.Fatalf("insert kn-2: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, `"restore"`); got != 1 {
		t.Errorf("knowledge insert trigger match = %d, want 1", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE knowledge SET claim = 'Snapshot before upgrade' WHERE id = 'kn-2'`); err != nil {
		t.Fatalf("update kn-2: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, `"restore"`); got != 0 {
		t.Errorf("stale knowledge FTS entry after update = %d, want 0", got)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, `"upgrade"`); got != 1 {
		t.Errorf("updated knowledge FTS entry = %d, want 1", got)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM knowledge WHERE id = 'kn-2'`); err != nil {
		t.Fatalf("delete kn-2: %v", err)
	}
	if got := countRowsIn(t, db, `SELECT COUNT(*) FROM knowledge_fts WHERE knowledge_fts MATCH ?`, `"upgrade"`); got != 0 {
		t.Errorf("stale knowledge FTS entry after delete = %d, want 0", got)
	}

	// seed_activations enforces CHECK, foreign key and required fields.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO seed_activations (id, seed_id, task_id, relevance, activation, created_at)
		 VALUES ('act-1', 'seed-1', 'task-1', 0.7, 0.42, '`+ts+`')`); err != nil {
		t.Fatalf("valid activation insert: %v", err)
	}
	if got := countRowsIn(t, db, "SELECT COUNT(*) FROM seed_activations WHERE id = 'act-1'"); got != 1 {
		t.Errorf("seed_activations rows = %d, want 1", got)
	}
	mustFail := []struct {
		name string
		sql  string
	}{
		{"relevance out of range", `INSERT INTO seed_activations (id, seed_id, task_id, relevance, activation, created_at) VALUES ('act-bad1', 'seed-1', 'task-1', 1.5, 0.4, '` + ts + `')`},
		{"negative activation", `INSERT INTO seed_activations (id, seed_id, task_id, relevance, activation, created_at) VALUES ('act-bad2', 'seed-1', 'task-1', 0.5, -0.1, '` + ts + `')`},
		{"unknown seed", `INSERT INTO seed_activations (id, seed_id, task_id, relevance, activation, created_at) VALUES ('act-bad3', 'missing-seed', 'task-1', 0.5, 0.4, '` + ts + `')`},
		{"missing task id", `INSERT INTO seed_activations (id, seed_id, relevance, activation, created_at) VALUES ('act-bad4', 'seed-1', 0.5, 0.4, '` + ts + `')`},
	}
	for _, tc := range mustFail {
		if _, err := db.ExecContext(ctx, tc.sql); err == nil {
			t.Errorf("%s: insert unexpectedly succeeded", tc.name)
		}
	}

	// Earlier migration checksums are unchanged and history includes 0004.
	migs, err := LoadMigrations(migrations.FS)
	if err != nil {
		t.Fatalf("LoadMigrations: %v", err)
	}
	for _, version := range []int{1, 2, 3, 4} {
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
