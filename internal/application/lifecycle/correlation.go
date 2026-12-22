package lifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alaya-agi/alaya/internal/domain/agent"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/session"
	"github.com/alaya-agi/alaya/internal/domain/task"
)

// correlate ensures the agent and session exist, resolves the task using the
// spec §7.5 priority order, applies lifecycle state changes and records the
// resolved task/session IDs on evt.
func (s *IngestionService) correlate(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) (TaskCorrelation, error) {
	if err := s.ensureAgent(ctx, tx, evt, now); err != nil {
		return TaskCorrelation{}, err
	}
	trackedSessionID := evt.SessionID
	if trackedSessionID != "" {
		if err := s.trackSession(ctx, tx, evt); err != nil {
			return TaskCorrelation{}, err
		}
	}

	corr, err := s.correlateTask(ctx, tx, evt, now)
	if err != nil {
		return TaskCorrelation{}, err
	}
	if corr.TaskID != "" {
		evt.TaskID = corr.TaskID
	}
	// Task correlation can resolve the session ID from an existing task. Keep
	// the session projection transactional with this event in that case too,
	// so the persisted event history and derived projection never diverge.
	if evt.SessionID != "" && evt.SessionID != trackedSessionID {
		if err := s.trackSession(ctx, tx, evt); err != nil {
			return TaskCorrelation{}, err
		}
	}
	return corr, nil
}

func (s *IngestionService) ensureAgent(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) error {
	existing, err := tx.GetAgent(ctx, evt.AgentID)
	switch {
	case err == nil:
		if existing.Provider != evt.Source.Provider {
			return fmt.Errorf("%w: agent %q is registered with provider %q, but the event source provider is %q",
				ErrAgentConflict, evt.AgentID, existing.Provider, evt.Source.Provider)
		}
		return nil
	case errors.Is(err, ErrNotFound):
		created := agent.Agent{
			ID:        evt.AgentID,
			Name:      evt.AgentID,
			Provider:  evt.Source.Provider,
			Version:   evt.Source.ProviderVersion,
			CreatedAt: now,
			Metadata:  map[string]string{},
		}
		created.Normalize()
		if err := created.Validate(); err != nil {
			return err
		}
		if err := tx.CreateAgent(ctx, created); err != nil {
			return fmt.Errorf("create agent %q: %w", evt.AgentID, err)
		}
		return nil
	default:
		return fmt.Errorf("load agent %q: %w", evt.AgentID, err)
	}
}

func (s *IngestionService) trackSession(ctx context.Context, tx Tx, evt *event.LifecycleEvent) error {
	sess, err := tx.GetSession(ctx, evt.SessionID)
	created := false
	switch {
	case err == nil:
		if sess.AgentID != evt.AgentID {
			return fmt.Errorf("%w: session %q belongs to agent %q, but the event agent is %q",
				ErrSessionConflict, evt.SessionID, sess.AgentID, evt.AgentID)
		}
	case errors.Is(err, ErrNotFound):
		sess = &session.Session{
			ID:       evt.SessionID,
			AgentID:  evt.AgentID,
			Metadata: map[string]string{},
		}
		created = true
	default:
		return fmt.Errorf("load session %q: %w", evt.SessionID, err)
	}

	// Recompute the session projection from the immutable event history plus
	// the current event inside the ingestion transaction. This makes the
	// projection deterministic under out-of-order ingestion: StartedAt is the
	// earliest observed session event, EndedAt is the earliest ended event and
	// Status is ended once any ended event is accepted. A stale session.started
	// can therefore never reopen an ended session. Contradictory occurrence
	// orders (a started event after the earliest ended event) return
	// ErrSessionLifecycleConflict and roll the transaction back.
	inputs, err := tx.SessionProjectionInputs(ctx, evt.SessionID)
	if err != nil {
		return fmt.Errorf("load session %q event history: %w", evt.SessionID, err)
	}
	at := evt.OccurredAt.UTC()
	inputs.All = append(inputs.All, at)
	switch evt.EventType {
	case event.EventSessionStarted:
		inputs.Starts = append(inputs.Starts, at)
	case event.EventSessionEnded:
		inputs.Ends = append(inputs.Ends, at)
	}
	changed, err := sess.ApplyProjection(inputs)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSessionLifecycleConflict, err)
	}
	sess.Normalize()
	if err := sess.Validate(); err != nil {
		return err
	}
	if created {
		if err := tx.CreateSession(ctx, *sess); err != nil {
			return fmt.Errorf("create session %q: %w", evt.SessionID, err)
		}
		return nil
	}
	if changed {
		if err := tx.UpdateSession(ctx, *sess); err != nil {
			return fmt.Errorf("update session %q: %w", evt.SessionID, err)
		}
	}
	return nil
}

