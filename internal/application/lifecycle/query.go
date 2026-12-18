package lifecycle

import (
	"context"
	"fmt"
	"strings"

	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
)

const (
	defaultListLimit = 50
	maxListLimit     = 1000
)

// QueryService provides read access to agents, sessions, tasks and events.
type QueryService struct {
	store Store
}

// NewQueryService creates a query service backed by store.
func NewQueryService(store Store) *QueryService {
	return &QueryService{store: store}
}

// ListAgents returns agents ordered by creation time, oldest first.
func (q *QueryService) ListAgents(ctx context.Context, limit int) ([]agent.Agent, error) {
	items, err := q.store.ListAgents(ctx, normalizeLimit(limit))
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []agent.Agent{}
	}
	return items, nil
}

// ListSessions returns sessions ordered by start time, most recent first.
func (q *QueryService) ListSessions(ctx context.Context, filter SessionFilter) ([]session.Session, error) {
	filter.AgentID = strings.TrimSpace(filter.AgentID)
	filter.Limit = normalizeLimit(filter.Limit)
	items, err := q.store.ListSessions(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []session.Session{}
	}
	return items, nil
}

// ListTasks returns tasks ordered by start time, most recent first.
func (q *QueryService) ListTasks(ctx context.Context, filter TaskFilter) ([]task.Task, error) {
	filter.AgentID = strings.TrimSpace(filter.AgentID)
	filter.SessionID = strings.TrimSpace(filter.SessionID)
	filter.Limit = normalizeLimit(filter.Limit)
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("unsupported task status %q (supported: active, completed, failed, aborted)", filter.Status)
	}
	items, err := q.store.ListTasks(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []task.Task{}
	}
	return items, nil
}

// ListEvents returns events ordered by occurrence time, most recent first.
// Filter values are matched exactly; empty fields are ignored.
func (q *QueryService) ListEvents(ctx context.Context, filter EventFilter) ([]event.LifecycleEvent, error) {
	filter.AgentID = strings.TrimSpace(filter.AgentID)
	filter.SessionID = strings.TrimSpace(filter.SessionID)
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	filter.EventType = strings.TrimSpace(filter.EventType)
	filter.CorrelationID = strings.TrimSpace(filter.CorrelationID)
	filter.Limit = normalizeLimit(filter.Limit)
	items, err := q.store.ListEvents(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []event.LifecycleEvent{}
	}
	return items, nil
}

// GetEvent loads one event by ID.
func (q *QueryService) GetEvent(ctx context.Context, id string) (*event.LifecycleEvent, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("event id is required")
	}
	return q.store.GetEvent(ctx, id)
}

func normalizeLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultListLimit
	case limit > maxListLimit:
		return maxListLimit
	default:
		return limit
	}
}
