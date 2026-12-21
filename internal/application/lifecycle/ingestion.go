package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/google/uuid"
)

// TaskCorrelation describes how an ingested event was associated with a task.
type TaskCorrelation struct {
	TaskID      string           `json:"task_id,omitempty"`
	Basis       CorrelationBasis `json:"basis"`
	Inferred    bool             `json:"inferred"`
	CreatedTask bool             `json:"created_task"`
}

// IngestResult is returned by IngestionService.Ingest. Duplicate is true when
// an event with the same idempotency key had already been stored; Event then
// contains the previously stored event and nothing was written.
type IngestResult struct {
	Event       event.LifecycleEvent `json:"event"`
	Duplicate   bool                 `json:"duplicate"`
	Correlation TaskCorrelation      `json:"correlation"`
}

// IngestionOptions configures optional ingestion behavior. The zero value is
// the safe default: raw provider events are not retained and no retention
// cleanup runs.
type IngestionOptions struct {
	// PreserveRawPayloads controls whether the provider's raw event is stored.
	// It mirrors capture.raw_payloads (default false). When false, RawEvent is
	// discarded before validation and persistence; the normalized payload is
	// still stored.
	PreserveRawPayloads bool
	// RawRetentionDays mirrors capture.retention_days: when > 0, raw provider
	// payloads stored on events created more than this many days ago are
	// cleared during ingestion. Normalized events and payloads are retained
	// (0 disables automatic deletion; negative values behave like 0).
	RawRetentionDays int
}

// IngestionService ingests lifecycle events idempotently, normalizes them,
// correlates them to sessions and tasks and persists them transactionally.
type IngestionService struct {
	store               Store
	logger              *slog.Logger
	now                 func() time.Time
	newID               func() string
	preserveRawPayloads bool
	rawRetentionDays    int
}

// NewIngestionService creates an ingestion service backed by store.
func NewIngestionService(store Store, logger *slog.Logger, opts IngestionOptions) *IngestionService {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	retentionDays := opts.RawRetentionDays
	if retentionDays < 0 {
		retentionDays = 0
	}
	return &IngestionService{
		store:               store,
		logger:              logger,
		now:                 func() time.Time { return time.Now().UTC() },
		newID:               func() string { return uuid.NewString() },
		preserveRawPayloads: opts.PreserveRawPayloads,
		rawRetentionDays:    retentionDays,
	}
}

// Ingest normalizes and validates incoming, applies defaults for missing ID,
// protocol version, observation time, reliability and idempotency key, then
// persists agent, session, task and event in one transaction.
//
// Duplicate events (same idempotency key) are not errors: Ingest returns the
// existing event with Duplicate=true. Conflicting identities (same event ID
// with a different idempotency key, or a task/session/agent that belongs to
// something else) return explicit errors and roll back all changes.
func (s *IngestionService) Ingest(ctx context.Context, incoming event.LifecycleEvent) (IngestResult, error) {
	if err := ctx.Err(); err != nil {
		return IngestResult{}, err
	}
	now := s.now().UTC()
	evt := incoming
	// Raw provider events are only retained when capture.raw_payloads is on.
	if !s.preserveRawPayloads {
		evt.RawEvent = nil
	}
	evt.ID = strings.TrimSpace(evt.ID)
	if evt.ID == "" {
		evt.ID = s.newID()
	}
	evt.ProtocolVersion = strings.TrimSpace(evt.ProtocolVersion)
	if evt.ProtocolVersion == "" {
		evt.ProtocolVersion = event.ProtocolVersion
	}
	evt.Source.Provider = strings.TrimSpace(evt.Source.Provider)
	evt.Source.Adapter = strings.TrimSpace(evt.Source.Adapter)
	evt.Source.ProviderVersion = strings.TrimSpace(evt.Source.ProviderVersion)
	evt.AgentID = strings.TrimSpace(evt.AgentID)
	evt.SessionID = strings.TrimSpace(evt.SessionID)
	evt.TaskID = strings.TrimSpace(evt.TaskID)
	evt.CorrelationID = strings.TrimSpace(evt.CorrelationID)
	evt.IdempotencyKey = strings.TrimSpace(evt.IdempotencyKey)
	evt.EventType = event.EventType(strings.TrimSpace(string(evt.EventType)))
	if evt.ObservedAt.IsZero() {
		evt.ObservedAt = now
	}
	if evt.Reliability == "" {
		evt.Reliability = event.ReliabilityObserved
	}
	evt.Normalize()
	if evt.IdempotencyKey == "" {
		evt.IdempotencyKey = event.ComputeIdempotencyKey(evt)
	}
	evt.Metadata = cloneMetadata(evt.Metadata)
	if err := evt.Validate(); err != nil {
		return IngestResult{}, err
	}

	var result IngestResult
	var purged int64
	err := s.store.Transaction(ctx, func(tx Tx) error {
		// Raw payload retention runs inside the ingestion transaction so it is
		// atomic with (and bounded by the cadence of) accepted lifecycle events.
		if s.rawRetentionDays > 0 {
			cutoff := now.Add(-time.Duration(s.rawRetentionDays) * 24 * time.Hour)
			n, err := tx.PurgeRawPayloads(ctx, cutoff)
			if err != nil {
				return fmt.Errorf("purge expired raw payloads: %w", err)
			}
			purged = n
		}
		// Idempotency check inside the transaction (transactions begin with the
		// SQLite write lock, so concurrent writers serialize here).
		existing, err := tx.FindEventByIdempotencyKey(ctx, evt.IdempotencyKey)
		if err == nil {
			result = duplicateResult(*existing)
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("check idempotency key: %w", err)
		}

		if _, err := tx.FindEventByID(ctx, evt.ID); err == nil {
			return fmt.Errorf("%w: event id %q already exists with a different idempotency key", ErrEventIDConflict, evt.ID)
		} else if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("check event id: %w", err)
		}

		corr, err := s.correlate(ctx, tx, &evt, now)
		if err != nil {
			return err
		}
		applyCorrelationMetadata(&evt, corr)
		if err := evt.Validate(); err != nil {
			return err
		}
		if err := tx.InsertEvent(ctx, evt); err != nil {
			return err
		}
		result = IngestResult{
			Event:       cloneEvent(evt),
			Correlation: corr,
		}
		return nil
	})
	if err != nil {
		// A concurrent writer may have inserted the same idempotency key
		// between our check and insert; the database uniqueness constraint is
		// the final arbiter, so resolve that case as a duplicate.
		if errors.Is(err, ErrDuplicateIdempotencyKey) {
			existing, getErr := s.store.GetEventByIdempotencyKey(ctx, evt.IdempotencyKey)
			if getErr != nil {
				return IngestResult{}, fmt.Errorf("%w: could not load existing event: %v", ErrDuplicateIdempotencyKey, getErr)
			}
			result = duplicateResult(*existing)
			s.logResult(result)
			return result, nil
		}
		return IngestResult{}, err
	}
	if purged > 0 {
		s.logger.Info("expired raw payloads purged",
			"count", purged,
			"retention_days", s.rawRetentionDays,
		)
	}
	s.logResult(result)
	return result, nil
}