// correlateTask implements the task correlation priority order:
//
//  1. explicit task ID (provider task ID)
//  2. explicit correlation ID
//  3. existing active task in the same session
//  4. create a new task for task-initiating events (prompt.submitted and
//     task.started)
//
// Session-scoped events (session.started / session.ended) and non-initiating
// events (tool events, extension events, task lifecycle events without a task
// ID) stay unassigned when no active task exists in the session; they never
// create a task on their own. Associations resolved by rules 3 and 4 are marked
// inferred; explicit IDs are explicit associations.
func (s *IngestionService) correlateTask(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) (TaskCorrelation, error) {
	switch {
	case evt.TaskID != "":
		return s.trackExplicitTask(ctx, tx, evt, now)
	case evt.CorrelationID != "":
		return s.trackCorrelatedTask(ctx, tx, evt, now)
	case evt.EventType.SessionScoped():
		return TaskCorrelation{Basis: BasisUnassigned}, nil
	default:
		return s.correlateSessionTask(ctx, tx, evt, now)
	}
}

func (s *IngestionService) trackExplicitTask(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) (TaskCorrelation, error) {
	existing, err := tx.GetTask(ctx, evt.TaskID)
	switch {
	case err == nil:
		return s.assignExistingTask(ctx, tx, evt, existing, BasisExplicitTaskID)
	case errors.Is(err, ErrNotFound):
		created := s.buildTask(evt.TaskID, evt)
		created.Metadata[MetaTaskOrigin] = TaskOriginExplicit
		if err := created.Validate(); err != nil {
			return TaskCorrelation{}, err
		}
		if err := tx.CreateTask(ctx, created); err != nil {
			return TaskCorrelation{}, fmt.Errorf("create task %q: %w", created.ID, err)
		}
		return TaskCorrelation{TaskID: created.ID, Basis: BasisExplicitTaskID, CreatedTask: true}, nil
	default:
		return TaskCorrelation{}, fmt.Errorf("load task %q: %w", evt.TaskID, err)
	}
}

func (s *IngestionService) trackCorrelatedTask(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) (TaskCorrelation, error) {
	existing, err := tx.FindTaskByCorrelationID(ctx, evt.CorrelationID)
	switch {
	case err == nil:
		return s.assignExistingTask(ctx, tx, evt, existing, BasisCorrelationID)
	case errors.Is(err, ErrAmbiguousCorrelation):
		return TaskCorrelation{}, fmt.Errorf("%w: correlation id %q", ErrAmbiguousCorrelation, evt.CorrelationID)
	case errors.Is(err, ErrNotFound):
		id := s.newID()
		created := s.buildTask(id, evt)
		created.Metadata[MetaTaskOrigin] = TaskOriginCorrelation
		if err := created.Validate(); err != nil {
			return TaskCorrelation{}, err
		}
		if err := tx.CreateTask(ctx, created); err != nil {
			return TaskCorrelation{}, fmt.Errorf("create task %q: %w", created.ID, err)
		}
		return TaskCorrelation{TaskID: created.ID, Basis: BasisCorrelationID, CreatedTask: true}, nil
	default:
		return TaskCorrelation{}, fmt.Errorf("find task for correlation id %q: %w", evt.CorrelationID, err)
	}
}

func (s *IngestionService) correlateSessionTask(ctx context.Context, tx Tx, evt *event.LifecycleEvent, now time.Time) (TaskCorrelation, error) {
	if evt.SessionID != "" {
		existing, err := tx.FindActiveTaskBySession(ctx, evt.SessionID)
		switch {
		case err == nil:
			return s.assignExistingTask(ctx, tx, evt, existing, BasisActiveSessionTask)
		case errors.Is(err, ErrNotFound):
			// No active task in this session; only task-initiating events create one.
		default:
			return TaskCorrelation{}, fmt.Errorf("find active task for session %q: %w", evt.SessionID, err)
		}
	}
	if !startsTask(evt.EventType) {
		return TaskCorrelation{Basis: BasisUnassigned}, nil
	}
	id := s.newID()
	created := s.buildTask(id, evt)
	created.Metadata[MetaTaskOrigin] = TaskOriginInferred
	if err := created.Validate(); err != nil {
		return TaskCorrelation{}, err
	}
	if err := tx.CreateTask(ctx, created); err != nil {
		return TaskCorrelation{}, fmt.Errorf("create task %q: %w", created.ID, err)
	}
	return TaskCorrelation{TaskID: created.ID, Basis: BasisNewTask, Inferred: true, CreatedTask: true}, nil
}

// startsTask reports whether an event type may create a new inferred task when
// its session has no active task. Tool, extension and task-lifecycle events
// stay unassigned instead of leaving behind an empty "Untitled task".
func startsTask(t event.EventType) bool {
	return t == event.EventPromptSubmitted || t == event.EventTaskStarted
}

