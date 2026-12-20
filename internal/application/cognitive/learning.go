package cognitive

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// ListEvaluations returns evaluation records ordered by creation time, newest
// first. Every non-empty filter field is an exact match.
func (s *Service) ListEvaluations(ctx context.Context, filter EvaluationFilter) ([]evaluation.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	filter.ExperienceID = strings.TrimSpace(filter.ExperienceID)
	filter.SeedID = strings.TrimSpace(filter.SeedID)
	filter.SeedActivationID = strings.TrimSpace(filter.SeedActivationID)
	filter.Kind = evaluation.Kind(strings.TrimSpace(string(filter.Kind)))
	if filter.Kind != "" && !filter.Kind.Valid() {
		return nil, fmt.Errorf("unsupported evaluation kind %q (supported: experience, seed_contribution)", filter.Kind)
	}
	filter.Limit = normalizeLimit(filter.Limit)
	items, err := s.store.ListEvaluations(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []evaluation.Record{}
	}
	return items, nil
}

// GetEvaluation loads one evaluation record by ID.
func (s *Service) GetEvaluation(ctx context.Context, id string) (*evaluation.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, errors.New("evaluation id is required")
	}
	return s.store.GetEvaluation(ctx, id)
}

// InspectEvaluation returns an evaluation record with its transition and audit
// history.
func (s *Service) InspectEvaluation(ctx context.Context, id string) (EvaluationDetail, error) {
	item, err := s.GetEvaluation(ctx, id)
	if err != nil {
		return EvaluationDetail{}, err
	}
	transitions, err := s.store.ListTransitions(ctx, governance.EntityEvaluation, item.ID)
	if err != nil {
		return EvaluationDetail{}, err
	}
	audits, err := s.store.ListAuditLogs(ctx, governance.EntityEvaluation, item.ID)
	if err != nil {
		return EvaluationDetail{}, err
	}
	if transitions == nil {
		transitions = []governance.CognitiveTransition{}
	}
	if audits == nil {
		audits = []governance.AuditLog{}
	}
	return EvaluationDetail{Evaluation: *item, Transitions: transitions, AuditLogs: audits}, nil
}

