-- 0005_learning_loop: Phase 7 evaluation records and learning-loop governance.
--
-- Adds the evaluations table and extends the proposal and governance entity
-- type CHECK constraints with 'evaluation'. SQLite cannot alter CHECK
-- constraints in place, so proposals, cognitive_transitions and audit_logs are
-- rebuilt with every existing row preserved and their indexes recreated.
-- 0001-0004 remain immutable.

CREATE TABLE proposals_v5 (
    id             TEXT PRIMARY KEY,
    proposal_type  TEXT NOT NULL CHECK (proposal_type IN ('experience', 'memory', 'knowledge', 'seed', 'evaluation')),
    payload        TEXT NOT NULL,
    source_task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    evidence_refs  TEXT NOT NULL DEFAULT '[]',
    status         TEXT NOT NULL CHECK (status IN ('pending', 'accepted', 'rejected', 'superseded')),
    created_at     TEXT NOT NULL,
    reviewed_at    TEXT,
    metadata       TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO proposals_v5 (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
SELECT id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata FROM proposals;
DROP TABLE proposals;
ALTER TABLE proposals_v5 RENAME TO proposals;
CREATE INDEX idx_proposals_status_created ON proposals (status, created_at DESC);
CREATE INDEX idx_proposals_type_created ON proposals (proposal_type, created_at DESC);
CREATE INDEX idx_proposals_source_task ON proposals (source_task_id);

CREATE TABLE cognitive_transitions_v5 (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('proposal', 'experience', 'memory', 'knowledge', 'seed', 'evaluation')),
    entity_id   TEXT NOT NULL,
    from_status TEXT NOT NULL DEFAULT '',
    to_status   TEXT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    trigger     TEXT NOT NULL DEFAULT '',
    actor       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    metadata    TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO cognitive_transitions_v5 (id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata)
SELECT id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata FROM cognitive_transitions;
DROP TABLE cognitive_transitions;
ALTER TABLE cognitive_transitions_v5 RENAME TO cognitive_transitions;
CREATE INDEX idx_cognitive_transitions_entity ON cognitive_transitions (entity_type, entity_id, created_at);
CREATE INDEX idx_cognitive_transitions_created ON cognitive_transitions (created_at DESC);

CREATE TABLE audit_logs_v5 (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('proposal', 'experience', 'memory', 'knowledge', 'seed', 'evaluation')),
    entity_id   TEXT NOT NULL,
    action      TEXT NOT NULL,
    actor       TEXT NOT NULL DEFAULT '',
    details     TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    metadata    TEXT NOT NULL DEFAULT '{}'
);
INSERT INTO audit_logs_v5 (id, entity_type, entity_id, action, actor, details, created_at, metadata)
SELECT id, entity_type, entity_id, action, actor, details, created_at, metadata FROM audit_logs;
DROP TABLE audit_logs;
ALTER TABLE audit_logs_v5 RENAME TO audit_logs;
CREATE INDEX idx_audit_logs_entity ON audit_logs (entity_type, entity_id, created_at);
CREATE INDEX idx_audit_logs_action_created ON audit_logs (action, created_at DESC);

-- Evaluation records: immutable evidence-backed assessments. An evaluation
-- never asserts causal contribution (causal_status is fixed to
-- 'not_established'); comparison-based conclusions require a comparison; and
-- kind-specific columns keep Experience evaluation separate from Seed
-- contribution evaluation.
CREATE TABLE evaluations (
    id                  TEXT PRIMARY KEY,
    kind                TEXT NOT NULL CHECK (kind IN ('experience', 'seed_contribution')),
    task_id             TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    task_description    TEXT NOT NULL DEFAULT '',
    context             TEXT NOT NULL DEFAULT '',
    experience_id       TEXT REFERENCES experiences(id) ON DELETE RESTRICT,
    seed_id             TEXT REFERENCES seeds(id) ON DELETE RESTRICT,
    seed_activation_id  TEXT REFERENCES seed_activations(id) ON DELETE RESTRICT,
    observed_behavior   TEXT NOT NULL DEFAULT '',
    task_outcome        TEXT NOT NULL,
    evidence_refs       TEXT NOT NULL DEFAULT '[]',
    has_comparison      INTEGER NOT NULL DEFAULT 0 CHECK (has_comparison IN (0, 1)),
    comparison          TEXT NOT NULL DEFAULT '',
    comparison_task_id  TEXT REFERENCES tasks(id) ON DELETE RESTRICT,
    conclusion          TEXT NOT NULL CHECK (conclusion IN ('inconclusive', 'not_attributed', 'consistent_with_comparison', 'inconsistent_with_comparison')),
    causal_status       TEXT NOT NULL DEFAULT 'not_established' CHECK (causal_status = 'not_established'),
    created_at          TEXT NOT NULL,
    metadata            TEXT NOT NULL DEFAULT '{}',
    CHECK (
        (kind = 'experience' AND experience_id IS NOT NULL AND seed_id IS NULL AND seed_activation_id IS NULL)
        OR
        (kind = 'seed_contribution' AND seed_id IS NOT NULL AND seed_activation_id IS NOT NULL)
    ),
    CHECK (
        (has_comparison = 1 AND (comparison <> '' OR comparison_task_id IS NOT NULL))
        OR
        (has_comparison = 0 AND comparison = '' AND comparison_task_id IS NULL)
    ),
    CHECK (conclusion NOT IN ('consistent_with_comparison', 'inconsistent_with_comparison') OR has_comparison = 1),
    CHECK (comparison_task_id IS NULL OR comparison_task_id <> task_id)
);
CREATE INDEX idx_evaluations_task_created ON evaluations (task_id, created_at DESC);
CREATE INDEX idx_evaluations_experience ON evaluations (experience_id);
CREATE INDEX idx_evaluations_seed_created ON evaluations (seed_id, created_at DESC);
CREATE INDEX idx_evaluations_activation ON evaluations (seed_activation_id);
CREATE INDEX idx_evaluations_kind_created ON evaluations (kind, created_at DESC);
CREATE INDEX idx_evaluations_created ON evaluations (created_at DESC);
