package cognitive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/experience"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
	"github.com/google/uuid"
)

const actorRuntime = "runtime"

// Service implements cognitive-state proposals, Runtime governance decisions,
// human review and inspection.
type Service struct {
	store                  Store
	logger                 *slog.Logger
	now                    func() time.Time
	newID                  func() string
	maxContextItems        int
	defaultMaxChars        int
	requireKnowledgeReview bool
	governance             governancePolicy
}

// ServiceOptions carries runtime policy derived from the configuration file.
// Zero values keep the built-in defaults (no additional total item cap and a
// 4000-rune context budget); knowledge review is not required by default.
type ServiceOptions struct {
	// MaxContextItems caps the total number of items projected across
	// Memories, Knowledge and Seeds in one context build. Values <= 0 keep the
	// built-in behavior (no additional total cap beyond per-section limits);
	// values above the combined per-section maxima are clamped.
	MaxContextItems int
	// DefaultMaxChars is the default projected text budget in runes when a
	// request does not set MaxChars. It mirrors runtime.max_context_tokens: a
	// token budget is conservatively enforced as a rune budget because every
	// token contains at least one rune. Values <= 0 use the 4000-rune fallback;
	// values above the 100000 maximum are clamped.
	DefaultMaxChars int
	// RequireKnowledgeReview restricts default Knowledge retrieval and context
	// projection to validated Knowledge. Explicit status filters still apply.
	RequireKnowledgeReview bool
	// RequireSeedApproval requires explicit human approval for every Seed
	// adoption. High-impact Seeds always require human approval.
	RequireSeedApproval bool
}

// NewService creates a cognitive service backed by store with built-in
// defaults (equivalent to NewServiceWithOptions with zero options).
func NewService(store Store, logger *slog.Logger) *Service {
	return NewServiceWithOptions(store, logger, ServiceOptions{})
}

// NewServiceWithOptions creates a cognitive service backed by store with the
// given runtime policy options.
func NewServiceWithOptions(store Store, logger *slog.Logger, opts ServiceOptions) *Service {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	maxItems := opts.MaxContextItems
	if maxItems > contextMaxItemsLimit {
		maxItems = contextMaxItemsLimit
	}
	maxChars := opts.DefaultMaxChars
	switch {
	case maxChars <= 0:
		maxChars = contextDefaultMaxChars
	case maxChars > contextMaxCharsLimit:
		maxChars = contextMaxCharsLimit
	}
	return &Service{
		store:                  store,
		logger:                 logger,
		now:                    func() time.Time { return time.Now().UTC() },
		newID:                  func() string { return uuid.NewString() },
		maxContextItems:        maxItems,
		defaultMaxChars:        maxChars,
		requireKnowledgeReview: opts.RequireKnowledgeReview,
		governance: governancePolicy{
			requireSeedApproval: opts.RequireSeedApproval,
		},
	}
}

// CreateProposalInput is the application input for submitting a cognitive
// proposal. Payload must be a JSON object matching the schema for Type.
type CreateProposalInput struct {
	Type         governance.ProposalType
	Payload      json.RawMessage
	SourceTaskID string
	EvidenceRefs []string
	Actor        string
	Metadata     map[string]string
}

// ReviewOptions carries reviewer attribution and an optional note for an
// accept/reject decision.
type ReviewOptions struct {
	Actor string
	Note  string
}

// ReviewResult is returned by ApproveProposal and RejectProposal.
type ReviewResult struct {
	Proposal   governance.CognitiveProposal `json:"proposal"`
	EntityType governance.EntityType        `json:"entity_type,omitempty"`
	EntityID   string                       `json:"entity_id,omitempty"`
}

// SeedDetail bundles a Seed with its transition and audit history.
type SeedDetail struct {
	Seed        seed.Seed                        `json:"seed"`
	Transitions []governance.CognitiveTransition `json:"transitions"`
	AuditLogs   []governance.AuditLog            `json:"audit_logs"`
}

