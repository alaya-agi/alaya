package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
)

// timestampLayout is a fixed-width UTC RFC3339 layout so that SQLite
// lexicographic ordering and range comparisons match chronological order.
const timestampLayout = "2006-01-02T15:04:05.000000000Z"

// LifecycleStore implements lifecycle.Store on top of SQLite. It is stateless
// apart from the database handle and safe for concurrent use through the
// database/sql connection pool.
type LifecycleStore struct {
	db *sql.DB
}

// NewLifecycleStore wraps db as a lifecycle persistence adapter.
func NewLifecycleStore(db *sql.DB) *LifecycleStore {
	return &LifecycleStore{db: db}
}

// Transaction runs fn in a single SQLite transaction. The DSN uses
// _txlock=immediate so the write lock is taken at BEGIN; concurrent writers
// therefore queue on busy_timeout instead of failing on lock upgrade.
func (s *LifecycleStore) Transaction(ctx context.Context, fn func(tx lifecycle.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin lifecycle transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&lifecycleTx{tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		if conflict := mapEventConstraintError(err); conflict != err {
			return conflict
		}
		return fmt.Errorf("commit lifecycle transaction: %w", err)
	}
	return nil
}

func (s *LifecycleStore) ListAgents(ctx context.Context, limit int) ([]agent.Agent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, provider, version, created_at, metadata
		 FROM agents ORDER BY created_at ASC, id ASC LIMIT ?`,
		normalizeStoreLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer rows.Close()
	var out []agent.Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, fmt.Errorf("list agents: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	return out, nil
}

func (s *LifecycleStore) ListSessions(ctx context.Context, filter lifecycle.SessionFilter) ([]session.Session, error) {
	var where []string
	var args []any
	if filter.AgentID != "" {
		where = append(where, "agent_id = ?")
		args = append(args, filter.AgentID)
	}
	query := `SELECT id, agent_id, started_at, ended_at, status, metadata FROM sessions`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY started_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()
	var out []session.Session
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("list sessions: %w", err)
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return out, nil
}

func (s *LifecycleStore) ListTasks(ctx context.Context, filter lifecycle.TaskFilter) ([]task.Task, error) {
	var where []string
	var args []any
	if filter.AgentID != "" {
		where = append(where, "agent_id = ?")
		args = append(args, filter.AgentID)
	}
	if filter.SessionID != "" {
		where = append(where, "session_id = ?")
		args = append(args, filter.SessionID)
	}
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, string(filter.Status))
	}
	query := `SELECT id, session_id, agent_id, title, description, goal, status, started_at, completed_at, metadata FROM tasks`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY started_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()
	var out []task.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, fmt.Errorf("list tasks: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	return out, nil
}

func (s *LifecycleStore) ListEvents(ctx context.Context, filter lifecycle.EventFilter) ([]event.LifecycleEvent, error) {
	var where []string
	var args []any
	if filter.AgentID != "" {
		where = append(where, "agent_id = ?")
		args = append(args, filter.AgentID)
	}
	if filter.SessionID != "" {
		where = append(where, "session_id = ?")
		args = append(args, filter.SessionID)
	}
	if filter.TaskID != "" {
		where = append(where, "task_id = ?")
		args = append(args, filter.TaskID)
	}
	if filter.EventType != "" {
		where = append(where, "event_type = ?")
		args = append(args, filter.EventType)
	}
	if filter.CorrelationID != "" {
		where = append(where, "correlation_id = ?")
		args = append(args, filter.CorrelationID)
	}
	query := eventSelectColumns + " FROM events"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY occurred_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()
	var out []event.LifecycleEvent
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("list events: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	return out, nil
}

func (s *LifecycleStore) GetEvent(ctx context.Context, id string) (*event.LifecycleEvent, error) {
	return getEvent(ctx, s.db, "id", id)
}

func (s *LifecycleStore) GetEventByIdempotencyKey(ctx context.Context, key string) (*event.LifecycleEvent, error) {
	return getEvent(ctx, s.db, "idempotency_key", key)
}

const eventSelectColumns = `SELECT id, protocol_version, source_provider, source_adapter,
	source_provider_version, agent_id, session_id, task_id, event_type,
	occurred_at, observed_at, payload, raw_event, correlation_id,
	idempotency_key, reliability, metadata`

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getEvent(ctx context.Context, q queryRower, column, value string) (*event.LifecycleEvent, error) {
	row := q.QueryRowContext(ctx, eventSelectColumns+" FROM events WHERE "+column+" = ?", value)
	evt, err := scanEvent(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: event with %s %q", lifecycle.ErrNotFound, column, value)
		}
		return nil, fmt.Errorf("load event by %s: %w", column, err)
	}
	return &evt, nil
}

// lifecycleTx implements lifecycle.Tx on one SQLite transaction.
type lifecycleTx struct {
	tx *sql.Tx
}

func (t *lifecycleTx) GetAgent(ctx context.Context, id string) (*agent.Agent, error) {
	row := t.tx.QueryRowContext(ctx,
		`SELECT id, name, provider, version, created_at, metadata FROM agents WHERE id = ?`, id)
	a, err := scanAgent(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: agent %q", lifecycle.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load agent %q: %w", id, err)
	}
	return &a, nil
}

func (t *lifecycleTx) CreateAgent(ctx context.Context, a agent.Agent) error {
	metadata, err := encodeMetadata(a.Metadata)
	if err != nil {
		return fmt.Errorf("encode agent metadata: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO agents (id, name, provider, version, created_at, metadata) VALUES (?, ?, ?, ?, ?, ?)`,
		a.ID, a.Name, a.Provider, a.Version, formatTimestamp(a.CreatedAt), metadata)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: agents.id") {
			return fmt.Errorf("%w: agent %q", lifecycle.ErrAgentConflict, a.ID)
		}
		return fmt.Errorf("insert agent %q: %w", a.ID, err)
	}
	return nil
}

