package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/alaya-agi/alaya/internal/domain/experience"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// CognitiveStore implements cognitive.Store on top of SQLite.
type CognitiveStore struct {
	db *sql.DB
}

// NewCognitiveStore wraps db as a cognitive persistence adapter.
func NewCognitiveStore(db *sql.DB) *CognitiveStore {
	return &CognitiveStore{db: db}
}

// Transaction runs fn in a single SQLite transaction (immediate lock via DSN).
func (s *CognitiveStore) Transaction(ctx context.Context, fn func(tx cognitive.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cognitive transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&cognitiveTx{tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit cognitive transaction: %w", err)
	}
	return nil
}

func (s *CognitiveStore) ListProposals(ctx context.Context, filter cognitive.ProposalFilter) ([]governance.CognitiveProposal, error) {
	var where []string
	var args []any
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, string(filter.Status))
	}
	if filter.Type != "" {
		where = append(where, "proposal_type = ?")
		args = append(args, string(filter.Type))
	}
	query := proposalSelectColumns + " FROM proposals"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	defer rows.Close()
	var out []governance.CognitiveProposal
	for rows.Next() {
		item, err := scanProposal(rows)
		if err != nil {
			return nil, fmt.Errorf("list proposals: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	return out, nil
}

func (s *CognitiveStore) GetProposal(ctx context.Context, id string) (*governance.CognitiveProposal, error) {
	return getProposal(ctx, s.db, id)
}

func (s *CognitiveStore) ListSeeds(ctx context.Context, filter cognitive.SeedFilter) ([]seed.Seed, error) {
	var where []string
	var args []any
	if filter.Status != "" {
		where = append(where, "status = ?")
		args = append(args, string(filter.Status))
	}
	if filter.OriginType != "" {
		where = append(where, "origin_type = ?")
		args = append(args, filter.OriginType)
	}
	for _, unit := range filter.Units {
		like := "%" + escapeLike(strings.ToLower(unit)) + "%"
		where = append(where, `(LOWER(name) LIKE ? ESCAPE '\' OR LOWER(description) LIKE ? ESCAPE '\' OR LOWER(disposition) LIKE ? ESCAPE '\' OR LOWER(applicability) LIKE ? ESCAPE '\' OR LOWER(expected_effect) LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like, like)
	}
	query := seedSelectColumns + " FROM seeds"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))
	return s.querySeeds(ctx, query, args...)
}

// ListActiveSeeds returns every active Seed. Context projection must consider
// all of them, so this query deliberately has no LIMIT.
func (s *CognitiveStore) ListActiveSeeds(ctx context.Context) ([]seed.Seed, error) {
	query := seedSelectColumns + " FROM seeds WHERE status = ? ORDER BY created_at DESC, id DESC"
	return s.querySeeds(ctx, query, string(seed.StatusActive))
}

func (s *CognitiveStore) querySeeds(ctx context.Context, query string, args ...any) ([]seed.Seed, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list seeds: %w", err)
	}
	defer rows.Close()
	var out []seed.Seed
	for rows.Next() {
		item, err := scanSeed(rows)
		if err != nil {
			return nil, fmt.Errorf("list seeds: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list seeds: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("list seeds: %w", err)
	}
	for i := range out {
		if err := loadSeedProvenance(ctx, s.db, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *CognitiveStore) GetSeed(ctx context.Context, id string) (*seed.Seed, error) {
	item, err := getSeedRow(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	if err := loadSeedProvenance(ctx, s.db, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// ListEvaluations returns evaluation records matching the exact field filters,
// newest first.
func (s *CognitiveStore) ListEvaluations(ctx context.Context, filter cognitive.EvaluationFilter) ([]evaluation.Record, error) {
	var where []string
	var args []any
	for _, clause := range []struct {
		column string
		value  string
	}{
		{"task_id", filter.TaskID},
		{"experience_id", filter.ExperienceID},
		{"seed_id", filter.SeedID},
		{"seed_activation_id", filter.SeedActivationID},
		{"kind", string(filter.Kind)},
	} {
		if clause.value != "" {
			where = append(where, clause.column+" = ?")
			args = append(args, clause.value)
		}
	}
	query := evaluationSelectColumns + " FROM evaluations"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list evaluations: %w", err)
	}
	defer rows.Close()
	var out []evaluation.Record
	for rows.Next() {
		item, err := scanEvaluation(rows)
		if err != nil {
			return nil, fmt.Errorf("list evaluations: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list evaluations: %w", err)
	}
	return out, nil
}

func (s *CognitiveStore) GetEvaluation(ctx context.Context, id string) (*evaluation.Record, error) {
	return getEvaluation(ctx, s.db, id)
}

func (s *CognitiveStore) GetExperience(ctx context.Context, id string) (*experience.Experience, error) {
	return getExperience(ctx, s.db, id)
}

func (s *CognitiveStore) GetMemory(ctx context.Context, id string) (*memory.Memory, error) {
	return getMemory(ctx, s.db, id)
}

func (s *CognitiveStore) GetKnowledge(ctx context.Context, id string) (*knowledge.Knowledge, error) {
	return getKnowledge(ctx, s.db, id)
}

// FindMemories selects candidate memories using the FTS5 trigram index for
// units of 3+ runes and LIKE for shorter units, plus optional ID/status
// restrictions. Provenance is loaded for every returned row.
func (s *CognitiveStore) FindMemories(ctx context.Context, query cognitive.MemoryRetrieval) ([]memory.Memory, error) {
	where, args := buildRetrievalWhere("memory_fts", "memory_id",
		[]string{"content", "summary", "tags"}, query.IDs, query.Statuses, query.Units, query.MatchAll)
	rows, err := s.db.QueryContext(ctx, memorySelectColumns+" FROM memories"+where+" ORDER BY created_at DESC, id ASC", args...)
	if err != nil {
		return nil, fmt.Errorf("find memories: %w", err)
	}
	var out []memory.Memory
	for rows.Next() {
		item, err := scanMemory(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("find memories: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("find memories: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("find memories: %w", err)
	}
	for i := range out {
		if err := loadMemoryProvenance(ctx, s.db, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// FindKnowledge selects candidate knowledge items using the FTS5 trigram
// index for units of 3+ runes and LIKE for shorter units, plus optional
// ID/status restrictions. Provenance is loaded for every returned row.
func (s *CognitiveStore) FindKnowledge(ctx context.Context, query cognitive.KnowledgeRetrieval) ([]knowledge.Knowledge, error) {
	where, args := buildRetrievalWhere("knowledge_fts", "knowledge_id",
		[]string{"title", "claim", "explanation", "context", "limitations"},
		query.IDs, query.Statuses, query.Units, query.MatchAll)
	rows, err := s.db.QueryContext(ctx, knowledgeSelectColumns+" FROM knowledge"+where+" ORDER BY created_at DESC, id ASC", args...)
	if err != nil {
		return nil, fmt.Errorf("find knowledge: %w", err)
	}
	var out []knowledge.Knowledge
	for rows.Next() {
		item, err := scanKnowledge(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("find knowledge: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("find knowledge: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("find knowledge: %w", err)
	}
	for i := range out {
		if err := loadKnowledgeProvenance(ctx, s.db, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ListActivations returns recorded Seed activations, newest first.
func (s *CognitiveStore) ListActivations(ctx context.Context, filter cognitive.ActivationFilter) ([]activation.Activation, error) {
	query := activationSelectColumns + " FROM seed_activations"
	var where []string
	var args []any
	if filter.SeedID != "" {
		where = append(where, "seed_id = ?")
		args = append(args, filter.SeedID)
	}
	if filter.TaskID != "" {
		where = append(where, "task_id = ?")
		args = append(args, filter.TaskID)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, normalizeStoreLimit(filter.Limit))

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list activations: %w", err)
	}
	defer rows.Close()
	var out []activation.Activation
	for rows.Next() {
		item, err := scanActivation(rows)
		if err != nil {
			return nil, fmt.Errorf("list activations: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list activations: %w", err)
	}
	return out, nil
}

func (s *CognitiveStore) ListTransitions(ctx context.Context, entityType governance.EntityType, entityID string) ([]governance.CognitiveTransition, error) {
	rows, err := s.db.QueryContext(ctx,
		transitionSelectColumns+` FROM cognitive_transitions WHERE entity_type = ? AND entity_id = ? ORDER BY created_at ASC, rowid ASC`,
		string(entityType), entityID)
	if err != nil {
		return nil, fmt.Errorf("list cognitive transitions: %w", err)
	}
	defer rows.Close()
	var out []governance.CognitiveTransition
	for rows.Next() {
		item, err := scanTransition(rows)
		if err != nil {
			return nil, fmt.Errorf("list cognitive transitions: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list cognitive transitions: %w", err)
	}
	return out, nil
}

func (s *CognitiveStore) ListAuditLogs(ctx context.Context, entityType governance.EntityType, entityID string) ([]governance.AuditLog, error) {
	rows, err := s.db.QueryContext(ctx,
		auditSelectColumns+` FROM audit_logs WHERE entity_type = ? AND entity_id = ? ORDER BY created_at ASC, rowid ASC`,
		string(entityType), entityID)
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	defer rows.Close()
	var out []governance.AuditLog
	for rows.Next() {
		item, err := scanAudit(rows)
		if err != nil {
			return nil, fmt.Errorf("list audit logs: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}
	return out, nil
}

const proposalSelectColumns = `SELECT id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata`

const seedSelectColumns = `SELECT id, name, description, disposition, applicability, expected_effect, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata`

const experienceSelectColumns = `SELECT id, task_id, summary, situation, actions, outcome, lessons, evidence_refs, confidence, created_at, updated_at, metadata`

const memorySelectColumns = `SELECT id, memory_type, content, summary, tags, status, created_at, updated_at, metadata`

const knowledgeSelectColumns = `SELECT id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata`

const transitionSelectColumns = `SELECT id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata`

const auditSelectColumns = `SELECT id, entity_type, entity_id, action, actor, details, created_at, metadata`

const activationSelectColumns = `SELECT id, seed_id, task_id, agent_id, session_id, relevance, activation, rationale, task_description, context, created_at, metadata`

const evaluationSelectColumns = `SELECT id, kind, task_id, task_description, context, experience_id, seed_id, seed_activation_id, observed_behavior, task_outcome, evidence_refs, has_comparison, comparison, comparison_task_id, conclusion, causal_status, created_at, metadata`

// cognitiveQueryer is satisfied by *sql.DB and *sql.Tx.
type cognitiveQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// cognitiveExecutor is satisfied by *sql.Tx.
type cognitiveExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// cognitiveTx implements cognitive.Tx on one SQLite transaction.
type cognitiveTx struct {
	tx *sql.Tx
}

func (t *cognitiveTx) GetProposal(ctx context.Context, id string) (*governance.CognitiveProposal, error) {
	return getProposal(ctx, t.tx, id)
}

func getProposal(ctx context.Context, q cognitiveQueryer, id string) (*governance.CognitiveProposal, error) {
	row := q.QueryRowContext(ctx, proposalSelectColumns+" FROM proposals WHERE id = ?", id)
	item, err := scanProposal(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: proposal %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load proposal %q: %w", id, err)
	}
	return &item, nil
}

func (t *cognitiveTx) CreateProposal(ctx context.Context, p governance.CognitiveProposal) error {
	metadata, err := encodeMetadata(p.Metadata)
	if err != nil {
		return fmt.Errorf("encode proposal metadata: %w", err)
	}
	evidenceRefs, err := encodeStringSlice(p.EvidenceRefs)
	if err != nil {
		return fmt.Errorf("encode proposal evidence_refs: %w", err)
	}
	var sourceTaskID any
	if p.SourceTaskID != "" {
		sourceTaskID = p.SourceTaskID
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO proposals (id, proposal_type, payload, source_task_id, evidence_refs, status, created_at, reviewed_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?)`,
		p.ID, string(p.ProposalType), string(p.Payload), sourceTaskID, evidenceRefs, string(p.Status), formatTimestamp(p.CreatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert proposal %q: %w", p.ID, err)
	}
	return nil
}

func (t *cognitiveTx) UpdateProposal(ctx context.Context, p governance.CognitiveProposal) error {
	metadata, err := encodeMetadata(p.Metadata)
	if err != nil {
		return fmt.Errorf("encode proposal metadata: %w", err)
	}
	var reviewedAt any
	if p.ReviewedAt != nil {
		reviewedAt = formatTimestamp(*p.ReviewedAt)
	}
	// Status is part of the predicate: only a pending proposal may be reviewed,
	// so a concurrent or stale update can never overwrite a decided proposal.
	res, err := t.tx.ExecContext(ctx,
		`UPDATE proposals SET status = ?, reviewed_at = ?, metadata = ? WHERE id = ? AND status = 'pending'`,
		string(p.Status), reviewedAt, metadata, p.ID)
	if err != nil {
		return fmt.Errorf("update proposal %q: %w", p.ID, err)
	}
	if err := requireCognitiveAffected(res, "proposal", p.ID); err != nil {
		if errors.Is(err, cognitive.ErrNotFound) {
			var one int
			checkErr := t.tx.QueryRowContext(ctx, "SELECT 1 FROM proposals WHERE id = ?", p.ID).Scan(&one)
			if checkErr == nil {
				return fmt.Errorf("%w: proposal %q", governance.ErrNotPending, p.ID)
			}
			if !errors.Is(checkErr, sql.ErrNoRows) {
				return fmt.Errorf("check proposal %q status: %w", p.ID, checkErr)
			}
		}
		return err
	}
	return nil
}

func (t *cognitiveTx) TaskExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "tasks", id)
}

func (t *cognitiveTx) EventExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "events", id)
}

