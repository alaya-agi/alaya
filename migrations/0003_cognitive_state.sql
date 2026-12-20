-- 0003_cognitive_state: Phase 3 cognitive state persistence.
--
-- Adds Experience, Memory, Knowledge, Seed, Proposal and the explicit
-- review/provenance records. Provenance links are relational join tables with
-- foreign keys and stable positions. Beliefs and seed_activations are deferred
-- to later phases where their runtime semantics are introduced; 0001 and 0002
-- remain immutable.

CREATE TABLE experiences (
    id            TEXT PRIMARY KEY,
    task_id       TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
    summary       TEXT NOT NULL,
    situation     TEXT NOT NULL DEFAULT '',
    actions       TEXT NOT NULL DEFAULT '[]',
    outcome       TEXT NOT NULL DEFAULT '',
    lessons       TEXT NOT NULL DEFAULT '[]',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    confidence    REAL NOT NULL CHECK (confidence >= 0.0 AND confidence <= 1.0),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    metadata      TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_experiences_task_created ON experiences (task_id, created_at DESC);

CREATE TABLE experience_source_events (
    experience_id TEXT NOT NULL REFERENCES experiences(id) ON DELETE CASCADE,
    event_id      TEXT NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    position      INTEGER NOT NULL,
    PRIMARY KEY (experience_id, event_id)
);
CREATE INDEX idx_experience_source_events_event ON experience_source_events (event_id);

CREATE TABLE memories (
    id          TEXT PRIMARY KEY,
    memory_type TEXT NOT NULL CHECK (memory_type IN ('episodic', 'semantic', 'procedural')),
    content     TEXT NOT NULL,
    summary     TEXT NOT NULL DEFAULT '',
    tags        TEXT NOT NULL DEFAULT '[]',
    status      TEXT NOT NULL CHECK (status IN ('active', 'superseded', 'archived')),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    metadata    TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_memories_type_status ON memories (memory_type, status);
CREATE INDEX idx_memories_status_created ON memories (status, created_at DESC);

CREATE TABLE memory_source_experiences (
    memory_id     TEXT NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    experience_id TEXT NOT NULL REFERENCES experiences(id) ON DELETE RESTRICT,
    position      INTEGER NOT NULL,
    PRIMARY KEY (memory_id, experience_id)
);
CREATE INDEX idx_memory_source_experiences_experience ON memory_source_experiences (experience_id);

CREATE TABLE memory_source_events (
    memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    event_id  TEXT NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    position  INTEGER NOT NULL,
    PRIMARY KEY (memory_id, event_id)
);
CREATE INDEX idx_memory_source_events_event ON memory_source_events (event_id);

CREATE TABLE knowledge (
    id            TEXT PRIMARY KEY,
    title         TEXT NOT NULL,
    claim         TEXT NOT NULL,
    explanation   TEXT NOT NULL DEFAULT '',
    context       TEXT NOT NULL DEFAULT '',
    evidence_refs TEXT NOT NULL DEFAULT '[]',
    confidence    REAL NOT NULL CHECK (confidence >= 0.0 AND confidence <= 1.0),
    limitations   TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL CHECK (status IN ('candidate', 'supported', 'validated', 'rejected', 'deprecated')),
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    metadata      TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_knowledge_status_updated ON knowledge (status, updated_at DESC);
CREATE INDEX idx_knowledge_created ON knowledge (created_at DESC);

CREATE TABLE knowledge_source_memories (
    knowledge_id TEXT NOT NULL REFERENCES knowledge(id) ON DELETE CASCADE,
    memory_id    TEXT NOT NULL REFERENCES memories(id) ON DELETE RESTRICT,
    position     INTEGER NOT NULL,
    PRIMARY KEY (knowledge_id, memory_id)
);
CREATE INDEX idx_knowledge_source_memories_memory ON knowledge_source_memories (memory_id);

CREATE TABLE seeds (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL,
    disposition     TEXT NOT NULL,
    applicability   TEXT NOT NULL DEFAULT '',
    expected_effect TEXT NOT NULL DEFAULT '',
    origin_type     TEXT NOT NULL,
    strength        REAL NOT NULL CHECK (strength >= 0.0 AND strength <= 1.0),
    confidence      REAL NOT NULL CHECK (confidence >= 0.0 AND confidence <= 1.0),
    maturity        REAL NOT NULL CHECK (maturity >= 0.0 AND maturity <= 1.0),
    status          TEXT NOT NULL CHECK (status IN ('candidate', 'validated', 'active', 'deprecated', 'retired')),
    lineage         TEXT NOT NULL DEFAULT '[]',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    metadata        TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_seeds_status_created ON seeds (status, created_at DESC);
CREATE INDEX idx_seeds_origin_created ON seeds (origin_type, created_at DESC);

CREATE TABLE seed_source_experiences (
    seed_id       TEXT NOT NULL REFERENCES seeds(id) ON DELETE CASCADE,
    experience_id TEXT NOT NULL REFERENCES experiences(id) ON DELETE RESTRICT,
    position      INTEGER NOT NULL,
    PRIMARY KEY (seed_id, experience_id)
);
CREATE INDEX idx_seed_source_experiences_experience ON seed_source_experiences (experience_id);

CREATE TABLE seed_source_knowledge (
    seed_id      TEXT NOT NULL REFERENCES seeds(id) ON DELETE CASCADE,
    knowledge_id TEXT NOT NULL REFERENCES knowledge(id) ON DELETE RESTRICT,
    position     INTEGER NOT NULL,
    PRIMARY KEY (seed_id, knowledge_id)
);
CREATE INDEX idx_seed_source_knowledge_knowledge ON seed_source_knowledge (knowledge_id);

CREATE TABLE proposals (
    id             TEXT PRIMARY KEY,
    proposal_type  TEXT NOT NULL CHECK (proposal_type IN ('experience', 'memory', 'knowledge', 'seed')),
    payload        TEXT NOT NULL,
    source_task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    evidence_refs  TEXT NOT NULL DEFAULT '[]',
    status         TEXT NOT NULL CHECK (status IN ('pending', 'accepted', 'rejected', 'superseded')),
    created_at     TEXT NOT NULL,
    reviewed_at    TEXT,
    metadata       TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_proposals_status_created ON proposals (status, created_at DESC);
CREATE INDEX idx_proposals_type_created ON proposals (proposal_type, created_at DESC);
CREATE INDEX idx_proposals_source_task ON proposals (source_task_id);

CREATE TABLE cognitive_transitions (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('proposal', 'experience', 'memory', 'knowledge', 'seed')),
    entity_id   TEXT NOT NULL,
    from_status TEXT NOT NULL DEFAULT '',
    to_status   TEXT NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    trigger     TEXT NOT NULL DEFAULT '',
    actor       TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    metadata    TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_cognitive_transitions_entity ON cognitive_transitions (entity_type, entity_id, created_at);
CREATE INDEX idx_cognitive_transitions_created ON cognitive_transitions (created_at DESC);

CREATE TABLE audit_logs (
    id          TEXT PRIMARY KEY,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('proposal', 'experience', 'memory', 'knowledge', 'seed')),
    entity_id   TEXT NOT NULL,
    action      TEXT NOT NULL,
    actor       TEXT NOT NULL DEFAULT '',
    details     TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    metadata    TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_audit_logs_entity ON audit_logs (entity_type, entity_id, created_at);
CREATE INDEX idx_audit_logs_action_created ON audit_logs (action, created_at DESC);
