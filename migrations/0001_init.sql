-- 0001_init: Phase 1 foundation metadata.
--
-- Domain tables (agents, sessions, tasks, events, experiences, memories,
-- knowledge, seeds, seed_activations, proposals, cognitive_transitions,
-- audit_logs) are added by later migrations together with the application
-- services that own them. See docs/IMPLEMENTATION_PLAN.md.

CREATE TABLE alaya_meta (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