// AdoptSeed explicitly adopts a candidate Seed: in one transaction the Seed
// moves candidate -> validated -> active, and both transitions plus an audit
// record are recorded. Only candidate Seeds can be adopted; repeated adoption
// (already active), deprecated/retired Seeds and unknown Seeds return explicit
// errors and leave the Seed unchanged. Adoption never modifies Seed scores and
// is never automatic: the MCP interface has no adoption tool.
func (s *Service) AdoptSeed(ctx context.Context, id string, opts ReviewOptions) (SeedDetail, error) {
	if err := ctx.Err(); err != nil {
		return SeedDetail{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return SeedDetail{}, errors.New("seed id is required")
	}
	now := s.now().UTC()
	actor := actorOrDefault(opts.Actor)
	note := strings.TrimSpace(opts.Note)
	err := s.store.Transaction(ctx, func(tx Tx) error {
		current, err := tx.GetSeed(ctx, id)
		if err != nil {
			return err
		}
		if current.Status != seed.StatusCandidate {
			return fmt.Errorf("adopt seed %q: %w: only candidate seeds can be adopted (current status %q)", id, seed.ErrInvalidTransition, current.Status)
		}
		from := current.Status
		validated := *current
		if err := validated.Transition(seed.StatusValidated, now); err != nil {
			return fmt.Errorf("adopt seed %q: %w", id, err)
		}
		if err := tx.UpdateSeedStatus(ctx, validated, from); err != nil {
			return err
		}
		active := validated
		if err := active.Transition(seed.StatusActive, now); err != nil {
			return fmt.Errorf("adopt seed %q: %w", id, err)
		}
		if err := tx.UpdateSeedStatus(ctx, active, seed.StatusValidated); err != nil {
			return err
		}
		reason := note
		if reason == "" {
			reason = "adopted candidate seed"
		}
		meta := map[string]string{"seed_name": current.Name, "origin_type": current.OriginType}
		transitions := []governance.CognitiveTransition{
			s.newTransition(governance.EntitySeed, id, string(from), string(seed.StatusValidated), reason, "seed.adopted", actor, now, meta),
			s.newTransition(governance.EntitySeed, id, string(seed.StatusValidated), string(seed.StatusActive), reason, "seed.adopted", actor, now, meta),
		}
		for _, tr := range transitions {
			if err := recordTransition(ctx, tx, tr); err != nil {
				return err
			}
		}
		return recordAudit(ctx, tx, s.newAudit(governance.EntitySeed, id, "seed.adopted", actor, note, now, meta))
	})
	if err != nil {
		return SeedDetail{}, err
	}
	s.logger.Info("seed adopted", "seed_id", id, "actor", actor)
	return s.InspectSeed(ctx, id)
}

// RejectSeed rejects a candidate Seed after review by moving it candidate ->
// deprecated in one transaction with its transition and audit record. Only
// candidate Seeds can be rejected this way; other states return an explicit
// transition error.
func (s *Service) RejectSeed(ctx context.Context, id string, opts ReviewOptions) (SeedDetail, error) {
	return s.transitionSeed(ctx, id, opts, seedAction{
		action:      "seed.rejected",
		trigger:     "seed.rejected",
		onlyStatus:  seed.StatusCandidate,
		onlyMessage: "only candidate seeds can be rejected",
		target:      seed.StatusDeprecated,
		defaultNote: "rejected candidate seed",
	})
}

// RetireSeed withdraws a Seed by moving any non-retired Seed to the terminal
// retired status in one transaction with its transition and audit record.
func (s *Service) RetireSeed(ctx context.Context, id string, opts ReviewOptions) (SeedDetail, error) {
	return s.transitionSeed(ctx, id, opts, seedAction{
		action:      "seed.retired",
		trigger:     "seed.retired",
		target:      seed.StatusRetired,
		defaultNote: "retired seed",
	})
}

type seedAction struct {
	action      string
	trigger     string
	onlyStatus  seed.Status
	onlyMessage string
	target      seed.Status
	defaultNote string
}

func (s *Service) transitionSeed(ctx context.Context, id string, opts ReviewOptions, act seedAction) (SeedDetail, error) {
	if err := ctx.Err(); err != nil {
		return SeedDetail{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return SeedDetail{}, errors.New("seed id is required")
	}
	now := s.now().UTC()
	actor := actorOrDefault(opts.Actor)
	note := strings.TrimSpace(opts.Note)
	err := s.store.Transaction(ctx, func(tx Tx) error {
		current, err := tx.GetSeed(ctx, id)
		if err != nil {
			return err
		}
		if act.onlyStatus != "" && current.Status != act.onlyStatus {
			return fmt.Errorf("%s seed %q: %w: %s (current status %q)", act.action, id, seed.ErrInvalidTransition, act.onlyMessage, current.Status)
		}
		from := current.Status
		next := *current
		if err := next.Transition(act.target, now); err != nil {
			return fmt.Errorf("%s seed %q: %w", act.action, id, err)
		}
		if err := tx.UpdateSeedStatus(ctx, next, from); err != nil {
			return err
		}
		reason := note
		if reason == "" {
			reason = act.defaultNote
		}
		meta := map[string]string{"seed_name": current.Name, "origin_type": current.OriginType}
		tr := s.newTransition(governance.EntitySeed, id, string(from), string(act.target), reason, act.trigger, actor, now, meta)
		if err := recordTransition(ctx, tx, tr); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.newAudit(governance.EntitySeed, id, act.action, actor, note, now, meta))
	})
	if err != nil {
		return SeedDetail{}, err
	}
	s.logger.Info("seed status changed", "seed_id", id, "action", act.action, "target", string(act.target), "actor", actor)
	return s.InspectSeed(ctx, id)
}
