-- 0002_lifecycle_core: Phase 2 core domain persistence.
--
-- Adds the minimum tables required by the Unified Agent Lifecycle Event
-- Protocol: agents, sessions, tasks and events, plus indexes for common
-- lookup patterns (active task per session, event history per task/session/
-- agent, event type and correlation ID lookups, idempotency enforcement).
--
-- 0001_init.sql is intentionally left untouched: applied migrations are
-- immutable and checksum-verified by the migration runner.

CREATE TABLE agents (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    provider   TEXT NOT NULL,
    version    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    metadata   TEXT NOT NULL DEFAULT '{}'
);

CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    agent_id   TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    status     TEXT NOT NULL CHECK (status IN ('active', 'ended')),
    started_at TEXT NOT NULL,
    ended_at   TEXT,
    metadata   TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_sessions_agent_started ON sessions (agent_id, started_at DESC);
CREATE INDEX idx_sessions_status ON sessions (status);

CREATE TABLE tasks (
    id           TEXT PRIMARY KEY,
    session_id   TEXT REFERENCES sessions(id) ON DELETE SET NULL,
    agent_id     TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    goal         TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL CHECK (status IN ('active', 'completed', 'failed', 'aborted')),
    started_at   TEXT NOT NULL,
    completed_at TEXT,
    metadata     TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX idx_tasks_session_status_started ON tasks (session_id, status, started_at DESC);
CREATE INDEX idx_tasks_agent_started ON tasks (agent_id, started_at DESC);
CREATE INDEX idx_tasks_status ON tasks (status);

CREATE TABLE events (
    id                      TEXT PRIMARY KEY,
    protocol_version        TEXT NOT NULL,
    source_provider         TEXT NOT NULL,
    source_adapter          TEXT NOT NULL,
    source_provider_version TEXT NOT NULL DEFAULT '',
    agent_id                TEXT NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    session_id              TEXT REFERENCES sessions(id) ON DELETE SET NULL,
    task_id                 TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    event_type              TEXT NOT NULL,
    occurred_at             TEXT NOT NULL,
    observed_at             TEXT NOT NULL,
    payload                 TEXT NOT NULL,
    raw_event               TEXT,
    correlation_id          TEXT NOT NULL DEFAULT '',
    idempotency_key         TEXT NOT NULL UNIQUE,
    reliability             TEXT NOT NULL CHECK (reliability IN ('authoritative', 'observed', 'inferred')),
    metadata                TEXT NOT NULL DEFAULT '{}',
    created_at              TEXT NOT NULL
);

CREATE INDEX idx_events_task_occurred ON events (task_id, occurred_at DESC);
CREATE INDEX idx_events_session_occurred ON events (session_id, occurred_at DESC);
CREATE INDEX idx_events_agent_occurred ON events (agent_id, occurred_at DESC);
CREATE INDEX idx_events_type_occurred ON events (event_type, occurred_at DESC);
CREATE INDEX idx_events_correlation ON events (correlation_id);
CREATE INDEX idx_events_occurred ON events (occurred_at DESC);