// EvaluationDetail bundles an evaluation record with its transition and audit
// history.
type EvaluationDetail struct {
	Evaluation  evaluation.Record                `json:"evaluation"`
	Transitions []governance.CognitiveTransition `json:"transitions"`
	AuditLogs   []governance.AuditLog            `json:"audit_logs"`
}

// CreateProposal validates and persists a pending proposal. It never creates
// authoritative cognitive entities (proposal is not adoption).
func (s *Service) CreateProposal(ctx context.Context, in CreateProposalInput) (governance.CognitiveProposal, error) {
	created, err := s.CreateProposals(ctx, []CreateProposalInput{in})
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	return created[0], nil
}

// preparedProposal holds a validated pending proposal together with its
// creation transition and audit record, ready to persist in a transaction.
type preparedProposal struct {
	proposal   governance.CognitiveProposal
	level      string
	apply      bool
	transition governance.CognitiveTransition
	audit      governance.AuditLog
}

// CreateProposals validates and persists a batch of pending proposals in one
// transaction. Runtime policy then executes L0/L1/L2 decisions in the same
// transaction. L3 proposals and proposals whose provenance cannot yet be
// validated remain pending for later review. Invalid payloads roll back the
// whole batch; missing provenance records defer the individual proposal.
func (s *Service) CreateProposals(ctx context.Context, inputs []CreateProposalInput) ([]governance.CognitiveProposal, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, errors.New("at least one proposal is required")
	}
	now := s.now().UTC()
	prepared := make([]preparedProposal, 0, len(inputs))
	for _, in := range inputs {
		item, err := s.prepareProposal(in, now)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, item)
	}

	err := s.store.Transaction(ctx, func(tx Tx) error {
		// An explicit source_task_id is a foreign key on proposals; check it
		// up front so a missing task maps to ErrNotFound instead of a raw
		// SQLite constraint failure. Provenance references remain checked at
		// approval time.
		checkedTasks := make(map[string]struct{}, len(prepared))
		for _, item := range prepared {
			p := item.proposal
			if p.SourceTaskID != "" {
				if _, ok := checkedTasks[p.SourceTaskID]; !ok {
					if err := requireTask(ctx, tx, p.ID, p.SourceTaskID); err != nil {
						return err
					}
					checkedTasks[p.SourceTaskID] = struct{}{}
				}
			}
			if err := tx.CreateProposal(ctx, p); err != nil {
				return err
			}
			if err := recordTransition(ctx, tx, item.transition); err != nil {
				return err
			}
			if err := recordAudit(ctx, tx, item.audit); err != nil {
				return err
			}
			if item.apply {
				if err := s.applyGovernanceDecision(ctx, tx, item.proposal, item.level, now); err != nil {
					if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidReference) {
						if deferErr := s.deferProposalValidation(ctx, tx, item.proposal, item.level, err, now); deferErr != nil {
							return deferErr
						}
						continue
					}
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]governance.CognitiveProposal, 0, len(prepared))
	for _, item := range prepared {
		p := item.proposal
		if item.apply {
			if stored, err := s.store.GetProposal(ctx, p.ID); err != nil {
				return nil, err
			} else {
				p = *stored
			}
		}
		s.logger.Info("proposal created",
			"proposal_id", p.ID,
			"proposal_type", string(p.ProposalType),
			"source_task_id", p.SourceTaskID,
		)
		out = append(out, p)
	}
	return out, nil
}

// prepareProposal validates one proposal input and prepares the pending
// proposal plus its creation transition and audit record without touching the
// database.
func (s *Service) prepareProposal(in CreateProposalInput, now time.Time) (preparedProposal, error) {
	p := governance.CognitiveProposal{
		ID:           s.newID(),
		ProposalType: in.Type,
		Payload:      append(json.RawMessage(nil), in.Payload...),
		SourceTaskID: in.SourceTaskID,
		EvidenceRefs: append([]string(nil), in.EvidenceRefs...),
		Status:       governance.ProposalPending,
		CreatedAt:    now,
		Metadata:     cloneMetadata(in.Metadata),
	}
	p.Normalize()
	sanitizeGovernanceMetadata(p.Metadata)
	if err := p.Validate(); err != nil {
		return preparedProposal{}, err
	}
	// Validate payload semantics up front without touching the database.
	if _, err := buildEntity(p, "validation-preview", now); err != nil {
		return preparedProposal{}, err
	}
	actor := actorOrDefault(in.Actor)
	metadata := map[string]string{
		"proposal_type": string(p.ProposalType),
	}
	if p.SourceTaskID != "" {
		metadata["source_task_id"] = p.SourceTaskID
	}
	level, reason := s.governance.classifyProposalForAudit(p)
	governanceDecisionMetadata(p.Metadata, level, reason, p.EvidenceRefs)
	governanceDecisionMetadata(metadata, level, reason, p.EvidenceRefs)
	transition := s.newTransition(governance.EntityProposal, p.ID, "", string(p.Status), reason, "proposal.create", actor, now, metadata)
	audit := s.newAudit(governance.EntityProposal, p.ID, "proposal.created", actor, fmt.Sprintf("%s proposal: %s", p.ProposalType, reason), now, metadata)
	return preparedProposal{proposal: p, level: level, apply: s.governance.autoApply(p), transition: transition, audit: audit}, nil
}

func (s *Service) deferProposalValidation(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, cause error, now time.Time) error {
	reason := fmt.Sprintf("runtime validation deferred: %v", cause)
	meta := cloneMetadata(p.Metadata)
	governanceDecisionMetadata(meta, level, reason, p.EvidenceRefs)
	meta["decision_status"] = "deferred"
	updated := p
	updated.Metadata = meta
	if err := tx.UpdateProposal(ctx, updated); err != nil {
		return err
	}
	return recordAudit(ctx, tx, s.newAudit(
		governance.EntityProposal,
		p.ID,
		"proposal.validation_deferred",
		actorRuntime,
		reason,
		now,
		meta,
	))
}

// applyGovernanceDecision executes an autonomous Runtime decision for a
// pending proposal. L3 deliberately does nothing so the proposal remains
// available to the existing human review interface.
func (s *Service) applyGovernanceDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, now time.Time) error {
	if level == GovernanceL3 {
		return nil
	}
	switch p.ProposalType {
	case governance.ProposalKnowledge:
		return s.applyKnowledgeDecision(ctx, tx, p, level, now)
	case governance.ProposalSeed:
		return s.applySeedProposalDecision(ctx, tx, p, level, now)
	default:
		return s.applyProposal(ctx, tx, p, level, GovernanceL0, "proposal.applied", actorRuntime, now)
	}
}

