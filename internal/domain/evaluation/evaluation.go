// Package evaluation defines the Evaluation record: evidence-based evaluation
// of a completed task/Experience, or of a Seed activation's observable role in
// a task outcome, expressed with conservative non-causal conclusions.
//
// An Evaluation is not an Experience, Memory, Knowledge or Seed. Recording that
// a Seed was activated, or that a task succeeded after activation, never
// establishes that the Seed caused the outcome: CausalStatus is always
// "not_established" and conclusions that use a comparison remain explicitly
// comparative. Evaluation records are immutable evidence and never modify Seed
// scores, statuses or activation rows.
//
// The package depends only on the standard library.
package evaluation

import (
	"fmt"
	"strings"
	"time"
)

// Kind classifies what an Evaluation record assesses.
type Kind string

const (
	// KindExperience evaluates a completed task / submitted Experience outcome.
	KindExperience Kind = "experience"
	// KindSeedContribution evaluates observable behavior and outcome around a
	// recorded Seed activation, conservatively and without causal claims.
	KindSeedContribution Kind = "seed_contribution"
)

// Valid reports whether k is a known evaluation kind.
func (k Kind) Valid() bool {
	return k == KindExperience || k == KindSeedContribution
}

// Conclusion is the conservative, explicitly non-causal conclusion of an
// evaluation. Comparison-based conclusions require a meaningful comparison.
type Conclusion string

const (
	// ConclusionInconclusive means available evidence does not resolve whether
	// the outcome is attributable to the Seed or disposition.
	ConclusionInconclusive Conclusion = "inconclusive"
	// ConclusionNotAttributed means no contribution is attributed from the
	// recorded evidence (no comparison or no observable supporting evidence).
	ConclusionNotAttributed Conclusion = "not_attributed"
	// ConclusionConsistentWithComparison means the compared outcome is
	// consistent with the Seed's expected effect; this is still not proof.
	ConclusionConsistentWithComparison Conclusion = "consistent_with_comparison"
	// ConclusionInconsistentWithComparison means the compared outcome does not
	// align with the Seed's expected effect.
	ConclusionInconsistentWithComparison Conclusion = "inconsistent_with_comparison"
)

// Valid reports whether c is a known conclusion.
func (c Conclusion) Valid() bool {
	switch c {
	case ConclusionInconclusive, ConclusionNotAttributed,
		ConclusionConsistentWithComparison, ConclusionInconsistentWithComparison:
		return true
	}
	return false
}

// RequiresComparison reports whether c may only be used when a meaningful
// comparison is available.
func (c Conclusion) RequiresComparison() bool {
	return c == ConclusionConsistentWithComparison || c == ConclusionInconsistentWithComparison
}

// CausalStatus states the causal status of an evaluation. Evaluations never
// establish causal contribution in the MVP, so the only supported value is
// CausalNotEstablished; treating activation or a later success as proof of
// causation is rejected.
type CausalStatus string

const (
	// CausalNotEstablished means no causal contribution is established.
	CausalNotEstablished CausalStatus = "not_established"
)

// Valid reports whether c is a supported causal status.
func (c CausalStatus) Valid() bool {
	return c == CausalNotEstablished
}