func (t *lifecycleTx) GetSession(ctx context.Context, id string) (*session.Session, error) {
	row := t.tx.QueryRowContext(ctx,
		`SELECT id, agent_id, started_at, ended_at, status, metadata FROM sessions WHERE id = ?`, id)
	sess, err := scanSession(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: session %q", lifecycle.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load session %q: %w", id, err)
	}
	return &sess, nil
}

func (t *lifecycleTx) CreateSession(ctx context.Context, s session.Session) error {
	metadata, err := encodeMetadata(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode session metadata: %w", err)
	}
	var endedAt any
	if s.EndedAt != nil {
		endedAt = formatTimestamp(*s.EndedAt)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO sessions (id, agent_id, status, started_at, ended_at, metadata) VALUES (?, ?, ?, ?, ?, ?)`,
		s.ID, s.AgentID, string(s.Status), formatTimestamp(s.StartedAt), endedAt, metadata)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: sessions.id") {
			return fmt.Errorf("%w: session %q", lifecycle.ErrSessionConflict, s.ID)
		}
		return fmt.Errorf("insert session %q: %w", s.ID, err)
	}
	return nil
}

func (t *lifecycleTx) UpdateSession(ctx context.Context, s session.Session) error {
	metadata, err := encodeMetadata(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode session metadata: %w", err)
	}
	var endedAt any
	if s.EndedAt != nil {
		endedAt = formatTimestamp(*s.EndedAt)
	}
	res, err := t.tx.ExecContext(ctx,
		`UPDATE sessions SET status = ?, started_at = ?, ended_at = ?, metadata = ? WHERE id = ?`,
		string(s.Status), formatTimestamp(s.StartedAt), endedAt, metadata, s.ID)
	if err != nil {
		return fmt.Errorf("update session %q: %w", s.ID, err)
	}
	if err := requireAffected(res, "session", s.ID); err != nil {
		return err
	}
	return nil
}

func (t *lifecycleTx) SessionProjectionInputs(ctx context.Context, sessionID string) (session.ProjectionInputs, error) {
	rows, err := t.tx.QueryContext(ctx,
		`SELECT event_type, occurred_at FROM events WHERE session_id = ?`, sessionID)
	if err != nil {
		return session.ProjectionInputs{}, fmt.Errorf("list session events: %w", err)
	}
	defer rows.Close()
	var out session.ProjectionInputs
	for rows.Next() {
		var eventType, occurredAt string
		if err := rows.Scan(&eventType, &occurredAt); err != nil {
			return session.ProjectionInputs{}, fmt.Errorf("scan session event: %w", err)
		}
		at, err := parseTimestamp(occurredAt)
		if err != nil {
			return session.ProjectionInputs{}, fmt.Errorf("session %q event occurred_at: %w", sessionID, err)
		}
		out.All = append(out.All, at)
		switch event.EventType(eventType) {
		case event.EventSessionStarted:
			out.Starts = append(out.Starts, at)
		case event.EventSessionEnded:
			out.Ends = append(out.Ends, at)
		}
	}
	if err := rows.Err(); err != nil {
		return session.ProjectionInputs{}, fmt.Errorf("list session events: %w", err)
	}
	return out, nil
}

func (t *lifecycleTx) GetTask(ctx context.Context, id string) (*task.Task, error) {
	row := t.tx.QueryRowContext(ctx,
		taskSelectColumns+` FROM tasks WHERE id = ?`, id)
	tk, err := scanTask(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: task %q", lifecycle.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load task %q: %w", id, err)
	}
	return &tk, nil
}

const taskSelectColumns = `SELECT id, session_id, agent_id, title, description, goal, status, started_at, completed_at, metadata`

func (t *lifecycleTx) FindActiveTaskBySession(ctx context.Context, sessionID string) (*task.Task, error) {
	row := t.tx.QueryRowContext(ctx,
		taskSelectColumns+` FROM tasks WHERE session_id = ? AND status = 'active' ORDER BY started_at DESC, id DESC LIMIT 1`,
		sessionID)
	tk, err := scanTask(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: no active task in session %q", lifecycle.ErrNotFound, sessionID)
		}
		return nil, fmt.Errorf("find active task for session %q: %w", sessionID, err)
	}
	return &tk, nil
}

func (t *lifecycleTx) FindTaskByCorrelationID(ctx context.Context, correlationID string) (*task.Task, error) {
	rows, err := t.tx.QueryContext(ctx,
		`SELECT DISTINCT task_id FROM events WHERE correlation_id = ? AND task_id IS NOT NULL LIMIT 2`,
		correlationID)
	if err != nil {
		return nil, fmt.Errorf("find task for correlation id %q: %w", correlationID, err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("find task for correlation id %q: %w", correlationID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("find task for correlation id %q: %w", correlationID, err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("find task for correlation id %q: %w", correlationID, err)
	}
	switch len(ids) {
	case 0:
		return nil, fmt.Errorf("%w: no task with correlation id %q", lifecycle.ErrNotFound, correlationID)
	case 1:
		return t.GetTask(ctx, ids[0])
	default:
		return nil, fmt.Errorf("%w: correlation id %q", lifecycle.ErrAmbiguousCorrelation, correlationID)
	}
}

func (t *lifecycleTx) CreateTask(ctx context.Context, tk task.Task) error {
	metadata, err := encodeMetadata(tk.Metadata)
	if err != nil {
		return fmt.Errorf("encode task metadata: %w", err)
	}
	var sessionID any
	if tk.SessionID != "" {
		sessionID = tk.SessionID
	}
	var completedAt any
	if tk.CompletedAt != nil {
		completedAt = formatTimestamp(*tk.CompletedAt)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO tasks (id, session_id, agent_id, title, description, goal, status, started_at, completed_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tk.ID, sessionID, tk.AgentID, tk.Title, tk.Description, tk.Goal,
		string(tk.Status), formatTimestamp(tk.StartedAt), completedAt, metadata)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: tasks.id") {
			return fmt.Errorf("%w: task %q", lifecycle.ErrTaskConflict, tk.ID)
		}
		return fmt.Errorf("insert task %q: %w", tk.ID, err)
	}
	return nil
}

func (t *lifecycleTx) UpdateTask(ctx context.Context, tk task.Task) error {
	metadata, err := encodeMetadata(tk.Metadata)
	if err != nil {
		return fmt.Errorf("encode task metadata: %w", err)
	}
	var sessionID any
	if tk.SessionID != "" {
		sessionID = tk.SessionID
	}
	var completedAt any
	if tk.CompletedAt != nil {
		completedAt = formatTimestamp(*tk.CompletedAt)
	}
	res, err := t.tx.ExecContext(ctx,
		`UPDATE tasks SET session_id = ?, agent_id = ?, title = ?, description = ?, goal = ?, status = ?, started_at = ?, completed_at = ?, metadata = ?
		 WHERE id = ?`,
		sessionID, tk.AgentID, tk.Title, tk.Description, tk.Goal,
		string(tk.Status), formatTimestamp(tk.StartedAt), completedAt, metadata, tk.ID)
	if err != nil {
		return fmt.Errorf("update task %q: %w", tk.ID, err)
	}
	if err := requireAffected(res, "task", tk.ID); err != nil {
		return err
	}
	return nil
}

func (t *lifecycleTx) FindEventByIdempotencyKey(ctx context.Context, key string) (*event.LifecycleEvent, error) {
	return getEvent(ctx, t.tx, "idempotency_key", key)
}

func (t *lifecycleTx) FindEventByID(ctx context.Context, id string) (*event.LifecycleEvent, error) {
	return getEvent(ctx, t.tx, "id", id)
}

func (t *lifecycleTx) PurgeRawPayloads(ctx context.Context, before time.Time) (int64, error) {
	res, err := t.tx.ExecContext(ctx,
		`UPDATE events SET raw_event = NULL WHERE raw_event IS NOT NULL AND created_at < ?`,
		formatTimestamp(before))
	if err != nil {
		return 0, fmt.Errorf("purge raw payloads before %s: %w", formatTimestamp(before), err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("count purged raw payloads: %w", err)
	}
	return n, nil
}

func (t *lifecycleTx) InsertEvent(ctx context.Context, e event.LifecycleEvent) error {
	metadata, err := encodeMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("encode event metadata: %w", err)
	}
	var sessionID any
	if e.SessionID != "" {
		sessionID = e.SessionID
	}
	var taskID any
	if e.TaskID != "" {
		taskID = e.TaskID
	}
	var rawEvent any
	if len(e.RawEvent) > 0 {
		rawEvent = string(e.RawEvent)
	}
	payload := string(e.Payload)
	if payload == "" {
		payload = "{}"
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO events (id, protocol_version, source_provider, source_adapter, source_provider_version,
		   agent_id, session_id, task_id, event_type, occurred_at, observed_at, payload, raw_event,
		   correlation_id, idempotency_key, reliability, metadata, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.ProtocolVersion, e.Source.Provider, e.Source.Adapter, e.Source.ProviderVersion,
		e.AgentID, sessionID, taskID, string(e.EventType), formatTimestamp(e.OccurredAt), formatTimestamp(e.ObservedAt),
		payload, rawEvent, e.CorrelationID, e.IdempotencyKey, string(e.Reliability), metadata,
		formatTimestamp(time.Now().UTC()))
	if err != nil {
		return mapEventConstraintError(fmt.Errorf("insert event %q: %w", e.ID, err))
	}
	return nil
}

func requireAffected(res sql.Result, kind, id string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected for %s %q: %w", kind, id, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s %q", lifecycle.ErrNotFound, kind, id)
	}
	return nil
}

// mapEventConstraintError translates SQLite UNIQUE constraint failures on the
// events table into lifecycle sentinel errors for identity conflicts.
func mapEventConstraintError(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if !strings.Contains(msg, "UNIQUE constraint failed") {
		return err
	}
	switch {
	case strings.Contains(msg, "events.idempotency_key"):
		return fmt.Errorf("%w: %v", lifecycle.ErrDuplicateIdempotencyKey, err)
	case strings.Contains(msg, "events.id"):
		return fmt.Errorf("%w: %v", lifecycle.ErrDuplicateEventID, err)
	}
	return err
}

func normalizeStoreLimit(limit int) int {
	if limit <= 0 {
		return 50
	}
	if limit > 1000 {
		return 1000
	}
	return limit
}

func formatTimestamp(t time.Time) string {
	return t.UTC().Format(timestampLayout)
}

func parseTimestamp(value string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", value, err)
	}
	return t.UTC(), nil
}

func encodeMetadata(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeMetadata(raw string, dst *map[string]string) error {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		*dst = map[string]string{}
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return fmt.Errorf("decode metadata: %w", err)
	}
	if m == nil {
		m = map[string]string{}
	}
	*dst = m
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAgent(sc rowScanner) (agent.Agent, error) {
	var a agent.Agent
	var createdAt, metadata string
	if err := sc.Scan(&a.ID, &a.Name, &a.Provider, &a.Version, &createdAt, &metadata); err != nil {
		return agent.Agent{}, err
	}
	t, err := parseTimestamp(createdAt)
	if err != nil {
		return agent.Agent{}, fmt.Errorf("agent %q created_at: %w", a.ID, err)
	}
	a.CreatedAt = t
	if err := decodeMetadata(metadata, &a.Metadata); err != nil {
		return agent.Agent{}, fmt.Errorf("agent %q: %w", a.ID, err)
	}
	return a, nil
}

func scanSession(sc rowScanner) (session.Session, error) {
	var s session.Session
	var startedAt, metadata string
	var endedAt sql.NullString
	if err := sc.Scan(&s.ID, &s.AgentID, &startedAt, &endedAt, &s.Status, &metadata); err != nil {
		return session.Session{}, err
	}
	started, err := parseTimestamp(startedAt)
	if err != nil {
		return session.Session{}, fmt.Errorf("session %q started_at: %w", s.ID, err)
	}
	s.StartedAt = started
	if endedAt.Valid && endedAt.String != "" {
		ended, err := parseTimestamp(endedAt.String)
		if err != nil {
			return session.Session{}, fmt.Errorf("session %q ended_at: %w", s.ID, err)
		}
		s.EndedAt = &ended
	}
	if err := decodeMetadata(metadata, &s.Metadata); err != nil {
		return session.Session{}, fmt.Errorf("session %q: %w", s.ID, err)
	}
	return s, nil
}

func scanTask(sc rowScanner) (task.Task, error) {
	var tk task.Task
	var sessionID sql.NullString
	var startedAt, metadata string
	var completedAt sql.NullString
	if err := sc.Scan(&tk.ID, &sessionID, &tk.AgentID, &tk.Title, &tk.Description, &tk.Goal,
		&tk.Status, &startedAt, &completedAt, &metadata); err != nil {
		return task.Task{}, err
	}
	if sessionID.Valid {
		tk.SessionID = sessionID.String
	}
	started, err := parseTimestamp(startedAt)
	if err != nil {
		return task.Task{}, fmt.Errorf("task %q started_at: %w", tk.ID, err)
	}
	tk.StartedAt = started
	if completedAt.Valid && completedAt.String != "" {
		completed, err := parseTimestamp(completedAt.String)
		if err != nil {
			return task.Task{}, fmt.Errorf("task %q completed_at: %w", tk.ID, err)
		}
		tk.CompletedAt = &completed
	}
	if err := decodeMetadata(metadata, &tk.Metadata); err != nil {
		return task.Task{}, fmt.Errorf("task %q: %w", tk.ID, err)
	}
	return tk, nil
}

func scanEvent(sc rowScanner) (event.LifecycleEvent, error) {
	var e event.LifecycleEvent
	var sessionID, taskID, rawEvent sql.NullString
	var occurredAt, observedAt, payload, metadata string
	if err := sc.Scan(
		&e.ID, &e.ProtocolVersion,
		&e.Source.Provider, &e.Source.Adapter, &e.Source.ProviderVersion,
		&e.AgentID, &sessionID, &taskID, &e.EventType,
		&occurredAt, &observedAt, &payload, &rawEvent,
		&e.CorrelationID, &e.IdempotencyKey, &e.Reliability, &metadata,
	); err != nil {
		return event.LifecycleEvent{}, err
	}
	if sessionID.Valid {
		e.SessionID = sessionID.String
	}
	if taskID.Valid {
		e.TaskID = taskID.String
	}
	if rawEvent.Valid && rawEvent.String != "" {
		e.RawEvent = json.RawMessage(rawEvent.String)
	}
	occurred, err := parseTimestamp(occurredAt)
	if err != nil {
		return event.LifecycleEvent{}, fmt.Errorf("event %q occurred_at: %w", e.ID, err)
	}
	observed, err := parseTimestamp(observedAt)
	if err != nil {
		return event.LifecycleEvent{}, fmt.Errorf("event %q observed_at: %w", e.ID, err)
	}
	e.OccurredAt = occurred
	e.ObservedAt = observed
	e.Payload = json.RawMessage(payload)
	if err := decodeMetadata(metadata, &e.Metadata); err != nil {
		return event.LifecycleEvent{}, fmt.Errorf("event %q: %w", e.ID, err)
	}
	return e, nil
}
