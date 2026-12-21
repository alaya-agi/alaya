// Package cognitive implements the cognitive application services: proposal
// submission and review (approval or rejection), provenance-checked creation
// of Experience, Memory, Knowledge, Seed and Evaluation records, read-side
// inspection of proposals, Seeds and evaluations, governed Seed adoption,
// rejection and retirement, rule-based Memory/Knowledge retrieval, cognitive
// context projection for a task, and persisted Seed activation records.
//
// Persistence is accessed through the Store/Tx ports declared here; adapters
// such as internal/storage/sqlite implement them. This package never imports
// SQLite, CLI or Agent-specific integrations.
package cognitive

import (
	"context"
	"errors"

	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/experience"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// Sentinel errors returned by Store implementations and the service.
var (
	// ErrNotFound is returned when a requested proposal, Seed, cognitive
	// entity or referenced provenance record does not exist.
	ErrNotFound = errors.New("cognitive: not found")
	// ErrUnsupportedProposalType is returned when a proposal carries a type
	// that the cognitive service cannot apply.
	ErrUnsupportedProposalType = errors.New("cognitive: unsupported proposal type")
	// ErrInvalidReference is returned when a proposal references an existing
	// record that does not match the proposal semantics, such as a Seed
	// activation that belongs to another Seed or task.
	ErrInvalidReference = errors.New("cognitive: invalid reference")
)

const (
	defaultListLimit = 50
	maxListLimit     = 1000
)

// ProposalFilter narrows proposal listings.
type ProposalFilter struct {
	Status governance.ProposalStatus
	Type   governance.ProposalType
	Limit  int
}

// SeedFilter narrows Seed listings.
type SeedFilter struct {
	Status     seed.Status
	OriginType string
	// Query filters Seeds by searchable text (name, description, disposition,
	// applicability, expected_effect); every query unit must match.
	Query string
	// Units is derived from Query by Service.ListSeeds. Adapters match every
	// unit against the searchable text columns.
	Units []string
	Limit int
}

// EvaluationFilter narrows evaluation record listings. Every non-empty field
// is an exact match.
type EvaluationFilter struct {
	TaskID           string
	ExperienceID     string
	SeedID           string
	SeedActivationID string
	Kind             evaluation.Kind
	Limit            int
}

// Store is the persistence port required by the cognitive service.
type Store interface {
	// Transaction runs fn atomically. Returning an error from fn rolls the
	// transaction back and returns that error.
	Transaction(ctx context.Context, fn func(tx Tx) error) error

	ListProposals(ctx context.Context, filter ProposalFilter) ([]governance.CognitiveProposal, error)
	GetProposal(ctx context.Context, id string) (*governance.CognitiveProposal, error)

	ListSeeds(ctx context.Context, filter SeedFilter) ([]seed.Seed, error)
	// ListActiveSeeds returns every Seed whose status is active. Context
	// projection uses it to consider all active Seeds without a list limit.
	ListActiveSeeds(ctx context.Context) ([]seed.Seed, error)
	GetSeed(ctx context.Context, id string) (*seed.Seed, error)

	GetExperience(ctx context.Context, id string) (*experience.Experience, error)
	GetMemory(ctx context.Context, id string) (*memory.Memory, error)
	GetKnowledge(ctx context.Context, id string) (*knowledge.Knowledge, error)

	ListEvaluations(ctx context.Context, filter EvaluationFilter) ([]evaluation.Record, error)
	GetEvaluation(ctx context.Context, id string) (*evaluation.Record, error)

	// FindMemories and FindKnowledge return candidate entities matching the
	// retrieval filter (IDs, statuses and text units), with provenance
	// loaded. Ranking and limits are applied by the application service.
	FindMemories(ctx context.Context, query MemoryRetrieval) ([]memory.Memory, error)
	FindKnowledge(ctx context.Context, query KnowledgeRetrieval) ([]knowledge.Knowledge, error)

	ListActivations(ctx context.Context, filter ActivationFilter) ([]activation.Activation, error)

	ListTransitions(ctx context.Context, entityType governance.EntityType, entityID string) ([]governance.CognitiveTransition, error)
	ListAuditLogs(ctx context.Context, entityType governance.EntityType, entityID string) ([]governance.AuditLog, error)
}

// MemoryRetrieval describes candidate selection for Memory retrieval.
// Units are matched against the memory searchable text (content, summary,
// tags): units of 3+ runes use the FTS5 trigram index, shorter units use LIKE.
// MatchAll joins unit conditions with AND; otherwise with OR. IDs and Statuses
// restrict the candidate set (empty = unrestricted).
type MemoryRetrieval struct {
	Units    []string
	MatchAll bool
	IDs      []string
	Statuses []string
}

// KnowledgeRetrieval describes candidate selection for Knowledge retrieval.
// Units are matched against the knowledge searchable text (title, claim,
// explanation, context, limitations); see MemoryRetrieval for matching rules.
type KnowledgeRetrieval struct {
	Units    []string
	MatchAll bool
	IDs      []string
	Statuses []string
}

// Tx is the transactional persistence view passed to Store.Transaction. It is
// valid only for the duration of the callback.
type Tx interface {
	GetProposal(ctx context.Context, id string) (*governance.CognitiveProposal, error)
	CreateProposal(ctx context.Context, p governance.CognitiveProposal) error
	// UpdateProposal persists the review outcome and must only match a
	// proposal that is still pending.
	UpdateProposal(ctx context.Context, p governance.CognitiveProposal) error

	// Existence checks used to validate provenance references inside the
	// approval transaction.
	TaskExists(ctx context.Context, id string) (bool, error)
	EventExists(ctx context.Context, id string) (bool, error)
	ExperienceExists(ctx context.Context, id string) (bool, error)
	MemoryExists(ctx context.Context, id string) (bool, error)
	KnowledgeExists(ctx context.Context, id string) (bool, error)
	SeedExists(ctx context.Context, id string) (bool, error)

	CreateExperience(ctx context.Context, e experience.Experience) error
	CreateMemory(ctx context.Context, m memory.Memory) error
	CreateKnowledge(ctx context.Context, k knowledge.Knowledge) error
	CreateSeed(ctx context.Context, s seed.Seed) error
	CreateEvaluation(ctx context.Context, e evaluation.Record) error

	// GetKnowledge loads a Knowledge entity with provenance inside the
	// transaction so Seed policy can evaluate trusted source status.
	GetKnowledge(ctx context.Context, id string) (*knowledge.Knowledge, error)

	// Seed lifecycle transitions used by the governed adoption workflow.
	GetSeed(ctx context.Context, id string) (*seed.Seed, error)
	UpdateSeedStatus(ctx context.Context, s seed.Seed, expectedFrom seed.Status) error

	// GetActivation loads a recorded Seed activation so Seed contribution
	// evaluations can verify that the activation belongs to the evaluated
	// Seed and task.
	GetActivation(ctx context.Context, id string) (*activation.Activation, error)

	RecordTransition(ctx context.Context, t governance.CognitiveTransition) error
	RecordAudit(ctx context.Context, a governance.AuditLog) error
	RecordActivation(ctx context.Context, a activation.Activation) error
}