func (s *Service) applyKnowledgeDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, now time.Time) error {
	entityID := s.newID()
	built, err := buildEntity(p, entityID, now)
	if err != nil {
		return err
	}
	built.knowledge.Status = s.governance.validateKnowledge(built.knowledge.Status, *built.knowledge)
	built.initialStatus = string(built.knowledge.Status)
	built.knowledge.UpdatedAt = now
	return s.applyBuiltEntity(ctx, tx, p, built, level, "knowledge.validated", actorRuntime, now)
}

func (s *Service) applySeedProposalDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, now time.Time) error {
	if level != GovernanceL2 {
		return fmt.Errorf("governance: proposal %s evaluated as %s for seed execution", p.ID, level)
	}
	entityID := s.newID()
	built, err := buildEntity(p, entityID, now)
	if err != nil {
		return err
	}
	if built.seed == nil {
		return fmt.Errorf("governance: proposal %s did not build a seed", p.ID)
	}
	_, authorized, reason := s.governance.seedAdoptionDecision(actorRuntime, *built.seed)
	if !authorized {
		return fmt.Errorf("governance: runtime seed adoption rejected for proposal %s: %s", p.ID, reason)
	}
	if err := s.applyBuiltEntity(ctx, tx, p, built, level, "seed.proposal.applied", actorRuntime, now); err != nil {
		return err
	}
	note := "runtime supervised low-risk seed adoption"
	return s.adoptSeedInTransaction(ctx, tx, *built.seed, GovernanceL2, reason, actorRuntime, now, note, p.EvidenceRefs)
}

