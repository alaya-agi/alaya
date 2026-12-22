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
	"github.com/alaya-agi/alaya/internal/privacy"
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

// CreateProposal validates and persists one proposal. Runtime policy may
// apply authorized L0-L2 changes; L3 and deferred proposals remain pending.
func (s *Service) CreateProposal(ctx context.Context, in CreateProposalInput) (governance.CognitiveProposal, error) {
	created, err := s.CreateProposals(ctx, []CreateProposalInput{in})
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	return created[0], nil
}

// preparedProposal holds a validated proposal plus the Runtime classification
// computed before entering the storage transaction.
type preparedProposal struct {
	proposal governance.CognitiveProposal
	actor    string
	level    string
	reason   string
	apply    bool
	evidence []string
}

// CreateProposals validates and persists a batch of proposals in one
// transaction. Runtime policy then executes L0/L1/L2 decisions in the same
// transaction. L3 proposals and proposals whose provenance cannot yet be
// validated remain pending for later review. Invalid or privacy-restricted
// payloads roll back the whole batch; missing provenance records defer the
// individual proposal.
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

	results := make([]governance.CognitiveProposal, len(prepared))
	err := s.store.Transaction(ctx, func(tx Tx) error {
		// An explicit source_task_id is a foreign key on proposals; check it
		// up front so a missing task maps to ErrNotFound instead of a raw
		// SQLite constraint failure. Provenance references remain checked at
		// approval time.
		checkedTasks := make(map[string]struct{}, len(prepared))
		for i, item := range prepared {
			p := item.proposal
			level := item.level
			reason := item.reason
			apply := item.apply
			var deferCause error
			// L2 Seed classification requires database-verified provenance:
			// two distinct existing sources, with Knowledge sources limited to
			// supported or validated status. Payload fields can only escalate.
			if p.ProposalType == governance.ProposalSeed && level == GovernanceL2 {
				verified, err := s.verifiedSeedProvenance(ctx, tx, p)
				if err != nil {
					if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidReference) {
						deferCause = err
						apply = false
					} else {
						return err
					}
				} else if verified < seedHighImpactMinimumSources {
					level = GovernanceL3
					reason = s.governance.classificationReason(level)
					apply = false
				}
			}
			if p.SourceTaskID != "" {
				if _, ok := checkedTasks[p.SourceTaskID]; !ok {
					if err := requireTask(ctx, tx, p.ID, p.SourceTaskID); err != nil {
						return err
					}
					checkedTasks[p.SourceTaskID] = struct{}{}
				}
			}
			evidence := item.evidence
			governanceDecisionMetadata(p.Metadata, level, reason, evidence)
			meta := map[string]string{"proposal_type": string(p.ProposalType)}
			if p.SourceTaskID != "" {
				meta["source_task_id"] = p.SourceTaskID
			}
			governanceDecisionMetadata(meta, level, reason, evidence)
			transition := s.newTransition(governance.EntityProposal, p.ID, "", string(p.Status), reason, "proposal.create", item.actor, now, meta)
			audit := s.newAudit(governance.EntityProposal, p.ID, "proposal.created", item.actor, fmt.Sprintf("%s proposal: %s", p.ProposalType, reason), now, meta)
			if err := tx.CreateProposal(ctx, p); err != nil {
				return err
			}
			if err := recordTransition(ctx, tx, transition); err != nil {
				return err
			}
			if err := recordAudit(ctx, tx, audit); err != nil {
				return err
			}
			final := p
			if apply {
				applied, err := s.applyGovernanceDecision(ctx, tx, p, level, evidence, now)
				if err != nil {
					if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidReference) {
						deferred, deferErr := s.deferProposalValidation(ctx, tx, p, level, evidence, err, now)
						if deferErr != nil {
							return deferErr
						}
						final = deferred
					} else {
						return err
					}
				} else {
					final = applied
				}
			} else if deferCause != nil {
				deferred, deferErr := s.deferProposalValidation(ctx, tx, p, level, evidence, deferCause, now)
				if deferErr != nil {
					return deferErr
				}
				final = deferred
			}
			results[i] = final
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, p := range results {
		s.logger.Info("proposal created",
			"proposal_id", p.ID,
			"proposal_type", string(p.ProposalType),
			"source_task_id", p.SourceTaskID,
		)
	}
	return results, nil
}

