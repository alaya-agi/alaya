package cognitive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/experience"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// entityStatusCreated is the transition target recorded when an Experience
// (which has no lifecycle status) is created.
const entityStatusCreated = "created"

type experiencePayload struct {
	TaskID         string            `json:"task_id"`
	Summary        string            `json:"summary"`
	Situation      string            `json:"situation"`
	Actions        []string          `json:"actions"`
	Outcome        string            `json:"outcome"`
	Lessons        []string          `json:"lessons"`
	EvidenceRefs   []string          `json:"evidence_refs"`
	SourceEventIDs []string          `json:"source_event_ids"`
	Confidence     float64           `json:"confidence"`
	Metadata       map[string]string `json:"metadata"`
}

type memoryPayload struct {
	MemoryType          string            `json:"memory_type"`
	Content             string            `json:"content"`
	Summary             string            `json:"summary"`
	SourceExperienceIDs []string          `json:"source_experience_ids"`
	SourceEventIDs      []string          `json:"source_event_ids"`
	Tags                []string          `json:"tags"`
	Status              string            `json:"status"`
	Metadata            map[string]string `json:"metadata"`
}

type knowledgePayload struct {
	Title           string            `json:"title"`
	Claim           string            `json:"claim"`
	Explanation     string            `json:"explanation"`
	Context         string            `json:"context"`
	EvidenceRefs    []string          `json:"evidence_refs"`
	SourceMemoryIDs []string          `json:"source_memory_ids"`
	Confidence      float64           `json:"confidence"`
	Limitations     string            `json:"limitations"`
	Status          string            `json:"status"`
	Metadata        map[string]string `json:"metadata"`
}

type seedPayload struct {
	Name                string            `json:"name"`
	Description         string            `json:"description"`
	Disposition         string            `json:"disposition"`
	Applicability       string            `json:"applicability"`
	ExpectedEffect      string            `json:"expected_effect"`
	OriginType          string            `json:"origin_type"`
	SourceExperienceIDs []string          `json:"source_experience_ids"`
	SourceKnowledgeIDs  []string          `json:"source_knowledge_ids"`
	Strength            float64           `json:"strength"`
	Confidence          float64           `json:"confidence"`
	Maturity            float64           `json:"maturity"`
	Lineage             []string          `json:"lineage"`
	Metadata            map[string]string `json:"metadata"`
}

type evaluationPayload struct {
	Kind             string            `json:"kind"`
	TaskID           string            `json:"task_id"`
	TaskDescription  string            `json:"task_description"`
	Context          string            `json:"context"`
	ExperienceID     string            `json:"experience_id"`
	SeedID           string            `json:"seed_id"`
	SeedActivationID string            `json:"seed_activation_id"`
	ObservedBehavior string            `json:"observed_behavior"`
	TaskOutcome      string            `json:"task_outcome"`
	EvidenceRefs     []string          `json:"evidence_refs"`
	HasComparison    bool              `json:"has_comparison"`
	Comparison       string            `json:"comparison"`
	ComparisonTaskID string            `json:"comparison_task_id"`
	Conclusion       string            `json:"conclusion"`
	Metadata         map[string]string `json:"metadata"`
}

// builtEntity is the typed cognitive entity produced from a proposal payload.
// Exactly one of the entity pointers is set.
type builtEntity struct {
	entityType    governance.EntityType
	id            string
	initialStatus string
	experience    *experience.Experience
	memory        *memory.Memory
	knowledge     *knowledge.Knowledge
	seed          *seed.Seed
	evaluation    *evaluation.Record
}