func (s *Service) applyProposal(ctx context.Context, tx Tx, p governance.CognitiveProposal, level, expectedLevel, trigger, actor string, now time.Time) error {
	if level != expectedLevel {
		return fmt.Errorf("governance: proposal %s evaluated as %s for %s execution", p.ID, level, expectedLevel)
	}
	entityID := s.newID()
	built, err := buildEntity(p, entityID, now)
	if err != nil {
		return err
	}
	return s.applyBuiltEntity(ctx, tx, p, built, level, trigger, actor, now)
}

func (s *Service) applyBuiltEntity(ctx context.Context, tx Tx, p governance.CognitiveProposal, b builtEntity, level, trigger, actor string, now time.Time) error {
	if err := validateReferences(ctx, tx, p.ID, b); err != nil {
		return err
	}
	reason := governanceDecisionReason(level, true)
	setEntityGovernanceMetadata(&b, p.ID, level, reason, p.EvidenceRefs)
	if err := createEntity(ctx, tx, b); err != nil {
		return err
	}
	applied := p
	if err := applied.Approve(now); err != nil {
		return err
	}
	applied.Metadata = cloneMetadata(p.Metadata)
	governanceDecisionMetadata(applied.Metadata, level, reason, p.EvidenceRefs)
	applied.Metadata["decision_status"] = "auto_applied"
	if err := tx.UpdateProposal(ctx, applied); err != nil {
		return err
	}
	proposalMeta := map[string]string{"proposal_type": string(p.ProposalType)}
	governanceDecisionMetadata(proposalMeta, level, reason, p.EvidenceRefs)
	proposalMeta["decision_status"] = "auto_applied"
	entityMeta := entityGovernanceMetadata(b)
	entityMeta["decision_status"] = "auto_applied"
	proposalTransition := s.newTransition(governance.EntityProposal, p.ID, string(governance.ProposalPending), string(governance.ProposalAccepted), reason, "proposal.applied", actor, now, proposalMeta)
	entityTransition := s.newTransition(b.entityType, b.id, "", b.initialStatus, reason, trigger, actor, now, entityMeta)
	proposalAudit := s.newAudit(governance.EntityProposal, p.ID, "proposal.applied", actor, reason, now, proposalMeta)
	entityAudit := s.newAudit(b.entityType, b.id, string(b.entityType)+".created", actor, reason, now, entityMeta)
	records := []struct {
		transition governance.CognitiveTransition
		audit      governance.AuditLog
	}{
		{proposalTransition, proposalAudit},
		{entityTransition, entityAudit},
	}
	for _, record := range records {
		if err := recordTransition(ctx, tx, record.transition); err != nil {
			return err
		}
		if err := recordAudit(ctx, tx, record.audit); err != nil {
			return err
		}
	}
	return nil
}