func (t *cognitiveTx) ExperienceExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "experiences", id)
}

func (t *cognitiveTx) MemoryExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "memories", id)
}

func (t *cognitiveTx) KnowledgeExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "knowledge", id)
}

func (t *cognitiveTx) GetKnowledge(ctx context.Context, id string) (*knowledge.Knowledge, error) {
	return getKnowledge(ctx, t.tx, id)
}

func (t *cognitiveTx) SeedExists(ctx context.Context, id string) (bool, error) {
	return rowExists(ctx, t.tx, "seeds", id)
}

func (t *cognitiveTx) GetSeed(ctx context.Context, id string) (*seed.Seed, error) {
	item, err := getSeedRow(ctx, t.tx, id)
	if err != nil {
		return nil, err
	}
	if err := loadSeedProvenance(ctx, t.tx, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

// UpdateSeedStatus persists a Seed lifecycle transition only when the stored
// status still matches expectedFrom, so a concurrent transition cannot be
// overwritten silently.
func (t *cognitiveTx) UpdateSeedStatus(ctx context.Context, s seed.Seed, expectedFrom seed.Status) error {
	metadata, err := encodeMetadata(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode seed metadata: %w", err)
	}
	res, err := t.tx.ExecContext(ctx,
		`UPDATE seeds SET status = ?, updated_at = ?, metadata = ? WHERE id = ? AND status = ?`,
		string(s.Status), formatTimestamp(s.UpdatedAt), metadata, s.ID, string(expectedFrom))
	if err != nil {
		return fmt.Errorf("update seed %q status: %w", s.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected for seed %q: %w", s.ID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: seed %q status changed concurrently (expected %q)", seed.ErrInvalidTransition, s.ID, expectedFrom)
	}
	return nil
}

func (t *cognitiveTx) GetActivation(ctx context.Context, id string) (*activation.Activation, error) {
	return getActivation(ctx, t.tx, id)
}

func (t *cognitiveTx) CreateEvaluation(ctx context.Context, e evaluation.Record) error {
	metadata, err := encodeMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("encode evaluation metadata: %w", err)
	}
	evidenceRefs, err := encodeStringSlice(e.EvidenceRefs)
	if err != nil {
		return fmt.Errorf("encode evaluation evidence_refs: %w", err)
	}
	hasComparison := 0
	if e.HasComparison {
		hasComparison = 1
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO evaluations (id, kind, task_id, task_description, context, experience_id, seed_id, seed_activation_id, observed_behavior, task_outcome, evidence_refs, has_comparison, comparison, comparison_task_id, conclusion, causal_status, created_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, string(e.Kind), e.TaskID, e.TaskDescription, e.Context,
		nullString(e.ExperienceID), nullString(e.SeedID), nullString(e.SeedActivationID),
		e.ObservedBehavior, e.TaskOutcome, evidenceRefs, hasComparison, e.Comparison,
		nullString(e.ComparisonTaskID), string(e.Conclusion), string(e.CausalStatus),
		formatTimestamp(e.CreatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert evaluation %q: %w", e.ID, err)
	}
	return nil
}

func rowExists(ctx context.Context, q cognitiveQueryer, table, id string) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, "SELECT 1 FROM "+table+" WHERE id = ?", id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check %s %q: %w", table, id, err)
	}
	return true, nil
}

func (t *cognitiveTx) CreateExperience(ctx context.Context, e experience.Experience) error {
	metadata, err := encodeMetadata(e.Metadata)
	if err != nil {
		return fmt.Errorf("encode experience metadata: %w", err)
	}
	actions, err := encodeStringSlice(e.Actions)
	if err != nil {
		return fmt.Errorf("encode experience actions: %w", err)
	}
	lessons, err := encodeStringSlice(e.Lessons)
	if err != nil {
		return fmt.Errorf("encode experience lessons: %w", err)
	}
	evidenceRefs, err := encodeStringSlice(e.EvidenceRefs)
	if err != nil {
		return fmt.Errorf("encode experience evidence_refs: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO experiences (id, task_id, summary, situation, actions, outcome, lessons, evidence_refs, confidence, created_at, updated_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.TaskID, e.Summary, e.Situation, actions, e.Outcome, lessons, evidenceRefs, e.Confidence,
		formatTimestamp(e.CreatedAt), formatTimestamp(e.UpdatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert experience %q: %w", e.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "experience_source_events", "experience_id", e.ID, "event_id", e.SourceEventIDs); err != nil {
		return fmt.Errorf("insert experience %q provenance: %w", e.ID, err)
	}
	return nil
}

func (t *cognitiveTx) CreateMemory(ctx context.Context, m memory.Memory) error {
	metadata, err := encodeMetadata(m.Metadata)
	if err != nil {
		return fmt.Errorf("encode memory metadata: %w", err)
	}
	tags, err := encodeStringSlice(m.Tags)
	if err != nil {
		return fmt.Errorf("encode memory tags: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO memories (id, memory_type, content, summary, tags, status, created_at, updated_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, string(m.Type), m.Content, m.Summary, tags, string(m.Status),
		formatTimestamp(m.CreatedAt), formatTimestamp(m.UpdatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert memory %q: %w", m.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "memory_source_experiences", "memory_id", m.ID, "experience_id", m.SourceExperienceIDs); err != nil {
		return fmt.Errorf("insert memory %q experiences: %w", m.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "memory_source_events", "memory_id", m.ID, "event_id", m.SourceEventIDs); err != nil {
		return fmt.Errorf("insert memory %q events: %w", m.ID, err)
	}
	return nil
}

func (t *cognitiveTx) CreateKnowledge(ctx context.Context, k knowledge.Knowledge) error {
	metadata, err := encodeMetadata(k.Metadata)
	if err != nil {
		return fmt.Errorf("encode knowledge metadata: %w", err)
	}
	evidenceRefs, err := encodeStringSlice(k.EvidenceRefs)
	if err != nil {
		return fmt.Errorf("encode knowledge evidence_refs: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO knowledge (id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, k.Title, k.Claim, k.Explanation, k.Context, evidenceRefs, k.Confidence, k.Limitations, string(k.Status),
		formatTimestamp(k.CreatedAt), formatTimestamp(k.UpdatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert knowledge %q: %w", k.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "knowledge_source_memories", "knowledge_id", k.ID, "memory_id", k.SourceMemoryIDs); err != nil {
		return fmt.Errorf("insert knowledge %q provenance: %w", k.ID, err)
	}
	return nil
}

func (t *cognitiveTx) CreateSeed(ctx context.Context, s seed.Seed) error {
	metadata, err := encodeMetadata(s.Metadata)
	if err != nil {
		return fmt.Errorf("encode seed metadata: %w", err)
	}
	lineage, err := encodeStringSlice(s.Lineage)
	if err != nil {
		return fmt.Errorf("encode seed lineage: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO seeds (id, name, description, disposition, applicability, expected_effect, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Name, s.Description, s.Disposition, s.Applicability, s.ExpectedEffect, s.OriginType,
		s.Strength, s.Confidence, s.Maturity, string(s.Status), lineage,
		formatTimestamp(s.CreatedAt), formatTimestamp(s.UpdatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert seed %q: %w", s.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "seed_source_experiences", "seed_id", s.ID, "experience_id", s.SourceExperienceIDs); err != nil {
		return fmt.Errorf("insert seed %q experiences: %w", s.ID, err)
	}
	if err := insertProvenance(ctx, t.tx, "seed_source_knowledge", "seed_id", s.ID, "knowledge_id", s.SourceKnowledgeIDs); err != nil {
		return fmt.Errorf("insert seed %q knowledge: %w", s.ID, err)
	}
	return nil
}

func (t *cognitiveTx) RecordTransition(ctx context.Context, tr governance.CognitiveTransition) error {
	metadata, err := encodeMetadata(tr.Metadata)
	if err != nil {
		return fmt.Errorf("encode transition metadata: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO cognitive_transitions (id, entity_type, entity_id, from_status, to_status, reason, trigger, actor, created_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		tr.ID, string(tr.EntityType), tr.EntityID, tr.FromStatus, tr.ToStatus, tr.Reason, tr.Trigger, tr.Actor,
		formatTimestamp(tr.CreatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert cognitive transition %q: %w", tr.ID, err)
	}
	return nil
}

func (t *cognitiveTx) RecordAudit(ctx context.Context, a governance.AuditLog) error {
	metadata, err := encodeMetadata(a.Metadata)
	if err != nil {
		return fmt.Errorf("encode audit metadata: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO audit_logs (id, entity_type, entity_id, action, actor, details, created_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, string(a.EntityType), a.EntityID, a.Action, a.Actor, a.Details, formatTimestamp(a.CreatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert audit log %q: %w", a.ID, err)
	}
	return nil
}

func (t *cognitiveTx) RecordActivation(ctx context.Context, a activation.Activation) error {
	metadata, err := encodeMetadata(a.Metadata)
	if err != nil {
		return fmt.Errorf("encode activation metadata: %w", err)
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO seed_activations (id, seed_id, task_id, agent_id, session_id, relevance, activation, rationale, task_description, context, created_at, metadata)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.SeedID, a.TaskID, a.AgentID, a.SessionID, a.Relevance, a.Activation, a.Rationale,
		a.TaskDescription, a.Context, formatTimestamp(a.CreatedAt), metadata)
	if err != nil {
		return fmt.Errorf("insert seed activation %q: %w", a.ID, err)
	}
	return nil
}

func insertProvenance(ctx context.Context, exec cognitiveExecutor, table, ownerCol, ownerID, refCol string, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	query := fmt.Sprintf("INSERT INTO %s (%s, %s, position) VALUES (?, ?, ?)", table, ownerCol, refCol)
	for i, ref := range refs {
		if _, err := exec.ExecContext(ctx, query, ownerID, ref, i); err != nil {
			return fmt.Errorf("reference %q: %w", ref, err)
		}
	}
	return nil
}

func getSeedRow(ctx context.Context, q cognitiveQueryer, id string) (seed.Seed, error) {
	row := q.QueryRowContext(ctx, seedSelectColumns+" FROM seeds WHERE id = ?", id)
	item, err := scanSeed(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return seed.Seed{}, fmt.Errorf("%w: seed %q", cognitive.ErrNotFound, id)
		}
		return seed.Seed{}, fmt.Errorf("load seed %q: %w", id, err)
	}
	return item, nil
}

func getActivation(ctx context.Context, q cognitiveQueryer, id string) (*activation.Activation, error) {
	row := q.QueryRowContext(ctx, activationSelectColumns+" FROM seed_activations WHERE id = ?", id)
	item, err := scanActivation(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: seed activation %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load seed activation %q: %w", id, err)
	}
	return &item, nil
}

func getEvaluation(ctx context.Context, q cognitiveQueryer, id string) (*evaluation.Record, error) {
	row := q.QueryRowContext(ctx, evaluationSelectColumns+" FROM evaluations WHERE id = ?", id)
	item, err := scanEvaluation(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: evaluation %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load evaluation %q: %w", id, err)
	}
	return &item, nil
}

func getExperience(ctx context.Context, q cognitiveQueryer, id string) (*experience.Experience, error) {
	row := q.QueryRowContext(ctx, experienceSelectColumns+" FROM experiences WHERE id = ?", id)
	item, err := scanExperience(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: experience %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load experience %q: %w", id, err)
	}
	refs, err := queryStringColumn(ctx, q, `SELECT event_id FROM experience_source_events WHERE experience_id = ? ORDER BY position ASC`, id)
	if err != nil {
		return nil, fmt.Errorf("load experience %q provenance: %w", id, err)
	}
	item.SourceEventIDs = refs
	return &item, nil
}

func getMemory(ctx context.Context, q cognitiveQueryer, id string) (*memory.Memory, error) {
	row := q.QueryRowContext(ctx, memorySelectColumns+" FROM memories WHERE id = ?", id)
	item, err := scanMemory(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: memory %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load memory %q: %w", id, err)
	}
	if err := loadMemoryProvenance(ctx, q, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

func loadMemoryProvenance(ctx context.Context, q cognitiveQueryer, item *memory.Memory) error {
	exps, err := queryStringColumn(ctx, q, `SELECT experience_id FROM memory_source_experiences WHERE memory_id = ? ORDER BY position ASC`, item.ID)
	if err != nil {
		return fmt.Errorf("load memory %q experiences: %w", item.ID, err)
	}
	events, err := queryStringColumn(ctx, q, `SELECT event_id FROM memory_source_events WHERE memory_id = ? ORDER BY position ASC`, item.ID)
	if err != nil {
		return fmt.Errorf("load memory %q events: %w", item.ID, err)
	}
	item.SourceExperienceIDs = exps
	item.SourceEventIDs = events
	return nil
}

func getKnowledge(ctx context.Context, q cognitiveQueryer, id string) (*knowledge.Knowledge, error) {
	row := q.QueryRowContext(ctx, knowledgeSelectColumns+" FROM knowledge WHERE id = ?", id)
	item, err := scanKnowledge(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: knowledge %q", cognitive.ErrNotFound, id)
		}
		return nil, fmt.Errorf("load knowledge %q: %w", id, err)
	}
	if err := loadKnowledgeProvenance(ctx, q, &item); err != nil {
		return nil, err
	}
	return &item, nil
}

func loadKnowledgeProvenance(ctx context.Context, q cognitiveQueryer, item *knowledge.Knowledge) error {
	memories, err := queryStringColumn(ctx, q, `SELECT memory_id FROM knowledge_source_memories WHERE knowledge_id = ? ORDER BY position ASC`, item.ID)
	if err != nil {
		return fmt.Errorf("load knowledge %q provenance: %w", item.ID, err)
	}
	item.SourceMemoryIDs = memories
	return nil
}

func loadSeedProvenance(ctx context.Context, q cognitiveQueryer, item *seed.Seed) error {
	exps, err := queryStringColumn(ctx, q, `SELECT experience_id FROM seed_source_experiences WHERE seed_id = ? ORDER BY position ASC`, item.ID)
	if err != nil {
		return fmt.Errorf("load seed %q experiences: %w", item.ID, err)
	}
	knowledgeIDs, err := queryStringColumn(ctx, q, `SELECT knowledge_id FROM seed_source_knowledge WHERE seed_id = ? ORDER BY position ASC`, item.ID)
	if err != nil {
		return fmt.Errorf("load seed %q knowledge: %w", item.ID, err)
	}
	item.SourceExperienceIDs = exps
	item.SourceKnowledgeIDs = knowledgeIDs
	return nil
}

func queryStringColumn(ctx context.Context, q cognitiveQueryer, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func scanProposal(sc rowScanner) (governance.CognitiveProposal, error) {
	var p governance.CognitiveProposal
	var proposalType, payload, evidenceRefs, status, createdAt, metadata string
	var sourceTaskID, reviewedAt sql.NullString
	if err := sc.Scan(&p.ID, &proposalType, &payload, &sourceTaskID, &evidenceRefs, &status, &createdAt, &reviewedAt, &metadata); err != nil {
		return governance.CognitiveProposal{}, err
	}
	p.ProposalType = governance.ProposalType(proposalType)
	p.Payload = json.RawMessage(payload)
	if sourceTaskID.Valid {
		p.SourceTaskID = sourceTaskID.String
	}
	if err := decodeStringSlice(evidenceRefs, &p.EvidenceRefs); err != nil {
		return governance.CognitiveProposal{}, fmt.Errorf("proposal %q evidence_refs: %w", p.ID, err)
	}
	p.Status = governance.ProposalStatus(status)
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return governance.CognitiveProposal{}, fmt.Errorf("proposal %q created_at: %w", p.ID, err)
	}
	p.CreatedAt = created
	if reviewedAt.Valid && reviewedAt.String != "" {
		reviewed, err := parseTimestamp(reviewedAt.String)
		if err != nil {
			return governance.CognitiveProposal{}, fmt.Errorf("proposal %q reviewed_at: %w", p.ID, err)
		}
		p.ReviewedAt = &reviewed
	}
	if err := decodeMetadata(metadata, &p.Metadata); err != nil {
		return governance.CognitiveProposal{}, fmt.Errorf("proposal %q: %w", p.ID, err)
	}
	return p, nil
}

func scanExperience(sc rowScanner) (experience.Experience, error) {
	var e experience.Experience
	var actions, lessons, evidenceRefs, createdAt, updatedAt, metadata string
	if err := sc.Scan(&e.ID, &e.TaskID, &e.Summary, &e.Situation, &actions, &e.Outcome, &lessons, &evidenceRefs, &e.Confidence, &createdAt, &updatedAt, &metadata); err != nil {
		return experience.Experience{}, err
	}
	if err := decodeStringSlice(actions, &e.Actions); err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q actions: %w", e.ID, err)
	}
	if err := decodeStringSlice(lessons, &e.Lessons); err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q lessons: %w", e.ID, err)
	}
	if err := decodeStringSlice(evidenceRefs, &e.EvidenceRefs); err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q evidence_refs: %w", e.ID, err)
	}
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q created_at: %w", e.ID, err)
	}
	updated, err := parseTimestamp(updatedAt)
	if err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q updated_at: %w", e.ID, err)
	}
	e.CreatedAt = created
	e.UpdatedAt = updated
	if err := decodeMetadata(metadata, &e.Metadata); err != nil {
		return experience.Experience{}, fmt.Errorf("experience %q: %w", e.ID, err)
	}
	return e, nil
}

func scanMemory(sc rowScanner) (memory.Memory, error) {
	var m memory.Memory
	var memoryType, tags, status, createdAt, updatedAt, metadata string
	if err := sc.Scan(&m.ID, &memoryType, &m.Content, &m.Summary, &tags, &status, &createdAt, &updatedAt, &metadata); err != nil {
		return memory.Memory{}, err
	}
	m.Type = memory.Type(memoryType)
	m.Status = memory.Status(status)
	if err := decodeStringSlice(tags, &m.Tags); err != nil {
		return memory.Memory{}, fmt.Errorf("memory %q tags: %w", m.ID, err)
	}
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return memory.Memory{}, fmt.Errorf("memory %q created_at: %w", m.ID, err)
	}
	updated, err := parseTimestamp(updatedAt)
	if err != nil {
		return memory.Memory{}, fmt.Errorf("memory %q updated_at: %w", m.ID, err)
	}
	m.CreatedAt = created
	m.UpdatedAt = updated
	if err := decodeMetadata(metadata, &m.Metadata); err != nil {
		return memory.Memory{}, fmt.Errorf("memory %q: %w", m.ID, err)
	}
	return m, nil
}

func scanKnowledge(sc rowScanner) (knowledge.Knowledge, error) {
	var k knowledge.Knowledge
	var evidenceRefs, status, createdAt, updatedAt, metadata string
	if err := sc.Scan(&k.ID, &k.Title, &k.Claim, &k.Explanation, &k.Context, &evidenceRefs, &k.Confidence, &k.Limitations, &status, &createdAt, &updatedAt, &metadata); err != nil {
		return knowledge.Knowledge{}, err
	}
	k.Status = knowledge.Status(status)
	if err := decodeStringSlice(evidenceRefs, &k.EvidenceRefs); err != nil {
		return knowledge.Knowledge{}, fmt.Errorf("knowledge %q evidence_refs: %w", k.ID, err)
	}
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return knowledge.Knowledge{}, fmt.Errorf("knowledge %q created_at: %w", k.ID, err)
	}
	updated, err := parseTimestamp(updatedAt)
	if err != nil {
		return knowledge.Knowledge{}, fmt.Errorf("knowledge %q updated_at: %w", k.ID, err)
	}
	k.CreatedAt = created
	k.UpdatedAt = updated
	if err := decodeMetadata(metadata, &k.Metadata); err != nil {
		return knowledge.Knowledge{}, fmt.Errorf("knowledge %q: %w", k.ID, err)
	}
	return k, nil
}

func scanSeed(sc rowScanner) (seed.Seed, error) {
	var s seed.Seed
	var originType, status, lineage, createdAt, updatedAt, metadata string
	if err := sc.Scan(&s.ID, &s.Name, &s.Description, &s.Disposition, &s.Applicability, &s.ExpectedEffect, &originType, &s.Strength, &s.Confidence, &s.Maturity, &status, &lineage, &createdAt, &updatedAt, &metadata); err != nil {
		return seed.Seed{}, err
	}
	s.OriginType = originType
	s.Status = seed.Status(status)
	if err := decodeStringSlice(lineage, &s.Lineage); err != nil {
		return seed.Seed{}, fmt.Errorf("seed %q lineage: %w", s.ID, err)
	}
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return seed.Seed{}, fmt.Errorf("seed %q created_at: %w", s.ID, err)
	}
	updated, err := parseTimestamp(updatedAt)
	if err != nil {
		return seed.Seed{}, fmt.Errorf("seed %q updated_at: %w", s.ID, err)
	}
	s.CreatedAt = created
	s.UpdatedAt = updated
	if err := decodeMetadata(metadata, &s.Metadata); err != nil {
		return seed.Seed{}, fmt.Errorf("seed %q: %w", s.ID, err)
	}
	return s, nil
}

func scanTransition(sc rowScanner) (governance.CognitiveTransition, error) {
	var tr governance.CognitiveTransition
	var entityType, createdAt, metadata string
	if err := sc.Scan(&tr.ID, &entityType, &tr.EntityID, &tr.FromStatus, &tr.ToStatus, &tr.Reason, &tr.Trigger, &tr.Actor, &createdAt, &metadata); err != nil {
		return governance.CognitiveTransition{}, err
	}
	tr.EntityType = governance.EntityType(entityType)
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return governance.CognitiveTransition{}, fmt.Errorf("transition %q created_at: %w", tr.ID, err)
	}
	tr.CreatedAt = created
	if err := decodeMetadata(metadata, &tr.Metadata); err != nil {
		return governance.CognitiveTransition{}, fmt.Errorf("transition %q: %w", tr.ID, err)
	}
	return tr, nil
}

func scanAudit(sc rowScanner) (governance.AuditLog, error) {
	var a governance.AuditLog
	var entityType, createdAt, metadata string
	if err := sc.Scan(&a.ID, &entityType, &a.EntityID, &a.Action, &a.Actor, &a.Details, &createdAt, &metadata); err != nil {
		return governance.AuditLog{}, err
	}
	a.EntityType = governance.EntityType(entityType)
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return governance.AuditLog{}, fmt.Errorf("audit log %q created_at: %w", a.ID, err)
	}
	a.CreatedAt = created
	if err := decodeMetadata(metadata, &a.Metadata); err != nil {
		return governance.AuditLog{}, fmt.Errorf("audit log %q: %w", a.ID, err)
	}
	return a, nil
}

func scanEvaluation(sc rowScanner) (evaluation.Record, error) {
	var e evaluation.Record
	var kind, evidenceRefs, conclusion, causalStatus, createdAt, metadata string
	var experienceID, seedID, seedActivationID, comparisonTaskID sql.NullString
	var hasComparison int
	if err := sc.Scan(&e.ID, &kind, &e.TaskID, &e.TaskDescription, &e.Context,
		&experienceID, &seedID, &seedActivationID, &e.ObservedBehavior, &e.TaskOutcome,
		&evidenceRefs, &hasComparison, &e.Comparison, &comparisonTaskID,
		&conclusion, &causalStatus, &createdAt, &metadata); err != nil {
		return evaluation.Record{}, err
	}
	e.Kind = evaluation.Kind(kind)
	e.ExperienceID = experienceID.String
	e.SeedID = seedID.String
	e.SeedActivationID = seedActivationID.String
	if err := decodeStringSlice(evidenceRefs, &e.EvidenceRefs); err != nil {
		return evaluation.Record{}, fmt.Errorf("evaluation %q evidence_refs: %w", e.ID, err)
	}
	e.HasComparison = hasComparison != 0
	e.ComparisonTaskID = comparisonTaskID.String
	e.Conclusion = evaluation.Conclusion(conclusion)
	e.CausalStatus = evaluation.CausalStatus(causalStatus)
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return evaluation.Record{}, fmt.Errorf("evaluation %q created_at: %w", e.ID, err)
	}
	e.CreatedAt = created
	if err := decodeMetadata(metadata, &e.Metadata); err != nil {
		return evaluation.Record{}, fmt.Errorf("evaluation %q: %w", e.ID, err)
	}
	return e, nil
}

func scanActivation(sc rowScanner) (activation.Activation, error) {
	var a activation.Activation
	var createdAt, metadata string
	if err := sc.Scan(&a.ID, &a.SeedID, &a.TaskID, &a.AgentID, &a.SessionID, &a.Relevance, &a.Activation,
		&a.Rationale, &a.TaskDescription, &a.Context, &createdAt, &metadata); err != nil {
		return activation.Activation{}, err
	}
	created, err := parseTimestamp(createdAt)
	if err != nil {
		return activation.Activation{}, fmt.Errorf("activation %q created_at: %w", a.ID, err)
	}
	a.CreatedAt = created
	if err := decodeMetadata(metadata, &a.Metadata); err != nil {
		return activation.Activation{}, fmt.Errorf("activation %q: %w", a.ID, err)
	}
	return a, nil
}

// buildRetrievalWhere builds the parameterized WHERE clause for memory or
// knowledge candidate selection. Units with 3+ runes use the FTS5 trigram
// index; shorter units use LIKE with an explicit escape character. IDs and
// statuses are optional restrictions.
func buildRetrievalWhere(ftsTable, ftsIDColumn string, likeColumns, ids, statuses, units []string, matchAll bool) (string, []any) {
	var clauses []string
	var args []any
	if len(ids) > 0 {
		clauses = append(clauses, "id IN ("+placeholders(len(ids))+")")
		for _, id := range ids {
			args = append(args, id)
		}
	}
	if len(statuses) > 0 {
		clauses = append(clauses, "status IN ("+placeholders(len(statuses))+")")
		for _, status := range statuses {
			args = append(args, status)
		}
	}
	if len(units) > 0 {
		unitClauses := make([]string, 0, len(units))
		var unitArgs []any
		for _, unit := range units {
			if utf8.RuneCountInString(unit) >= 3 {
				unitClauses = append(unitClauses,
					fmt.Sprintf("id IN (SELECT %s FROM %s WHERE %s MATCH ?)", ftsIDColumn, ftsTable, ftsTable))
				unitArgs = append(unitArgs, ftsPhrase(unit))
				continue
			}
			like := "%" + escapeLike(unit) + "%"
			parts := make([]string, 0, len(likeColumns))
			for _, column := range likeColumns {
				parts = append(parts, column+` LIKE ? ESCAPE '\'`)
				unitArgs = append(unitArgs, like)
			}
			unitClauses = append(unitClauses, "("+strings.Join(parts, " OR ")+")")
		}
		joiner := " AND "
		if !matchAll {
			joiner = " OR "
		}
		clauses = append(clauses, "("+strings.Join(unitClauses, joiner)+")")
		args = append(args, unitArgs...)
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func ftsPhrase(unit string) string {
	return `"` + strings.ReplaceAll(unit, `"`, `""`) + `"`
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func requireCognitiveAffected(res sql.Result, kind, id string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected for %s %q: %w", kind, id, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: %s %q", cognitive.ErrNotFound, kind, id)
	}
	return nil
}

func encodeStringSlice(in []string) (string, error) {
	if len(in) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func decodeStringSlice(raw string, dst *[]string) error {
	if strings.TrimSpace(raw) == "" {
		*dst = []string{}
		return nil
	}
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return err
	}
	if values == nil {
		values = []string{}
	}
	*dst = values
	return nil
}
