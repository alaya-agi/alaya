package sqlite

import (
	"context"
	"io/fs"
	"testing"

	"github.com/alaya-agi/alaya/migrations"
)

func TestLearningMigrationUpgradeFrom0004(t *testing.T) {
	ctx := context.Background()
	files := make(map[string]string, 4)
	for _, name := range []string{"0001_init.sql", "0002_lifecycle_core.sql", "0003_cognitive_state.sql", "0004_cognitive_runtime.sql"} {
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		files[name] = string(body)
	}
	db := openTestDB(t, newTempDBPath(t), true)
	res, err := Apply(ctx, db, mapFS(files), nil)
	if err != nil {
		t.Fatalf("apply 0001-0004: %v", err)
	}
	if len(res.Applied) != 4 || res.SchemaVersion != 4 {
		t.Fatalf("apply result = %+v", res)
	}

	const ts = "2026-09-01T10:00:00.000000000Z"
	seedSQL := []string{
		`INSERT INTO agents (id, name, provider, created_at) VALUES ('agent-1', 'Agent', 'claude-code', '` + ts + `')`,
		`INSERT INTO sessions (id, agent_id, status, started_at) VALUES ('session-1', 'agent-1', 'active', '` + ts + `')`,
		`INSERT INTO tasks (id, session_id, agent_id, title, status, started_at) VALUES ('task-1', 'session-1', 'agent-1', 'Task 1', 'completed', '` + ts + `')`,
		`INSERT INTO tasks (id, session_id, agent_id, title, status, started_at) VALUES ('task-2', 'session-1', 'agent-1', 'Task 2', 'completed', '` + ts + `')`,
		`INSERT INTO events (id, protocol_version, source_provider, source_adapter, agent_id, task_id, event_type, occurred_at, observed_at, payload, idempotency_key, reliability, created_at)
		 VALUES ('evt-1', '1', 'claude-code', 'jsonl', 'agent-1', 'task-1', 'task.completed', '` + ts + `', '` + ts + `', '{}', 'idem-1', 'observed', '` + ts + `')`,
		`INSERT INTO experiences (id, task_id, summary, confidence, created_at, updated_at) VALUES ('exp-1', 'task-1', 'summary', 0.7, '` + ts + `', '` + ts + `')`,
		`INSERT INTO experience_source_events (experience_id, event_id, position) VALUES ('exp-1', 'evt-1', 0)`,
		`INSERT INTO seeds (id, name, description, disposition, origin_type, strength, confidence, maturity, status, created_at, updated_at)
		 VALUES ('seed-1', 'Seed', 'desc', 'disposition', 'experience', 0.5, 0.4, 0.3, 'candidate', '` + ts + `', '` + ts + `')`,
		`INSERT INTO seed_activations (id, seed_id, task_id, relevance, activation, created_at) VALUES ('act-1', 'seed-1', 'task-1', 0.6, 0.3, '` + ts + `')`,
		// Legacy rows in the tables rebuilt by migration 0005.
		`INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		 VALUES ('prop-exp', 'experience', '{"summary":"legacy"}', 'task-1', '["evt-1"]', 'accepted', '` + ts + `', '` + ts + `', '{"k":"v"}')`,
		`INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		 VALUES ('prop-mem', 'memory', '{}', NULL, '[]', 'pending', '` + ts + `', NULL, '{}')`,
		`INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		 VALUES ('prop-kn', 'knowledge', '{}', NULL, '[]', 'rejected', '` + ts + `', '` + ts + `', '{}')`,
		`INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		 VALUES ('prop-seed', 'seed', '{}', NULL, '[]', 'superseded', '` + ts + `', NULL, '{}')`,
		`INSERT INTO cognitive_transitions (id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata)
		 VALUES ('tr-1', 'proposal', 'prop-exp', 'pending', 'accepted', 'ok', 'proposal.approved', 'alice', '` + ts + `', '{"k":"v"}')`,
		`INSERT INTO cognitive_transitions (id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata)
		 VALUES ('tr-2', 'seed', 'seed-1', '', 'candidate', 'created', 'proposal.approved', 'alice', '` + ts + `', '{}')`,
		`INSERT INTO audit_logs (id, entity_type, entity_id, action, actor, details, created_at, metadata)
		 VALUES ('au-1', 'proposal', 'prop-exp', 'proposal.accepted', 'alice', 'ok', '` + ts + `', '{"k":"v"}')`,
		`INSERT INTO audit_logs (id, entity_type, entity_id, action, actor, details, created_at, metadata)
		 VALUES ('au-2', 'seed', 'seed-1', 'seed.created', 'alice', '', '` + ts + `', '{}')`,
	}
	for _, stmt := range seedSQL {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed pre-0005 row: %v", err)
		}
	}

	status, err := Status(ctx, db, migrations.FS)
	if err != nil {
		t.Fatalf("status before upgrade: %v", err)
	}
	if status.CurrentVersion != 4 || status.LatestVersion != 5 || len(status.Pending) != 1 ||
		status.Pending[0].Version != 5 || status.Pending[0].Name != "learning_loop" {
		t.Fatalf("status before upgrade = %+v", status)
	}
	if tableExistsIn(t, db, "evaluations") {
		t.Fatal("evaluations table exists before migration 0005")
	}

	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil {
		t.Fatalf("upgrade to 0005: %v", err)
	}
	if len(res.Applied) != 1 || res.Applied[0].Version != 5 || res.Applied[0].Name != "learning_loop" || res.SchemaVersion != 5 {
		t.Fatalf("upgrade result = %+v", res)
	}
	if !tableExistsIn(t, db, "evaluations") {
		t.Error("evaluations table missing after migration 0005")
	}
	for _, index := range []string{
		"idx_proposals_status_created", "idx_proposals_type_created", "idx_proposals_source_task",
		"idx_cognitive_transitions_entity", "idx_cognitive_transitions_created",
		"idx_audit_logs_entity", "idx_audit_logs_action_created",
		"idx_evaluations_task_created", "idx_evaluations_experience",
		"idx_evaluations_seed_created", "idx_evaluations_activation",
		"idx_evaluations_kind_created", "idx_evaluations_created",
	} {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index); got != 1 {
			t.Errorf("index %s missing after migration 0005", index)
		}
	}

	// Every row in the rebuilt tables survives unchanged.
	for table, want := range map[string]int{"proposals": 4, "cognitive_transitions": 2, "audit_logs": 2} {
		if got := countRowsIn(t, db, "SELECT COUNT(*) FROM "+table); got != want {
			t.Errorf("%s rows = %d, want %d", table, got, want)
		}
	}
	var payload, metadata, sourceTask string
	if err := db.QueryRow(`SELECT payload, metadata, source_task_id FROM proposals WHERE id = 'prop-exp'`).Scan(&payload, &metadata, &sourceTask); err != nil {
		t.Fatalf("read preserved proposal: %v", err)
	}
	if payload != `{"summary":"legacy"}` || metadata != `{"k":"v"}` || sourceTask != "task-1" {
		t.Errorf("preserved proposal = (%q, %q, %q)", payload, metadata, sourceTask)
	}
	var fromStatus, reason, actor string
	if err := db.QueryRow(`SELECT from_status, reason, actor FROM cognitive_transitions WHERE id = 'tr-1'`).Scan(&fromStatus, &reason, &actor); err != nil {
		t.Fatalf("read preserved transition: %v", err)
	}
	if fromStatus != "pending" || reason != "ok" || actor != "alice" {
		t.Errorf("preserved transition = (%q, %q, %q)", fromStatus, reason, actor)
	}
	var action, details string
	if err := db.QueryRow(`SELECT action, details FROM audit_logs WHERE id = 'au-1'`).Scan(&action, &details); err != nil {
		t.Fatalf("read preserved audit: %v", err)
	}
	if action != "proposal.accepted" || details != "ok" {
		t.Errorf("preserved audit = (%q, %q)", action, details)
	}

	// New CHECK constraints accept evaluation proposal/entity types and reject
	// unknown values.
	mustExec := func(name, stmt string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	mustExec("evaluation proposal type", `INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		VALUES ('prop-eval', 'evaluation', '{}', 'task-1', '[]', 'pending', '`+ts+`', NULL, '{}')`)
	mustExec("evaluation transition", `INSERT INTO cognitive_transitions (id, entity_type, entity_id, from_status, to_status, created_at)
		VALUES ('tr-eval', 'evaluation', 'eval-exp', '', 'created', '`+ts+`')`)
	mustExec("evaluation audit", `INSERT INTO audit_logs (id, entity_type, entity_id, action, created_at)
		VALUES ('au-eval', 'evaluation', 'eval-exp', 'evaluation.created', '`+ts+`')`)

	// Valid evaluation records: Experience evaluation and Seed contribution
	// evaluation with a meaningful comparison.
	mustExec("experience evaluation", `INSERT INTO evaluations (id, kind, task_id, task_description, context, experience_id, observed_behavior, task_outcome, evidence_refs, has_comparison, conclusion, causal_status, created_at, metadata)
		VALUES ('eval-exp', 'experience', 'task-1', 'Fix parser', 'parser context', 'exp-1', 'inspected input', 'tests pass', '["event:evt-1"]', 0, 'inconclusive', 'not_established', '`+ts+`', '{"k":"v"}')`)
	mustExec("seed contribution evaluation", `INSERT INTO evaluations (id, kind, task_id, experience_id, seed_id, seed_activation_id, observed_behavior, task_outcome, evidence_refs, has_comparison, comparison, comparison_task_id, conclusion, causal_status, created_at)
		VALUES ('eval-seed', 'seed_contribution', 'task-1', 'exp-1', 'seed-1', 'act-1', 'checked edges first', 'regression fixed', '["event:evt-1","activation:act-1"]', 1, 'compared with task-2', 'task-2', 'consistent_with_comparison', 'not_established', '`+ts+`')`)

	mustFail := []struct {
		name string
		sql  string
	}{
		{"invalid proposal type", `INSERT INTO proposals (id, proposal_type, payload, status, created_at) VALUES ('prop-bad', 'bogus', '{}', 'pending', '` + ts + `')`},
		{"invalid transition entity type", `INSERT INTO cognitive_transitions (id, entity_type, entity_id, to_status, created_at) VALUES ('tr-bad', 'bogus', 'x', 'y', '` + ts + `')`},
		{"invalid audit entity type", `INSERT INTO audit_logs (id, entity_type, entity_id, action, created_at) VALUES ('au-bad', 'bogus', 'x', 'a', '` + ts + `')`},
		{"invalid evaluation kind", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad1', 'other', 'task-1', 'exp-1', 'outcome', '["e"]', '` + ts + `')`},
		{"experience kind with seed", `INSERT INTO evaluations (id, kind, task_id, experience_id, seed_id, seed_activation_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad2', 'experience', 'task-1', 'exp-1', 'seed-1', 'act-1', 'outcome', '["e"]', '` + ts + `')`},
		{"experience kind missing experience", `INSERT INTO evaluations (id, kind, task_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad3', 'experience', 'task-1', 'outcome', '["e"]', '` + ts + `')`},
		{"seed kind missing seed", `INSERT INTO evaluations (id, kind, task_id, seed_activation_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad4', 'seed_contribution', 'task-1', 'act-1', 'outcome', '["e"]', '` + ts + `')`},
		{"seed kind missing activation", `INSERT INTO evaluations (id, kind, task_id, seed_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad5', 'seed_contribution', 'task-1', 'seed-1', 'outcome', '["e"]', '` + ts + `')`},
		{"conclusion without comparison", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, conclusion, created_at) VALUES ('eval-bad6', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 'consistent_with_comparison', '` + ts + `')`},
		{"invalid conclusion", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, conclusion, created_at) VALUES ('eval-bad7', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 'causal', '` + ts + `')`},
		{"invalid causal status", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, causal_status, created_at) VALUES ('eval-bad8', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 'proven', '` + ts + `')`},
		{"comparison flag without comparison", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, has_comparison, created_at) VALUES ('eval-bad9', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 1, '` + ts + `')`},
		{"comparison detail without flag", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, has_comparison, comparison, created_at) VALUES ('eval-bad10', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 0, 'text', '` + ts + `')`},
		{"self comparison task", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, has_comparison, comparison_task_id, created_at) VALUES ('eval-bad11', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 1, 'task-1', '` + ts + `')`},
		{"invalid has_comparison flag", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, has_comparison, created_at) VALUES ('eval-bad12', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 2, '` + ts + `')`},
		{"unknown task", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad13', 'experience', 'missing-task', 'exp-1', 'outcome', '["e"]', '` + ts + `')`},
		{"unknown experience", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad14', 'experience', 'task-1', 'missing-exp', 'outcome', '["e"]', '` + ts + `')`},
		{"unknown seed", `INSERT INTO evaluations (id, kind, task_id, seed_id, seed_activation_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad15', 'seed_contribution', 'task-1', 'missing-seed', 'act-1', 'outcome', '["e"]', '` + ts + `')`},
		{"unknown activation", `INSERT INTO evaluations (id, kind, task_id, seed_id, seed_activation_id, task_outcome, evidence_refs, created_at) VALUES ('eval-bad16', 'seed_contribution', 'task-1', 'seed-1', 'missing-act', 'outcome', '["e"]', '` + ts + `')`},
		{"unknown comparison task", `INSERT INTO evaluations (id, kind, task_id, experience_id, task_outcome, evidence_refs, has_comparison, comparison_task_id, created_at) VALUES ('eval-bad17', 'experience', 'task-1', 'exp-1', 'outcome', '["e"]', 1, 'missing-task', '` + ts + `')`},
	}
	for _, tc := range mustFail {
		if _, err := db.ExecContext(ctx, tc.sql); err == nil {
			t.Errorf("%s: insert unexpectedly succeeded", tc.name)
		}
	}
	// Referenced comparison task cannot be deleted while the evaluation exists.
	if _, err := db.ExecContext(ctx, `DELETE FROM tasks WHERE id = 'task-2'`); err == nil {
		t.Error("deleting a task referenced by an evaluation unexpectedly succeeded")
	}

	// Earlier migration checksums are unchanged and history includes 0005.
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

	res, err = Apply(ctx, db, migrations.FS, nil)
	if err != nil || len(res.Applied) != 0 || res.SchemaVersion != 5 {
		t.Errorf("re-apply result = %+v, err = %v", res, err)
	}
	status, err = Status(ctx, db, migrations.FS)
	if err != nil || status.CurrentVersion != 5 || status.LatestVersion != 5 || len(status.Pending) != 0 {
		t.Errorf("status after upgrade = %+v, err = %v", status, err)
	}
}