// ApproveProposal accepts a pending proposal and applies it to authoritative
// cognitive state in one transaction. Provenance references must exist; a
// Seed is always created as candidate and can never be active directly.
func (s *Service) ApproveProposal(ctx context.Context, id string, opts ReviewOptions) (ReviewResult, error) {
	if err := ctx.Err(); err != nil {
		return ReviewResult{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ReviewResult{}, errors.New("proposal id is required")
	}
	now := s.now().UTC()
	actor := actorOrDefault(opts.Actor)
	note := strings.TrimSpace(opts.Note)
	if !isHumanActor(actor) {
		return ReviewResult{}, fmt.Errorf("%w: proposal approval requires a human actor", ErrHumanAuthorizationRequired)
	}

	var result ReviewResult
	err := s.store.Transaction(ctx, func(tx Tx) error {
		p, err := tx.GetProposal(ctx, id)
		if err != nil {
			return err
		}
		if err := p.Approve(now); err != nil {
			return err
		}
		entityID := s.newID()
		built, err := buildEntity(*p, entityID, now)
		if err != nil {
			return err
		}
		level, _ := s.governance.classifyProposalForAudit(*p)
		authorizationReason := authorizationDecisionReason(true)
		setEntityGovernanceMetadata(&built, p.ID, level, authorizationReason, p.EvidenceRefs)
		if err := validateReferences(ctx, tx, p.ID, built); err != nil {
			return err
		}
		if err := createEntity(ctx, tx, built); err != nil {
			return err
		}

		reason := note
		if reason == "" {
			reason = "proposal accepted"
		}
		proposalMeta := map[string]string{"proposal_type": string(p.ProposalType)}
		governanceDecisionMetadata(proposalMeta, level, authorizationReason, p.EvidenceRefs)
		proposalMeta["decision_status"] = "human_approved"
		if note != "" {
			proposalMeta["human_note"] = note
		}
		entityMeta := entityGovernanceMetadata(built)
		entityMeta["decision_status"] = "human_approved"
		if note != "" {
			entityMeta["human_note"] = note
		}
		p.Metadata = cloneMetadata(p.Metadata)
		governanceDecisionMetadata(p.Metadata, level, authorizationReason, p.EvidenceRefs)
		p.Metadata["decision_status"] = "human_approved"
		if note != "" {
			p.Metadata["human_note"] = note
		}
		if err := tx.UpdateProposal(ctx, *p); err != nil {
			return err
		}
		proposalTransition := s.newTransition(governance.EntityProposal, p.ID, string(governance.ProposalPending), string(governance.ProposalAccepted), reason, "proposal.approved", actor, now, proposalMeta)
		entityTransition := s.newTransition(built.entityType, built.id, "", built.initialStatus, "created from accepted proposal", "proposal.approved", actor, now, entityMeta)
		proposalAudit := s.newAudit(governance.EntityProposal, p.ID, "proposal.accepted", actor, note, now, proposalMeta)
		entityAudit := s.newAudit(built.entityType, built.id, string(built.entityType)+".created", actor, fmt.Sprintf("created from proposal %s", p.ID), now, entityMeta)
		if err := recordTransition(ctx, tx, proposalTransition); err != nil {
			return err
		}
		if err := recordTransition(ctx, tx, entityTransition); err != nil {
			return err
		}
		if err := recordAudit(ctx, tx, proposalAudit); err != nil {
			return err
		}
		if err := recordAudit(ctx, tx, entityAudit); err != nil {
			return err
		}
		result = ReviewResult{Proposal: *p, EntityType: built.entityType, EntityID: built.id}
		return nil
	})
	if err != nil {
		return ReviewResult{}, err
	}
	s.logger.Info("proposal accepted",
		"proposal_id", result.Proposal.ID,
		"proposal_type", string(result.Proposal.ProposalType),
		"entity_type", string(result.EntityType),
		"entity_id", result.EntityID,
		"actor", actor,
	)
	return result, nil
}

// RejectProposal rejects a pending proposal without creating any cognitive
// entity, recording the transition and audit record in one transaction.
func (s *Service) RejectProposal(ctx context.Context, id string, opts ReviewOptions) (ReviewResult, error) {
	if err := ctx.Err(); err != nil {
		return ReviewResult{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ReviewResult{}, errors.New("proposal id is required")
	}
	now := s.now().UTC()
	actor := actorOrDefault(opts.Actor)
	note := strings.TrimSpace(opts.Note)
	if !isHumanActor(actor) {
		return ReviewResult{}, fmt.Errorf("%w: proposal rejection requires a human actor", ErrHumanAuthorizationRequired)
	}

	var result ReviewResult
	err := s.store.Transaction(ctx, func(tx Tx) error {
		p, err := tx.GetProposal(ctx, id)
		if err != nil {
			return err
		}
		if err := p.Reject(now); err != nil {
			return err
		}
		meta := map[string]string{"proposal_type": string(p.ProposalType)}
		reason := note
		if reason == "" {
			reason = "proposal rejected"
		}
		level, _ := s.governance.classifyProposalForAudit(*p)
		authorizationReason := authorizationDecisionReason(true)
		governanceDecisionMetadata(meta, level, authorizationReason, p.EvidenceRefs)
		meta["decision_status"] = "human_rejected"
		if note != "" {
			meta["human_note"] = note
		}
		p.Metadata = cloneMetadata(p.Metadata)
		governanceDecisionMetadata(p.Metadata, level, authorizationReason, p.EvidenceRefs)
		p.Metadata["decision_status"] = "human_rejected"
		if note != "" {
			p.Metadata["human_note"] = note
		}
		if err := tx.UpdateProposal(ctx, *p); err != nil {
			return err
		}
		transition := s.newTransition(governance.EntityProposal, p.ID, string(governance.ProposalPending), string(governance.ProposalRejected), reason, "proposal.rejected", actor, now, meta)
		audit := s.newAudit(governance.EntityProposal, p.ID, "proposal.rejected", actor, note, now, meta)
		if err := recordTransition(ctx, tx, transition); err != nil {
			return err
		}
		if err := recordAudit(ctx, tx, audit); err != nil {
			return err
		}
		result = ReviewResult{Proposal: *p}
		return nil
	})
	if err != nil {
		return ReviewResult{}, err
	}
	s.logger.Info("proposal rejected",
		"proposal_id", result.Proposal.ID,
		"proposal_type", string(result.Proposal.ProposalType),
		"actor", actor,
	)
	return result, nil
}

// ListProposals returns proposals ordered by creation time, newest first.
func (s *Service) ListProposals(ctx context.Context, filter ProposalFilter) ([]governance.CognitiveProposal, error) {
	filter.Status = governance.ProposalStatus(strings.TrimSpace(string(filter.Status)))
	filter.Type = governance.ProposalType(strings.TrimSpace(string(filter.Type)))
	filter.Limit = normalizeLimit(filter.Limit)
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("unsupported proposal status %q (supported: pending, accepted, rejected, superseded)", filter.Status)
	}
	if filter.Type != "" && !filter.Type.Valid() {
		return nil, fmt.Errorf("unsupported proposal type %q (supported: experience, memory, knowledge, seed, evaluation)", filter.Type)
	}
	items, err := s.store.ListProposals(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []governance.CognitiveProposal{}
	}
	return items, nil
}

// GetProposal loads one proposal by ID.
func (s *Service) GetProposal(ctx context.Context, id string) (*governance.CognitiveProposal, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("proposal id is required")
	}
	return s.store.GetProposal(ctx, id)
}

