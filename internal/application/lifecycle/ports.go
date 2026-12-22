// Package lifecycle implements the application services of the Unified Agent
// Lifecycle Event Protocol: idempotent event ingestion, session/task
// correlation and read-side queries.
//
// Persistence is accessed through the Store/Tx ports declared here; adapters
// such as internal/storage/sqlite implement them. This package never imports
// SQLite, MCP or Agent-specific integrations.
package lifecycle

import (
	"context"
	"errors"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
)

// Sentinel errors returned by Store implementations and the services.
var (
	// ErrNotFound is returned when a requested record does not exist.
	ErrNotFound = errors.New("lifecycle: not found")
	// ErrDuplicateIdempotencyKey is returned by persistence when the event
	// idempotency key already exists (database uniqueness enforcement).
	ErrDuplicateIdempotencyKey = errors.New("lifecycle: duplicate idempotency key")
	// ErrDuplicateEventID is returned when the event ID already exists with a
	// different idempotency key.
	ErrDuplicateEventID = errors.New("lifecycle: duplicate event id")
	// ErrEventIDConflict is returned when an event ID is reused for a different
	// logical event.
	ErrEventIDConflict = errors.New("lifecycle: event id conflict")
	// ErrAmbiguousCorrelation is returned when one correlation ID maps to more
	// than one task.
	ErrAmbiguousCorrelation = errors.New("lifecycle: correlation id maps to multiple tasks")
	// ErrTaskConflict is returned instead of merging unrelated tasks.
	ErrTaskConflict = errors.New("lifecycle: task conflict")
	// ErrSessionConflict is returned instead of merging unrelated sessions.
	ErrSessionConflict = errors.New("lifecycle: session conflict")
	// ErrSessionLifecycleConflict is returned when occurrence times of session
	// lifecycle events contradict the derived session state (for example a
	// session.started event that occurred after the session ended).
	ErrSessionLifecycleConflict = errors.New("lifecycle: session lifecycle conflict")
	// ErrAgentConflict is returned instead of merging unrelated agents.
	ErrAgentConflict = errors.New("lifecycle: agent conflict")
)

// Reserved event metadata keys written by ingestion. The "alaya." namespace is
// reserved for ALAYA annotations; producer metadata should not use it.
const (
	// MetaCorrelationBasis records which correlation rule assigned the task.
	MetaCorrelationBasis = "alaya.correlation.basis"
	// MetaAssociationReliability records whether the task association was
	// explicit or inferred.
	MetaAssociationReliability = "alaya.association.reliability"
	// MetaTaskOrigin records how a task row was first created: explicit ID,
	// correlation ID or inferred from a session-scoped initiating event.
	MetaTaskOrigin = "alaya.task.origin"
	// MetaTaskIDSource records where an explicit task ID came from when the
	// event adapter supplied that information (for example hook_option).
	MetaTaskIDSource = "alaya.task.id_source"

	AssociationExplicit = "explicit"
	AssociationInferred = "inferred"

	TaskOriginExplicit    = "explicit"
	TaskOriginCorrelation = "correlation"
	TaskOriginInferred    = "inferred"
)

// CorrelationBasis identifies which rule of the task correlation priority
// order (spec §7.5) determined the event's task.
type CorrelationBasis string

const (
	// BasisExplicitTaskID: rule 1, the event carried an explicit task ID.
	BasisExplicitTaskID CorrelationBasis = "explicit_task_id"
	// BasisCorrelationID: rule 2, the event carried an explicit correlation ID.
	BasisCorrelationID CorrelationBasis = "correlation_id"
	// BasisActiveSessionTask: rule 3, existing active task in the same session.
	BasisActiveSessionTask CorrelationBasis = "active_session_task"
	// BasisNewTask: rule 4, a new task was created because no task existed.
	BasisNewTask CorrelationBasis = "new_task"
	// BasisUnassigned: session-scoped event with no explicit task or
	// correlation ID; it is stored without a task association.
	BasisUnassigned CorrelationBasis = "unassigned"
)

// SessionFilter narrows session listings.
type SessionFilter struct {
	AgentID string
	Limit   int
}

// TaskFilter narrows task listings.
type TaskFilter struct {
	AgentID   string
	SessionID string
	Status    task.Status
	Limit     int
}

// EventFilter narrows event listings.
type EventFilter struct {
	AgentID       string
	SessionID     string
	TaskID        string
	EventType     string
	CorrelationID string
	Limit         int
}

// Store is the persistence port required by lifecycle services.
type Store interface {
	// Transaction runs fn atomically. Returning an error from fn rolls the
	// transaction back and returns that error.
	Transaction(ctx context.Context, fn func(tx Tx) error) error

	ListAgents(ctx context.Context, limit int) ([]agent.Agent, error)
	ListSessions(ctx context.Context, filter SessionFilter) ([]session.Session, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]task.Task, error)
	ListEvents(ctx context.Context, filter EventFilter) ([]event.LifecycleEvent, error)
	GetEvent(ctx context.Context, id string) (*event.LifecycleEvent, error)
	GetEventByIdempotencyKey(ctx context.Context, key string) (*event.LifecycleEvent, error)
}

// Tx is the transactional persistence view passed to Store.Transaction. It is
// valid only for the duration of the callback.
type Tx interface {
	GetAgent(ctx context.Context, id string) (*agent.Agent, error)
	CreateAgent(ctx context.Context, a agent.Agent) error

	GetSession(ctx context.Context, id string) (*session.Session, error)
	CreateSession(ctx context.Context, s session.Session) error
	UpdateSession(ctx context.Context, s session.Session) error
	// SessionProjectionInputs returns the occurrence times of all accepted
	// events carrying sessionID, split into session.started, session.ended and
	// all events, so the session projection can be recomputed deterministically
	// from the immutable event history inside the ingestion transaction.
	SessionProjectionInputs(ctx context.Context, sessionID string) (session.ProjectionInputs, error)

	GetTask(ctx context.Context, id string) (*task.Task, error)
	// FindActiveTaskBySession returns the most recently started active task in
	// the session, or ErrNotFound.
	FindActiveTaskBySession(ctx context.Context, sessionID string) (*task.Task, error)
	// FindTaskByCorrelationID returns the task associated with previously
	// ingested events carrying correlationID, ErrNotFound, or
	// ErrAmbiguousCorrelation.
	FindTaskByCorrelationID(ctx context.Context, correlationID string) (*task.Task, error)
	CreateTask(ctx context.Context, t task.Task) error
	UpdateTask(ctx context.Context, t task.Task) error

	FindEventByIdempotencyKey(ctx context.Context, key string) (*event.LifecycleEvent, error)
	FindEventByID(ctx context.Context, id string) (*event.LifecycleEvent, error)
	InsertEvent(ctx context.Context, e event.LifecycleEvent) error
	// PurgeRawPayloads clears raw_event on events created before the given
	// cutoff and returns the number of rows cleared. Normalized events,
	// payloads and provenance are never modified.
	PurgeRawPayloads(ctx context.Context, before time.Time) (int64, error)
}