func duplicateResult(existing event.LifecycleEvent) IngestResult {
	corr := TaskCorrelation{
		TaskID:   existing.TaskID,
		Basis:    CorrelationBasis(existing.Metadata[MetaCorrelationBasis]),
		Inferred: existing.Metadata[MetaAssociationReliability] == AssociationInferred,
	}
	return IngestResult{Event: existing, Duplicate: true, Correlation: corr}
}

func applyCorrelationMetadata(evt *event.LifecycleEvent, corr TaskCorrelation) {
	if evt.Metadata == nil {
		evt.Metadata = make(map[string]string)
	}
	evt.Metadata[MetaCorrelationBasis] = string(corr.Basis)
	if corr.Basis == BasisUnassigned {
		delete(evt.Metadata, MetaAssociationReliability)
		return
	}
	if corr.Inferred {
		evt.Metadata[MetaAssociationReliability] = AssociationInferred
	} else {
		evt.Metadata[MetaAssociationReliability] = AssociationExplicit
	}
}

func (s *IngestionService) logResult(result IngestResult) {
	if result.Duplicate {
		s.logger.Info("duplicate event rejected",
			"event_id", result.Event.ID,
			"idempotency_key", result.Event.IdempotencyKey,
			"event_type", string(result.Event.EventType),
			"agent_id", result.Event.AgentID,
		)
		return
	}
	association := AssociationExplicit
	if result.Correlation.Inferred {
		association = AssociationInferred
	}
	s.logger.Info("event ingested",
		"event_id", result.Event.ID,
		"event_type", string(result.Event.EventType),
		"agent_id", result.Event.AgentID,
		"session_id", result.Event.SessionID,
		"task_id", result.Event.TaskID,
		"reliability", string(result.Event.Reliability),
		"correlation_basis", string(result.Correlation.Basis),
		"association", association,
		"created_task", result.Correlation.CreatedTask,
	)
}

func cloneMetadata(in map[string]string) map[string]string {
	if len(in) == 0 {
		return make(map[string]string)
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneEvent(in event.LifecycleEvent) event.LifecycleEvent {
	out := in
	out.Metadata = cloneMetadata(in.Metadata)
	if in.Payload != nil {
		out.Payload = append([]byte(nil), in.Payload...)
	}
	if in.RawEvent != nil {
		out.RawEvent = append([]byte(nil), in.RawEvent...)
	}
	return out
}