// GetExperience loads one Experience by ID with its source event IDs.
func (s *Service) GetExperience(ctx context.Context, id string) (*experience.Experience, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("experience id is required")
	}
	return s.store.GetExperience(ctx, id)
}

// GetMemory loads one Memory by ID with its provenance IDs.
func (s *Service) GetMemory(ctx context.Context, id string) (*memory.Memory, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("memory id is required")
	}
	return s.store.GetMemory(ctx, id)
}

// GetKnowledge loads one Knowledge item by ID with its provenance IDs.
func (s *Service) GetKnowledge(ctx context.Context, id string) (*knowledge.Knowledge, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("knowledge id is required")
	}
	return s.store.GetKnowledge(ctx, id)
}

// ListSeeds returns Seeds ordered by creation time, newest first. Query adds
// a text filter: every query unit must match a searchable Seed field.
func (s *Service) ListSeeds(ctx context.Context, filter SeedFilter) ([]seed.Seed, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filter.Status = seed.Status(strings.TrimSpace(string(filter.Status)))
	filter.OriginType = strings.TrimSpace(filter.OriginType)
	filter.Query = strings.TrimSpace(filter.Query)
	filter.Units = nil
	if filter.Query != "" {
		filter.Units = queryUnits(filter.Query)
		if len(filter.Units) == 0 {
			return nil, errors.New("seed query has no searchable terms")
		}
	}
	filter.Limit = normalizeLimit(filter.Limit)
	if filter.Status != "" && !filter.Status.Valid() {
		return nil, fmt.Errorf("unsupported seed status %q (supported: candidate, validated, active, deprecated, retired)", filter.Status)
	}
	items, err := s.store.ListSeeds(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []seed.Seed{}
	}
	return items, nil
}

