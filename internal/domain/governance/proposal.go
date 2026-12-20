// Package governance defines the human/authorized review boundary of cognitive
// state: proposals, cognitive transitions and audit records.
//
// A Proposal is not Authorization; Authorization is not Execution; and an
// accepted proposal must never silently bypass explicit state transition rules.
// The package depends only on the standard library.
package governance

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotPending is returned when a proposal transition is attempted on a
// proposal that is not pending.
var ErrNotPending = errors.New("governance: proposal is not pending")

// ProposalType identifies the kind of cognitive entity a proposal would
// create when accepted.
type ProposalType string

const (
	ProposalExperience ProposalType = "experience"
	ProposalMemory     ProposalType = "memory"
	ProposalKnowledge  ProposalType = "knowledge"
	ProposalSeed       ProposalType = "seed"
	// ProposalEvaluation would create an evidence-backed Evaluation record
	// when accepted. Like every proposal it never modifies Seed scores or
	// statuses and never claims causal contribution.
	ProposalEvaluation ProposalType = "evaluation"
)

// Valid reports whether t is a supported proposal type.
func (t ProposalType) Valid() bool {
	switch t {
	case ProposalExperience, ProposalMemory, ProposalKnowledge, ProposalSeed, ProposalEvaluation:
		return true
	}
	return false
}

// ProposalStatus is the review status of a proposal.
type ProposalStatus string

const (
	ProposalPending    ProposalStatus = "pending"
	ProposalAccepted   ProposalStatus = "accepted"
	ProposalRejected   ProposalStatus = "rejected"
	ProposalSuperseded ProposalStatus = "superseded"
)

// Valid reports whether s is a known proposal status.
func (s ProposalStatus) Valid() bool {
	switch s {
	case ProposalPending, ProposalAccepted, ProposalRejected, ProposalSuperseded:
		return true
	}
	return false
}

// CognitiveProposal is a structured, reviewable proposal for a cognitive state
// change. The payload is opaque to the protocol and interpreted by the
// application service for its ProposalType; generation alone never modifies
// authoritative state.
type CognitiveProposal struct {
	ID           string            `json:"id"`
	ProposalType ProposalType      `json:"proposal_type"`
	Payload      json.RawMessage   `json:"payload"`
	SourceTaskID string            `json:"source_task_id,omitempty"`
	EvidenceRefs []string          `json:"evidence_refs,omitempty"`
	Status       ProposalStatus    `json:"status"`
	CreatedAt    time.Time         `json:"created_at"`
	ReviewedAt   *time.Time        `json:"reviewed_at,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// Normalize trims text fields, canonicalizes evidence refs and converts
// timestamps to UTC. Payload bytes are preserved verbatim.
func (p *CognitiveProposal) Normalize() {
	p.ID = strings.TrimSpace(p.ID)
	p.ProposalType = ProposalType(strings.TrimSpace(string(p.ProposalType)))
	p.SourceTaskID = strings.TrimSpace(p.SourceTaskID)
	p.Status = ProposalStatus(strings.TrimSpace(string(p.Status)))
	p.EvidenceRefs = normalizeStrings(p.EvidenceRefs)
	p.CreatedAt = p.CreatedAt.UTC()
	if p.ReviewedAt != nil {
		t := p.ReviewedAt.UTC()
		p.ReviewedAt = &t
	}
}

// Validate checks the proposal invariants and reports every problem at once.
func (p CognitiveProposal) Validate() error {
	var problems []string
	if strings.TrimSpace(p.ID) == "" {
		problems = append(problems, "id is required")
	}
	if !p.ProposalType.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported proposal_type %q (supported: experience, memory, knowledge, seed, evaluation)", p.ProposalType))
	}
	if len(p.Payload) == 0 {
		problems = append(problems, "payload is required")
	} else if !json.Valid(p.Payload) {
		problems = append(problems, "payload must be valid JSON")
	}
	if !p.Status.Valid() {
		problems = append(problems, fmt.Sprintf("unsupported status %q (supported: pending, accepted, rejected, superseded)", p.Status))
	}
	if hasEmpty(p.EvidenceRefs) {
		problems = append(problems, "evidence_refs must not contain empty values")
	}
	if p.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	switch p.Status {
	case ProposalPending, ProposalSuperseded:
		if p.ReviewedAt != nil {
			problems = append(problems, "reviewed_at must be empty while the proposal is not reviewed")
		}
	case ProposalAccepted, ProposalRejected:
		if p.ReviewedAt == nil {
			problems = append(problems, "reviewed_at is required for accepted or rejected proposals")
		} else if !p.CreatedAt.IsZero() && p.ReviewedAt.Before(p.CreatedAt) {
			problems = append(problems, "reviewed_at must not be before created_at")
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid proposal: %s", strings.Join(problems, "; "))
	}
	return nil
}

// Approve marks a pending proposal accepted at the given review time.
func (p *CognitiveProposal) Approve(at time.Time) error {
	return p.review(ProposalAccepted, at)
}

// Reject marks a pending proposal rejected at the given review time.
func (p *CognitiveProposal) Reject(at time.Time) error {
	return p.review(ProposalRejected, at)
}

// Supersede marks a pending proposal superseded without a review result.
func (p *CognitiveProposal) Supersede() error {
	if p.Status != ProposalPending {
		return fmt.Errorf("%w: %s", ErrNotPending, p.Status)
	}
	p.Status = ProposalSuperseded
	p.ReviewedAt = nil
	return nil
}

func (p *CognitiveProposal) review(status ProposalStatus, at time.Time) error {
	if p.Status != ProposalPending {
		return fmt.Errorf("%w: %s", ErrNotPending, p.Status)
	}
	if at.IsZero() {
		return errors.New("governance: review time is required")
	}
	reviewed := at.UTC()
	p.Status = status
	p.ReviewedAt = &reviewed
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