// buildEntity parses and validates a proposal payload into a new cognitive
// entity with the given ID and timestamps. It does not check database
// references; approval validates those inside the transaction.
func buildEntity(p governance.CognitiveProposal, id string, now time.Time) (builtEntity, error) {
	now = now.UTC()
	switch p.ProposalType {
	case governance.ProposalExperience:
		var pl experiencePayload
		if err := decodePayload(p.Payload, &pl); err != nil {
			return builtEntity{}, fmt.Errorf("invalid experience proposal payload: %w", err)
		}
		taskID := strings.TrimSpace(pl.TaskID)
		sourceTaskID := strings.TrimSpace(p.SourceTaskID)
		if taskID != "" && sourceTaskID != "" && taskID != sourceTaskID {
			return builtEntity{}, fmt.Errorf("invalid experience proposal payload: task_id %q does not match source_task_id %q", taskID, sourceTaskID)
		}
		if taskID == "" {
			taskID = sourceTaskID
		}
		e := experience.Experience{
			ID:             id,
			TaskID:         taskID,
			Summary:        pl.Summary,
			Situation:      pl.Situation,
			Actions:        pl.Actions,
			Outcome:        pl.Outcome,
			Lessons:        pl.Lessons,
			EvidenceRefs:   append(append([]string{}, pl.EvidenceRefs...), p.EvidenceRefs...),
			SourceEventIDs: pl.SourceEventIDs,
			Confidence:     pl.Confidence,
			CreatedAt:      now,
			UpdatedAt:      now,
			Metadata:       cloneMetadata(pl.Metadata),
		}
		e.Normalize()
		if err := e.Validate(); err != nil {
			return builtEntity{}, err
		}
		return builtEntity{entityType: governance.EntityExperience, id: id, initialStatus: entityStatusCreated, experience: &e}, nil

	case governance.ProposalMemory:
		var pl memoryPayload
		if err := decodePayload(p.Payload, &pl); err != nil {
			return builtEntity{}, fmt.Errorf("invalid memory proposal payload: %w", err)
		}
		status := memory.Status(strings.TrimSpace(pl.Status))
		if status == "" {
			status = memory.StatusActive
		}
		m := memory.Memory{
			ID:                  id,
			Type:                memory.Type(pl.MemoryType),
			Content:             pl.Content,
			Summary:             pl.Summary,
			SourceExperienceIDs: pl.SourceExperienceIDs,
			SourceEventIDs:      pl.SourceEventIDs,
			Tags:                pl.Tags,
			Status:              status,
			CreatedAt:           now,
			UpdatedAt:           now,
			Metadata:            cloneMetadata(pl.Metadata),
		}
		m.Normalize()
		if err := m.Validate(); err != nil {
			return builtEntity{}, err
		}
		return builtEntity{entityType: governance.EntityMemory, id: id, initialStatus: string(m.Status), memory: &m}, nil

	case governance.ProposalKnowledge:
		var pl knowledgePayload
		if err := decodePayload(p.Payload, &pl); err != nil {
			return builtEntity{}, fmt.Errorf("invalid knowledge proposal payload: %w", err)
		}
		status := knowledge.Status(strings.TrimSpace(pl.Status))
		if status == "" {
			status = knowledge.StatusCandidate
		}
		k := knowledge.Knowledge{
			ID:              id,
			Title:           pl.Title,
			Claim:           pl.Claim,
			Explanation:     pl.Explanation,
			Context:         pl.Context,
			EvidenceRefs:    append(append([]string{}, pl.EvidenceRefs...), p.EvidenceRefs...),
			SourceMemoryIDs: pl.SourceMemoryIDs,
			Confidence:      pl.Confidence,
			Limitations:     pl.Limitations,
			Status:          status,
			CreatedAt:       now,
			UpdatedAt:       now,
			Metadata:        cloneMetadata(pl.Metadata),
		}
		k.Normalize()
		if err := k.Validate(); err != nil {
			return builtEntity{}, err
		}
		return builtEntity{entityType: governance.EntityKnowledge, id: id, initialStatus: string(k.Status), knowledge: &k}, nil

	case governance.ProposalSeed:
		var pl seedPayload
		if err := decodePayload(p.Payload, &pl); err != nil {
			return builtEntity{}, fmt.Errorf("invalid seed proposal payload: %w", err)
		}
		// A proposal can never create an active Seed. Status is not part of the
		// payload schema; it is always candidate.
		s := seed.Seed{
			ID:                  id,
			Name:                pl.Name,
			Description:         pl.Description,
			Disposition:         pl.Disposition,
			Applicability:       pl.Applicability,
			ExpectedEffect:      pl.ExpectedEffect,
			OriginType:          pl.OriginType,
			SourceExperienceIDs: pl.SourceExperienceIDs,
			SourceKnowledgeIDs:  pl.SourceKnowledgeIDs,
			Strength:            pl.Strength,
			Confidence:          pl.Confidence,
			Maturity:            pl.Maturity,
			Status:              seed.StatusCandidate,
			Lineage:             pl.Lineage,
			CreatedAt:           now,
			UpdatedAt:           now,
			Metadata:            cloneMetadata(pl.Metadata),
		}
		s.Normalize()
		if err := s.Validate(); err != nil {
			return builtEntity{}, err
		}
		return builtEntity{entityType: governance.EntitySeed, id: id, initialStatus: string(s.Status), seed: &s}, nil

	case governance.ProposalEvaluation:
		var pl evaluationPayload
		if err := decodePayload(p.Payload, &pl); err != nil {
			return builtEntity{}, fmt.Errorf("invalid evaluation proposal payload: %w", err)
		}
		taskID := strings.TrimSpace(pl.TaskID)
		sourceTaskID := strings.TrimSpace(p.SourceTaskID)
		if taskID != "" && sourceTaskID != "" && taskID != sourceTaskID {
			return builtEntity{}, fmt.Errorf("invalid evaluation proposal payload: task_id %q does not match source_task_id %q", taskID, sourceTaskID)
		}
		if taskID == "" {
			taskID = sourceTaskID
		}
		// Causal status is deliberately not part of the payload schema: an
		// evaluation record always carries the conservative not_established
		// value and can never claim causal contribution.
		rec := evaluation.Record{
			ID:               id,
			Kind:             evaluation.Kind(strings.TrimSpace(pl.Kind)),
			TaskID:           taskID,
			TaskDescription:  pl.TaskDescription,
			Context:          pl.Context,
			ExperienceID:     pl.ExperienceID,
			SeedID:           pl.SeedID,
			SeedActivationID: pl.SeedActivationID,
			ObservedBehavior: pl.ObservedBehavior,
			TaskOutcome:      pl.TaskOutcome,
			EvidenceRefs:     append(append([]string{}, pl.EvidenceRefs...), p.EvidenceRefs...),
			HasComparison:    pl.HasComparison,
			Comparison:       pl.Comparison,
			ComparisonTaskID: pl.ComparisonTaskID,
			Conclusion:       evaluation.Conclusion(pl.Conclusion),
			CreatedAt:        now,
			Metadata:         cloneMetadata(pl.Metadata),
		}
		rec.Normalize()
		if err := rec.Validate(); err != nil {
			return builtEntity{}, err
		}
		return builtEntity{entityType: governance.EntityEvaluation, id: id, initialStatus: entityStatusCreated, evaluation: &rec}, nil

	default:
		return builtEntity{}, fmt.Errorf("%w: %q", ErrUnsupportedProposalType, p.ProposalType)
	}
}

func decodePayload(payload json.RawMessage, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return errors.New("unexpected trailing data")
		}
		return err
	}
	return nil
}

func cloneMetadata(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