// InspectSeed returns a Seed with its provenance and transition/audit history.
func (s *Service) InspectSeed(ctx context.Context, id string) (SeedDetail, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return SeedDetail{}, errors.New("seed id is required")
	}
	item, err := s.store.GetSeed(ctx, id)
	if err != nil {
		return SeedDetail{}, err
	}
	transitions, err := s.store.ListTransitions(ctx, governance.EntitySeed, id)
	if err != nil {
		return SeedDetail{}, err
	}
	audits, err := s.store.ListAuditLogs(ctx, governance.EntitySeed, id)
	if err != nil {
		return SeedDetail{}, err
	}
	if transitions == nil {
		transitions = []governance.CognitiveTransition{}
	}
	if audits == nil {
		audits = []governance.AuditLog{}
	}
	return SeedDetail{Seed: *item, Transitions: transitions, AuditLogs: audits}, nil
}

func validateReferences(ctx context.Context, tx Tx, proposalID string, b builtEntity) error {
	switch b.entityType {
	case governance.EntityExperience:
		if err := requireTask(ctx, tx, proposalID, b.experience.TaskID); err != nil {
			return err
		}
		for _, eventID := range b.experience.SourceEventIDs {
			if err := requireEvent(ctx, tx, proposalID, eventID); err != nil {
				return err
			}
		}
	case governance.EntityMemory:
		for _, experienceID := range b.memory.SourceExperienceIDs {
			if err := requireExperience(ctx, tx, proposalID, experienceID); err != nil {
				return err
			}
		}
		for _, eventID := range b.memory.SourceEventIDs {
			if err := requireEvent(ctx, tx, proposalID, eventID); err != nil {
				return err
			}
		}
	case governance.EntityKnowledge:
		for _, memoryID := range b.knowledge.SourceMemoryIDs {
			if err := requireMemory(ctx, tx, proposalID, memoryID); err != nil {
				return err
			}
		}
	case governance.EntitySeed:
		for _, experienceID := range b.seed.SourceExperienceIDs {
			if err := requireExperience(ctx, tx, proposalID, experienceID); err != nil {
				return err
			}
		}
		for _, knowledgeID := range b.seed.SourceKnowledgeIDs {
			if err := requireKnowledge(ctx, tx, proposalID, knowledgeID); err != nil {
				return err
			}
		}
		for _, seedID := range b.seed.Lineage {
			if err := requireSeed(ctx, tx, proposalID, seedID); err != nil {
				return err
			}
		}
	case governance.EntityEvaluation:
		ev := b.evaluation
		if err := requireTask(ctx, tx, proposalID, ev.TaskID); err != nil {
			return err
		}
		if ev.ExperienceID != "" {
			if err := requireExperience(ctx, tx, proposalID, ev.ExperienceID); err != nil {
				return err
			}
		}
		if ev.SeedID != "" {
			if err := requireSeed(ctx, tx, proposalID, ev.SeedID); err != nil {
				return err
			}
		}
		if ev.SeedActivationID != "" {
			act, err := tx.GetActivation(ctx, ev.SeedActivationID)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					return fmt.Errorf("%w: proposal %q references missing seed activation %q", ErrNotFound, proposalID, ev.SeedActivationID)
				}
				return fmt.Errorf("check seed activation %q for proposal %q: %w", ev.SeedActivationID, proposalID, err)
			}
			if act.SeedID != ev.SeedID {
				return fmt.Errorf("%w: seed activation %q belongs to seed %q, not %q", ErrInvalidReference, ev.SeedActivationID, act.SeedID, ev.SeedID)
			}
			if act.TaskID != ev.TaskID {
				return fmt.Errorf("%w: seed activation %q belongs to task %q, not %q", ErrInvalidReference, ev.SeedActivationID, act.TaskID, ev.TaskID)
			}
		}
		if ev.ComparisonTaskID != "" {
			if err := requireTask(ctx, tx, proposalID, ev.ComparisonTaskID); err != nil {
				return err
			}
		}
	}
	return nil
}