// prepareProposal validates one proposal input and derives its initial
// classification without touching the database. Seed L2 proposals are
// re-verified against transaction-visible provenance in CreateProposals.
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
	preview, err := buildEntity(p, "validation-preview", now)
	if err != nil {
		return preparedProposal{}, err
	}
	if containsSensitiveProposalFields(p) {
		return preparedProposal{}, ErrPrivacyRestricted
	}
	evidence := mergeEvidenceRefs(p.EvidenceRefs, entityEvidenceRefs(preview)...)
	level, reason := s.governance.classifyProposalForAudit(p)
	return preparedProposal{
		proposal: p,
		actor:    actorOrDefault(in.Actor),
		level:    level,
		reason:   reason,
		apply:    level != GovernanceL3,
		evidence: evidence,
	}, nil
}

// containsSensitiveProposalFields rejects proposal payloads, metadata or
// evidence refs that carry credential-like keys or values so they are never
// persisted in proposals, transitions, audits or entities.
func containsSensitiveProposalFields(p governance.CognitiveProposal) bool {
	var value any
	if err := json.Unmarshal(p.Payload, &value); err == nil && privacy.ContainsSensitive(value) {
		return true
	}
	if privacy.ContainsSensitive(p.Metadata) {
		return true
	}
	for _, ref := range p.EvidenceRefs {
		if privacy.ContainsSensitive(ref) {
			return true
		}
	}
	return false
}

// verifiedSeedProvenance counts distinct trusted provenance sources that exist
// in the database. A Knowledge source only counts when its status is supported
// or validated; candidate, rejected or deprecated claims do not satisfy L2.
func (s *Service) verifiedSeedProvenance(ctx context.Context, tx Tx, p governance.CognitiveProposal) (int, error) {
	view, err := decodeSeedPolicyView(p.Payload)
	if err != nil {
		return 0, fmt.Errorf("invalid seed proposal payload: %w", err)
	}
	count, err := s.verifiedProvenanceCount(ctx, tx, view.SourceExperienceIDs, view.SourceKnowledgeIDs)
	if err != nil {
		return 0, fmt.Errorf("proposal %q: %w", p.ID, err)
	}
	return count, nil
}

// verifiedProvenanceCount counts distinct database-verified provenance sources.
// Knowledge only counts in supported or validated status.
func (s *Service) verifiedProvenanceCount(ctx context.Context, tx Tx, sourceExperienceIDs, sourceKnowledgeIDs []string) (int, error) {
	seen := make(map[string]struct{}, len(sourceExperienceIDs)+len(sourceKnowledgeIDs))
	for _, id := range sourceExperienceIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		ok, err := tx.ExperienceExists(ctx, id)
		if err != nil {
			return 0, fmt.Errorf("check seed source experience %q: %w", id, err)
		}
		if !ok {
			return 0, fmt.Errorf("%w: missing experience %q (expected an Experience ID returned by an accepted alaya_submit_experience; Event IDs and Task IDs are not Experience IDs)",
				ErrNotFound, id)
		}
		seen["experience:"+id] = struct{}{}
	}
	for _, id := range sourceKnowledgeIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		item, err := tx.GetKnowledge(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return 0, fmt.Errorf("%w: missing knowledge %q (expected a Knowledge ID returned by an accepted Knowledge proposal; Memory IDs are not Knowledge IDs)",
					ErrNotFound, id)
			}
			return 0, fmt.Errorf("check seed source knowledge %q: %w", id, err)
		}
		if item.Status != knowledge.StatusSupported && item.Status != knowledge.StatusValidated {
			continue
		}
		seen["knowledge:"+id] = struct{}{}
	}
	return len(seen), nil
}

// verifiedSeedLevel applies the trusted payload/field policy and then verifies
// database-backed provenance for L2. Weak or missing sources only escalate a
// Seed to L3; payload fields can never lower the level.
func (s *Service) verifiedSeedLevel(ctx context.Context, tx Tx, current seed.Seed) (string, error) {
	level := s.governance.seedLevel(current)
	if level == GovernanceL3 {
		return level, nil
	}
	count, err := s.verifiedProvenanceCount(ctx, tx, current.SourceExperienceIDs, current.SourceKnowledgeIDs)
	if err != nil {
		return "", err
	}
	if count < seedHighImpactMinimumSources {
		return GovernanceL3, nil
	}
	return GovernanceL2, nil
}