// Record is an immutable, evidence-backed evaluation of a task or Experience
// and, for Seed contributions, of a recorded Seed activation in that task.
type Record struct {
	ID               string            `json:"id"`
	Kind             Kind              `json:"kind"`
	TaskID           string            `json:"task_id"`
	TaskDescription  string            `json:"task_description,omitempty"`
	Context          string            `json:"context,omitempty"`
	ExperienceID     string            `json:"experience_id,omitempty"`
	SeedID           string            `json:"seed_id,omitempty"`
	SeedActivationID string            `json:"seed_activation_id,omitempty"`
	ObservedBehavior string            `json:"observed_behavior,omitempty"`
	TaskOutcome      string            `json:"task_outcome"`
	EvidenceRefs     []string          `json:"evidence_refs"`
	HasComparison    bool              `json:"has_comparison"`
	Comparison       string            `json:"comparison,omitempty"`
	ComparisonTaskID string            `json:"comparison_task_id,omitempty"`
	Conclusion       Conclusion        `json:"conclusion"`
	CausalStatus     CausalStatus      `json:"causal_status"`
	CreatedAt        time.Time         `json:"created_at"`
	Metadata         map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes evidence references and converts
// timestamps to UTC. Empty conclusion/causal_status default to the conservative
// values (inconclusive / not_established). Metadata is copied.
func (r *Record) Normalize() {
	r.ID = strings.TrimSpace(r.ID)
	r.Kind = Kind(strings.TrimSpace(string(r.Kind)))
	r.TaskID = strings.TrimSpace(r.TaskID)
	r.TaskDescription = strings.TrimSpace(r.TaskDescription)
	r.Context = strings.TrimSpace(r.Context)
	r.ExperienceID = strings.TrimSpace(r.ExperienceID)
	r.SeedID = strings.TrimSpace(r.SeedID)
	r.SeedActivationID = strings.TrimSpace(r.SeedActivationID)
	r.ObservedBehavior = strings.TrimSpace(r.ObservedBehavior)
	r.TaskOutcome = strings.TrimSpace(r.TaskOutcome)
	r.EvidenceRefs = normalizeStrings(r.EvidenceRefs)
	r.Comparison = strings.TrimSpace(r.Comparison)
	r.ComparisonTaskID = strings.TrimSpace(r.ComparisonTaskID)
	r.Conclusion = Conclusion(strings.TrimSpace(string(r.Conclusion)))
	if r.Conclusion == "" {
		r.Conclusion = ConclusionInconclusive
	}
	r.CausalStatus = CausalStatus(strings.TrimSpace(string(r.CausalStatus)))
	if r.CausalStatus == "" {
		r.CausalStatus = CausalNotEstablished
	}
	r.CreatedAt = r.CreatedAt.UTC()
	if r.Metadata != nil {
		metadata := make(map[string]string, len(r.Metadata))
		for k, v := range r.Metadata {
			metadata[k] = v
		}
		r.Metadata = metadata
	}
}

// Validate checks the Evaluation invariants and reports every problem at once.
func (r Record) Validate() error {
	var problems []string
	if strings.TrimSpace(r.ID) == "" {
		problems = append(problems, "id is required")
	}
	if !r.Kind.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported kind %q (supported: experience, seed_contribution)", r.Kind))
	}
	if strings.TrimSpace(r.TaskID) == "" {
		problems = append(problems, "task_id is required")
	}
	if strings.TrimSpace(r.TaskOutcome) == "" {
		problems = append(problems, "task_outcome is required")
	}
	if len(r.EvidenceRefs) == 0 {
		problems = append(problems, "evidence_refs must contain at least one evidence reference")
	}
	if hasEmpty(r.EvidenceRefs) {
		problems = append(problems, "evidence_refs must not contain empty values")
	}
	if !r.Conclusion.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported conclusion %q (supported: inconclusive, not_attributed, consistent_with_comparison, inconsistent_with_comparison)", r.Conclusion))
	}
	if r.Conclusion.RequiresComparison() && !r.HasComparison {
		problems = append(problems, fmt.Sprintf("conclusion %q requires a meaningful comparison (has_comparison=true)", r.Conclusion))
	}
	if !r.CausalStatus.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported causal_status %q: evaluations only support %q and never establish causal contribution", r.CausalStatus, CausalNotEstablished))
	}

	switch r.Kind {
	case KindExperience:
		if strings.TrimSpace(r.ExperienceID) == "" {
			problems = append(problems, "experience_id is required for kind experience")
		}
		if strings.TrimSpace(r.SeedID) != "" || strings.TrimSpace(r.SeedActivationID) != "" {
			problems = append(problems, "seed_id and seed_activation_id must be empty for kind experience")
		}
	case KindSeedContribution:
		if strings.TrimSpace(r.SeedID) == "" {
			problems = append(problems, "seed_id is required for kind seed_contribution")
		}
		if strings.TrimSpace(r.SeedActivationID) == "" {
			problems = append(problems, "seed_activation_id is required for kind seed_contribution")
		}
	}

	if r.HasComparison {
		if strings.TrimSpace(r.Comparison) == "" && strings.TrimSpace(r.ComparisonTaskID) == "" {
			problems = append(problems, "comparison or comparison_task_id is required when has_comparison is true")
		}
		if id := strings.TrimSpace(r.ComparisonTaskID); id != "" && id == strings.TrimSpace(r.TaskID) {
			problems = append(problems, "comparison_task_id must differ from task_id")
		}
	} else {
		if strings.TrimSpace(r.Comparison) != "" || strings.TrimSpace(r.ComparisonTaskID) != "" {
			problems = append(problems, "comparison and comparison_task_id must be empty when has_comparison is false")
		}
	}

	if r.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid evaluation: %s", strings.Join(problems, "; "))
	}
	return nil
}

func normalizeStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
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