func requireTask(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.TaskExists(ctx, id)
	return requireReference(ok, err, "task", proposalID, id)
}

func requireEvent(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.EventExists(ctx, id)
	return requireReference(ok, err, "event", proposalID, id)
}

func requireExperience(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.ExperienceExists(ctx, id)
	return requireReference(ok, err, "experience", proposalID, id)
}

func requireMemory(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.MemoryExists(ctx, id)
	return requireReference(ok, err, "memory", proposalID, id)
}

func requireKnowledge(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.KnowledgeExists(ctx, id)
	return requireReference(ok, err, "knowledge", proposalID, id)
}

func requireSeed(ctx context.Context, tx Tx, proposalID, id string) error {
	ok, err := tx.SeedExists(ctx, id)
	return requireReference(ok, err, "seed", proposalID, id)
}

func requireReference(ok bool, err error, kind, proposalID, id string) error {
	if err != nil {
		return fmt.Errorf("check %s %q for proposal %q: %w", kind, id, proposalID, err)
	}
	if !ok {
		return fmt.Errorf("%w: proposal %q references missing %s %q", ErrNotFound, proposalID, kind, id)
	}
	return nil
}

func createEntity(ctx context.Context, tx Tx, b builtEntity) error {
	switch b.entityType {
	case governance.EntityExperience:
		return tx.CreateExperience(ctx, *b.experience)
	case governance.EntityMemory:
		return tx.CreateMemory(ctx, *b.memory)
	case governance.EntityKnowledge:
		return tx.CreateKnowledge(ctx, *b.knowledge)
	case governance.EntitySeed:
		return tx.CreateSeed(ctx, *b.seed)
	case governance.EntityEvaluation:
		return tx.CreateEvaluation(ctx, *b.evaluation)
	default:
		return fmt.Errorf("%w: %q", ErrUnsupportedProposalType, b.entityType)
	}
}

func (s *Service) newTransition(entityType governance.EntityType, entityID, from, to, reason, trigger, actor string, at time.Time, metadata map[string]string) governance.CognitiveTransition {
	t := governance.CognitiveTransition{
		ID:         s.newID(),
		EntityType: entityType,
		EntityID:   entityID,
		FromStatus: from,
		ToStatus:   to,
		Reason:     reason,
		Trigger:    trigger,
		Actor:      actor,
		CreatedAt:  at,
		Metadata:   metadata,
	}
	t.Normalize()
	return t
}

func (s *Service) newAudit(entityType governance.EntityType, entityID, action, actor, details string, at time.Time, metadata map[string]string) governance.AuditLog {
	a := governance.AuditLog{
		ID:         s.newID(),
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		Actor:      actor,
		Details:    details,
		CreatedAt:  at,
		Metadata:   metadata,
	}
	a.Normalize()
	return a
}

func recordTransition(ctx context.Context, tx Tx, t governance.CognitiveTransition) error {
	t.Normalize()
	if err := t.Validate(); err != nil {
		return err
	}
	return tx.RecordTransition(ctx, t)
}

func recordAudit(ctx context.Context, tx Tx, a governance.AuditLog) error {
	a.Normalize()
	if err := a.Validate(); err != nil {
		return err
	}
	return tx.RecordAudit(ctx, a)
}

func actorOrDefault(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "system"
	}
	return actor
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