func (s *Service) deferProposalValidation(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, evidence []string, cause error, now time.Time) (governance.CognitiveProposal, error) {
	reason := fmt.Sprintf("runtime validation deferred: %v", cause)
	meta := cloneMetadata(p.Metadata)
	governanceDecisionMetadata(meta, level, reason, evidence)
	meta["decision_status"] = "deferred"
	updated := p
	updated.Metadata = meta
	if err := tx.UpdateProposal(ctx, updated); err != nil {
		return governance.CognitiveProposal{}, err
	}
	if err := recordAudit(ctx, tx, s.newAudit(
		governance.EntityProposal,
		p.ID,
		"proposal.validation_deferred",
		actorRuntime,
		reason,
		now,
		meta,
	)); err != nil {
		return governance.CognitiveProposal{}, err
	}
	return updated, nil
}

// applyGovernanceDecision executes an autonomous Runtime decision for a
// pending proposal. L3 deliberately does nothing so the proposal remains
// available to the existing human review interface.
func (s *Service) applyGovernanceDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, evidence []string, now time.Time) (governance.CognitiveProposal, error) {
	if level == GovernanceL3 {
		return p, nil
	}
	switch p.ProposalType {
	case governance.ProposalKnowledge:
		return s.applyKnowledgeDecision(ctx, tx, p, level, evidence, now)
	case governance.ProposalSeed:
		return s.applySeedProposalDecision(ctx, tx, p, level, evidence, now)
	default:
		return s.applyProposal(ctx, tx, p, level, GovernanceL0, "proposal.applied", actorRuntime, evidence, now)
	}
}

func (s *Service) applyKnowledgeDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, evidence []string, now time.Time) (governance.CognitiveProposal, error) {
	built, err := buildEntity(p, p.ID, now)
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	built.knowledge.Status = s.governance.validateKnowledge(built.knowledge.Status, *built.knowledge)
	built.initialStatus = string(built.knowledge.Status)
	built.knowledge.UpdatedAt = now
	return s.applyBuiltEntity(ctx, tx, p, built, level, "knowledge.validated", actorRuntime, evidence, now)
}

func (s *Service) applySeedProposalDecision(ctx context.Context, tx Tx, p governance.CognitiveProposal, level string, evidence []string, now time.Time) (governance.CognitiveProposal, error) {
	if level != GovernanceL2 {
		return governance.CognitiveProposal{}, fmt.Errorf("governance: proposal %s evaluated as %s for seed execution", p.ID, level)
	}
	built, err := buildEntity(p, p.ID, now)
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	if built.seed == nil {
		return governance.CognitiveProposal{}, fmt.Errorf("governance: proposal %s did not build a seed", p.ID)
	}
	_, authorized, reason := s.governance.seedAdoptionDecisionAtLevel(actorRuntime, *built.seed, level)
	if !authorized {
		return governance.CognitiveProposal{}, fmt.Errorf("governance: runtime seed adoption rejected for proposal %s: %s", p.ID, reason)
	}
	applied, err := s.applyBuiltEntity(ctx, tx, p, built, level, "seed.proposal.applied", actorRuntime, evidence, now)
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	note := "runtime supervised low-risk seed adoption"
	if err := s.adoptSeedInTransaction(ctx, tx, *built.seed, GovernanceL2, reason, actorRuntime, now, note, evidence); err != nil {
		return governance.CognitiveProposal{}, err
	}
	return applied, nil
}

func (s *Service) applyProposal(ctx context.Context, tx Tx, p governance.CognitiveProposal, level, expectedLevel, trigger, actor string, evidence []string, now time.Time) (governance.CognitiveProposal, error) {
	if level != expectedLevel {
		return governance.CognitiveProposal{}, fmt.Errorf("governance: proposal %s evaluated as %s for %s execution", p.ID, level, expectedLevel)
	}
	built, err := buildEntity(p, p.ID, now)
	if err != nil {
		return governance.CognitiveProposal{}, err
	}
	return s.applyBuiltEntity(ctx, tx, p, built, level, trigger, actor, evidence, now)
}

