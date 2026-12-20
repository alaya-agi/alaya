// Package cogcontext defines the task context projection returned by the
// cognitive runtime: relevant Memories and Knowledge plus activated Seeds, each
// preserving its provenance, together with explicit uncertainties.
//
// It is a projection value, not an authoritative entity; the package depends
// only on the standard library.
package cogcontext

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// CognitiveContext is the contextual projection for one task.
type CognitiveContext struct {
	TaskID        string               `json:"task_id"`
	AgentID       string               `json:"agent_id,omitempty"`
	SessionID     string               `json:"session_id,omitempty"`
	Memories      []MemoryReference    `json:"memories,omitempty"`
	Knowledge     []KnowledgeReference `json:"knowledge,omitempty"`
	Seeds         []SeedActivation     `json:"seeds,omitempty"`
	Constraints   []string             `json:"constraints,omitempty"`
	Uncertainties []string             `json:"uncertainties,omitempty"`
	GeneratedAt   time.Time            `json:"generated_at"`
}

// MemoryReference is a projected Memory with relevance and provenance.
type MemoryReference struct {
	MemoryID            string   `json:"memory_id"`
	MemoryType          string   `json:"memory_type"`
	Summary             string   `json:"summary,omitempty"`
	Content             string   `json:"content"`
	Tags                []string `json:"tags,omitempty"`
	Relevance           float64  `json:"relevance"`
	SourceExperienceIDs []string `json:"source_experience_ids"`
	SourceEventIDs      []string `json:"source_event_ids,omitempty"`
}

// KnowledgeReference is a projected Knowledge item with relevance and
// evidence provenance.
type KnowledgeReference struct {
	KnowledgeID     string   `json:"knowledge_id"`
	Title           string   `json:"title"`
	Claim           string   `json:"claim"`
	Confidence      float64  `json:"confidence"`
	Status          string   `json:"status"`
	Relevance       float64  `json:"relevance"`
	EvidenceRefs    []string `json:"evidence_refs"`
	SourceMemoryIDs []string `json:"source_memory_ids,omitempty"`
}

// SeedActivation is an applicable Seed projected for the task. Relevance
// (context fit) and Activation (fit gated by the Seed's own dimensions) are
// distinct values; ActivationID links the recorded seed_activations row.
type SeedActivation struct {
	SeedID              string   `json:"seed_id"`
	Name                string   `json:"name,omitempty"`
	Disposition         string   `json:"disposition,omitempty"`
	Relevance           float64  `json:"relevance"`
	Activation          float64  `json:"activation"`
	Rationale           string   `json:"rationale,omitempty"`
	ActivationID        string   `json:"activation_id,omitempty"`
	SourceExperienceIDs []string `json:"source_experience_ids,omitempty"`
	SourceKnowledgeIDs  []string `json:"source_knowledge_ids,omitempty"`
}

// Normalize trims strings, canonicalizes slices and converts timestamps to UTC.
func (c *CognitiveContext) Normalize() {
	c.TaskID = strings.TrimSpace(c.TaskID)
	c.AgentID = strings.TrimSpace(c.AgentID)
	c.SessionID = strings.TrimSpace(c.SessionID)
	c.GeneratedAt = c.GeneratedAt.UTC()
	c.Constraints = normalizeStrings(c.Constraints)
	c.Uncertainties = normalizeStrings(c.Uncertainties)
	for i := range c.Memories {
		m := &c.Memories[i]
		m.MemoryID = strings.TrimSpace(m.MemoryID)
		m.MemoryType = strings.TrimSpace(m.MemoryType)
		m.Summary = strings.TrimSpace(m.Summary)
		m.Content = strings.TrimSpace(m.Content)
		m.Tags = normalizeStrings(m.Tags)
		m.SourceExperienceIDs = normalizeStrings(m.SourceExperienceIDs)
		m.SourceEventIDs = normalizeStrings(m.SourceEventIDs)
	}
	for i := range c.Knowledge {
		k := &c.Knowledge[i]
		k.KnowledgeID = strings.TrimSpace(k.KnowledgeID)
		k.Title = strings.TrimSpace(k.Title)
		k.Claim = strings.TrimSpace(k.Claim)
		k.Status = strings.TrimSpace(k.Status)
		k.EvidenceRefs = normalizeStrings(k.EvidenceRefs)
		k.SourceMemoryIDs = normalizeStrings(k.SourceMemoryIDs)
	}
	for i := range c.Seeds {
		s := &c.Seeds[i]
		s.SeedID = strings.TrimSpace(s.SeedID)
		s.Name = strings.TrimSpace(s.Name)
		s.Disposition = strings.TrimSpace(s.Disposition)
		s.Rationale = strings.TrimSpace(s.Rationale)
		s.ActivationID = strings.TrimSpace(s.ActivationID)
		s.SourceExperienceIDs = normalizeStrings(s.SourceExperienceIDs)
		s.SourceKnowledgeIDs = normalizeStrings(s.SourceKnowledgeIDs)
	}
}