// assignExistingTask validates that the event may join the task, applies
// lifecycle changes from the event type and persists any modification.
func (s *IngestionService) assignExistingTask(ctx context.Context, tx Tx, evt *event.LifecycleEvent, t *task.Task, basis CorrelationBasis) (TaskCorrelation, error) {
	if t.AgentID != evt.AgentID {
		return TaskCorrelation{}, fmt.Errorf("%w: task %q belongs to agent %q, but the event agent is %q",
			ErrTaskConflict, t.ID, t.AgentID, evt.AgentID)
	}
	if evt.SessionID != "" && t.SessionID != "" && t.SessionID != evt.SessionID {
		return TaskCorrelation{}, fmt.Errorf("%w: task %q belongs to session %q, but the event session is %q",
			ErrTaskConflict, t.ID, t.SessionID, evt.SessionID)
	}

	before := *t
	if evt.SessionID != "" && t.SessionID == "" {
		t.SessionID = evt.SessionID
	}
	if evt.SessionID == "" && t.SessionID != "" {
		evt.SessionID = t.SessionID
	}
	applyTaskEvent(t, evt)
	t.Normalize()
	if err := t.Validate(); err != nil {
		return TaskCorrelation{}, err
	}

	changed := t.SessionID != before.SessionID ||
		t.Title != before.Title ||
		t.Description != before.Description ||
		t.Goal != before.Goal ||
		t.Status != before.Status ||
		!timePtrEqual(t.CompletedAt, before.CompletedAt)
	if changed {
		if err := tx.UpdateTask(ctx, *t); err != nil {
			return TaskCorrelation{}, fmt.Errorf("update task %q: %w", t.ID, err)
		}
	}
	return TaskCorrelation{
		TaskID:   t.ID,
		Basis:    basis,
		Inferred: basis == BasisActiveSessionTask,
	}, nil
}

// buildTask derives a new task from the event. Explicit task IDs and
// correlation groups keep their ID; rule 4 uses a generated ID. Payload fields
// title, description and goal are lifted into the task when present.
func (s *IngestionService) buildTask(id string, evt *event.LifecycleEvent) task.Task {
	title, description, goal := extractTaskDetails(evt.Payload)
	if title == "" {
		if description != "" {
			title = truncateRunes(firstLine(description), 80)
		} else {
			title = "Untitled task"
		}
	}
	status := task.StatusActive
	var completedAt *time.Time
	switch evt.EventType {
	case event.EventTaskCompleted:
		status = task.StatusCompleted
	case event.EventTaskFailed:
		status = task.StatusFailed
	case event.EventTaskAborted:
		status = task.StatusAborted
	}
	if status.Terminal() {
		at := evt.OccurredAt.UTC()
		completedAt = &at
	}
	metadata := make(map[string]string)
	if evt.CorrelationID != "" {
		metadata["correlation_id"] = evt.CorrelationID
	}
	if source := evt.Metadata[MetaTaskIDSource]; source != "" {
		metadata[MetaTaskIDSource] = source
	}
	t := task.Task{
		ID:          id,
		SessionID:   evt.SessionID,
		AgentID:     evt.AgentID,
		Title:       title,
		Description: description,
		Goal:        goal,
		Status:      status,
		StartedAt:   evt.OccurredAt,
		CompletedAt: completedAt,
		Metadata:    metadata,
	}
	t.Normalize()
	return t
}

// applyTaskEvent applies task state changes implied by the lifecycle event.
// Terminal transitions preserve the first recorded terminal state because
// events are immutable and may arrive late or out of order: terminal states
// are irreversible, stale non-terminal events never revert a terminal status,
// and only the first recorded terminal transition sets the terminal timestamp.
// Session lifecycle projection is likewise irreversible but tie-broken by
// occurrence time (the earliest session.ended wins; see session.ApplyProjection).
func applyTaskEvent(t *task.Task, evt *event.LifecycleEvent) {
	switch evt.EventType {
	case event.EventTaskStarted, event.EventTaskUpdated:
		title, description, goal := extractTaskDetails(evt.Payload)
		if title != "" {
			t.Title = title
		}
		if description != "" {
			t.Description = description
		}
		if goal != "" {
			t.Goal = goal
		}
	case event.EventTaskCompleted:
		t.Finish(task.StatusCompleted, evt.OccurredAt)
	case event.EventTaskFailed:
		t.Finish(task.StatusFailed, evt.OccurredAt)
	case event.EventTaskAborted:
		t.Finish(task.StatusAborted, evt.OccurredAt)
	}
}

func extractTaskDetails(payload json.RawMessage) (title, description, goal string) {
	if len(payload) == 0 {
		return "", "", ""
	}
	var fields struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Goal        string `json:"goal"`
	}
	if err := json.Unmarshal(payload, &fields); err != nil {
		return "", "", ""
	}
	return strings.TrimSpace(fields.Title), strings.TrimSpace(fields.Description), strings.TrimSpace(fields.Goal)
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