func (s *Service) applyBuiltEntity(ctx context.Context, tx Tx, p governance.CognitiveProposal, b builtEntity, level, trigger, actor string, evidence []string, now time.Time) (governance.CognitiveProposal, error) {
	if err := validateReferences(ctx, tx, p.ID, b); err != nil {
		return governance.CognitiveProposal{}, err
	}
	reason := governanceDecisionReason(level, true)
	setEntityGovernanceMetadata(&b, p.ID, level, reason, evidence)
	if err := createEntity(ctx, tx, b); err != nil {
		return governance.CognitiveProposal{}, err
	}
	applied := p
	if err := applied.Approve(now); err != nil {
		return governance.CognitiveProposal{}, err
	}
	applied.Metadata = cloneMetadata(p.Metadata)
	governanceDecisionMetadata(applied.Metadata, level, reason, evidence)
	applied.Metadata["decision_status"] = "auto_applied"
	if err := tx.UpdateProposal(ctx, applied); err != nil {
		return governance.CognitiveProposal{}, err
	}
	proposalMeta := map[string]string{"proposal_type": string(p.ProposalType)}
	governanceDecisionMetadata(proposalMeta, level, reason, evidence)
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
			return governance.CognitiveProposal{}, err
		}
		if err := recordAudit(ctx, tx, record.audit); err != nil {
			return governance.CognitiveProposal{}, err
		}
	}
	return applied, nil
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
		if containsSensitiveProposalFields(*p) {
			return ErrPrivacyRestricted
		}
		if err := p.Approve(now); err != nil {
			return err
		}
		built, err := buildEntity(*p, p.ID, now)
		if err != nil {
			return err
		}
		evidence := mergeEvidenceRefs(proposalGovernanceEvidence(*p), entityEvidenceRefs(built)...)
		level, _ := s.governance.classifyProposalForAudit(*p)
		authorizationReason := authorizationDecisionReason(true)
		setEntityGovernanceMetadata(&built, p.ID, level, authorizationReason, evidence)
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
		governanceDecisionMetadata(proposalMeta, level, authorizationReason, evidence)
		proposalMeta["decision_status"] = "human_approved"
		proposalMeta["actor_role"] = "human"
		if note != "" {
			proposalMeta["human_note"] = note
		}
		entityMeta := entityGovernanceMetadata(built)
		entityMeta["decision_status"] = "human_approved"
		entityMeta["actor_role"] = "human"
		if note != "" {
			entityMeta["human_note"] = note
		}
		p.Metadata = cloneMetadata(p.Metadata)
		governanceDecisionMetadata(p.Metadata, level, authorizationReason, evidence)
		p.Metadata["decision_status"] = "human_approved"
		p.Metadata["actor_role"] = "human"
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
		evidence := proposalGovernanceEvidence(*p)
		governanceDecisionMetadata(meta, level, authorizationReason, evidence)
		meta["decision_status"] = "human_rejected"
		meta["actor_role"] = "human"
		if note != "" {
			meta["human_note"] = note
		}
		p.Metadata = cloneMetadata(p.Metadata)
		governanceDecisionMetadata(p.Metadata, level, authorizationReason, evidence)
		p.Metadata["decision_status"] = "human_rejected"
		p.Metadata["actor_role"] = "human"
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
		return fmt.Errorf("%w: proposal %q references missing %s %q (%s)",
			ErrNotFound, proposalID, kind, id, referenceExpectation(kind))
	}
	return nil
}

func referenceExpectation(kind string) string {
	switch kind {
	case "task":
		return "expected an existing Task ID from alaya_submit_event or an explicit hook task association; Event, Experience and Proposal IDs are not Task IDs"
	case "event":
		return "expected an Event ID returned by alaya_submit_event in source_event_ids; Task IDs, Experience IDs and free-form evidence_refs are not Event IDs"
	case "experience":
		return "expected an Experience ID returned by an accepted alaya_submit_experience in source_experience_ids; Event IDs and Task IDs are not Experience IDs"
	case "memory":
		return "expected a Memory ID returned by an accepted Memory proposal in source_memory_ids; Experience IDs and Event IDs are not Memory IDs"
	case "knowledge":
		return "expected a Knowledge ID returned by an accepted Knowledge proposal in source_knowledge_ids; Memory IDs are not Knowledge IDs"
	case "seed":
		return "expected an existing Seed ID in lineage"
	default:
		return "the referenced ID must already exist with the expected entity type"
	}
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