// Validate checks the projection invariants and reports every problem at once.
func (c CognitiveContext) Validate() error {
	var problems []string
	if strings.TrimSpace(c.TaskID) == "" {
		problems = append(problems, "task_id is required")
	}
	if c.GeneratedAt.IsZero() {
		problems = append(problems, "generated_at is required")
	}
	if hasEmpty(c.Constraints) {
		problems = append(problems, "constraints must not contain empty values")
	}
	if hasEmpty(c.Uncertainties) {
		problems = append(problems, "uncertainties must not contain empty values")
	}

	seenMemories := make(map[string]struct{}, len(c.Memories))
	for i, m := range c.Memories {
		label := fmt.Sprintf("memories[%d]", i)
		if strings.TrimSpace(m.MemoryID) == "" {
			problems = append(problems, label+": memory_id is required")
		} else if _, dup := seenMemories[m.MemoryID]; dup {
			problems = append(problems, fmt.Sprintf("%s: duplicate memory_id %q", label, m.MemoryID))
		} else {
			seenMemories[m.MemoryID] = struct{}{}
		}
		if strings.TrimSpace(m.MemoryType) == "" {
			problems = append(problems, label+": memory_type is required")
		}
		if !validScore(m.Relevance) {
			problems = append(problems, label+": relevance must be between 0 and 1")
		}
		if len(m.SourceExperienceIDs) == 0 {
			problems = append(problems, label+": source_experience_ids must contain at least one experience id")
		}
		if hasEmpty(m.SourceExperienceIDs) || hasEmpty(m.SourceEventIDs) || hasEmpty(m.Tags) {
			problems = append(problems, label+": slices must not contain empty values")
		}
	}

	seenKnowledge := make(map[string]struct{}, len(c.Knowledge))
	for i, k := range c.Knowledge {
		label := fmt.Sprintf("knowledge[%d]", i)
		if strings.TrimSpace(k.KnowledgeID) == "" {
			problems = append(problems, label+": knowledge_id is required")
		} else if _, dup := seenKnowledge[k.KnowledgeID]; dup {
			problems = append(problems, fmt.Sprintf("%s: duplicate knowledge_id %q", label, k.KnowledgeID))
		} else {
			seenKnowledge[k.KnowledgeID] = struct{}{}
		}
		if strings.TrimSpace(k.Title) == "" {
			problems = append(problems, label+": title is required")
		}
		if !validScore(k.Confidence) {
			problems = append(problems, label+": confidence must be between 0 and 1")
		}
		if strings.TrimSpace(k.Status) == "" {
			problems = append(problems, label+": status is required")
		}
		if !validScore(k.Relevance) {
			problems = append(problems, label+": relevance must be between 0 and 1")
		}
		if len(k.EvidenceRefs) == 0 {
			problems = append(problems, label+": evidence_refs must contain at least one evidence reference")
		}
		if hasEmpty(k.EvidenceRefs) || hasEmpty(k.SourceMemoryIDs) {
			problems = append(problems, label+": slices must not contain empty values")
		}
	}

	seenSeeds := make(map[string]struct{}, len(c.Seeds))
	for i, s := range c.Seeds {
		label := fmt.Sprintf("seeds[%d]", i)
		if strings.TrimSpace(s.SeedID) == "" {
			problems = append(problems, label+": seed_id is required")
		} else if _, dup := seenSeeds[s.SeedID]; dup {
			problems = append(problems, fmt.Sprintf("%s: duplicate seed_id %q", label, s.SeedID))
		} else {
			seenSeeds[s.SeedID] = struct{}{}
		}
		if !validScore(s.Relevance) {
			problems = append(problems, label+": relevance must be between 0 and 1")
		}
		if !validScore(s.Activation) {
			problems = append(problems, label+": activation must be between 0 and 1")
		}
		if len(s.SourceExperienceIDs) == 0 && len(s.SourceKnowledgeIDs) == 0 {
			problems = append(problems, label+": at least one of source_experience_ids or source_knowledge_ids is required")
		}
		if hasEmpty(s.SourceExperienceIDs) || hasEmpty(s.SourceKnowledgeIDs) {
			problems = append(problems, label+": slices must not contain empty values")
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("invalid cognitive context: %s", strings.Join(problems, "; "))
	}
	return nil
}

func validScore(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

func normalizeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func hasEmpty(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			return true
		}
	}
	return false
}
