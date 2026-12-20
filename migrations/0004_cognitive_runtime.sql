-- 0004_cognitive_runtime: Phase 4 retrieval indexes and Seed activation records.
--
-- Adds persisted Seed activations and rebuildable FTS5 (trigram) search indexes
-- for Memories and Knowledge. The base tables remain authoritative; triggers
-- keep the FTS rows in sync and existing rows are backfilled. 0001-0003 remain
-- immutable.

CREATE TABLE seed_activations (
    id               TEXT PRIMARY KEY,
    seed_id          TEXT NOT NULL REFERENCES seeds(id) ON DELETE RESTRICT,
    task_id          TEXT NOT NULL,
    agent_id         TEXT NOT NULL DEFAULT '',
    session_id       TEXT NOT NULL DEFAULT '',
    relevance        REAL NOT NULL CHECK (relevance >= 0.0 AND relevance <= 1.0),
    activation       REAL NOT NULL CHECK (activation >= 0.0 AND activation <= 1.0),
    rationale        TEXT NOT NULL DEFAULT '',
    task_description TEXT NOT NULL DEFAULT '',
    context          TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    metadata         TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX idx_seed_activations_seed_created ON seed_activations (seed_id, created_at DESC);
CREATE INDEX idx_seed_activations_task_created ON seed_activations (task_id, created_at DESC);
CREATE INDEX idx_seed_activations_created ON seed_activations (created_at DESC);

-- FTS5 trigram indexes: substring matching for Latin and CJK queries.
CREATE VIRTUAL TABLE memory_fts USING fts5(
    memory_id UNINDEXED,
    content,
    summary,
    tags,
    tokenize = 'trigram'
);

CREATE VIRTUAL TABLE knowledge_fts USING fts5(
    knowledge_id UNINDEXED,
    title,
    claim,
    explanation,
    context,
    limitations,
    tokenize = 'trigram'
);

CREATE TRIGGER memories_fts_after_insert AFTER INSERT ON memories BEGIN
    INSERT INTO memory_fts (memory_id, content, summary, tags)
    VALUES (new.id, new.content, new.summary, new.tags);
END;

CREATE TRIGGER memories_fts_after_update AFTER UPDATE ON memories BEGIN
    DELETE FROM memory_fts WHERE memory_id = old.id;
    INSERT INTO memory_fts (memory_id, content, summary, tags)
    VALUES (new.id, new.content, new.summary, new.tags);
END;

CREATE TRIGGER memories_fts_after_delete AFTER DELETE ON memories BEGIN
    DELETE FROM memory_fts WHERE memory_id = old.id;
END;

CREATE TRIGGER knowledge_fts_after_insert AFTER INSERT ON knowledge BEGIN
    INSERT INTO knowledge_fts (knowledge_id, title, claim, explanation, context, limitations)
    VALUES (new.id, new.title, new.claim, new.explanation, new.context, new.limitations);
END;

CREATE TRIGGER knowledge_fts_after_update AFTER UPDATE ON knowledge BEGIN
    DELETE FROM knowledge_fts WHERE knowledge_id = old.id;
    INSERT INTO knowledge_fts (knowledge_id, title, claim, explanation, context, limitations)
    VALUES (new.id, new.title, new.claim, new.explanation, new.context, new.limitations);
END;

CREATE TRIGGER knowledge_fts_after_delete AFTER DELETE ON knowledge BEGIN
    DELETE FROM knowledge_fts WHERE knowledge_id = old.id;
END;

INSERT INTO memory_fts (memory_id, content, summary, tags)
SELECT id, content, summary, tags FROM memories;

INSERT INTO knowledge_fts (knowledge_id, title, claim, explanation, context, limitations)
SELECT id, title, claim, explanation, context, limitations FROM knowledge;
