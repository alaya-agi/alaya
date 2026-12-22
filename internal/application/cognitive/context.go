package cognitive

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/cogcontext"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

const (
	contextDefaultMemoryLimit    = 5
	contextDefaultKnowledgeLimit = 5
	contextDefaultSeedLimit      = 3
	contextDefaultMaxChars       = 4000
	contextMaxSectionLimit       = 50
	contextMaxItemsLimit         = contextMaxSectionLimit * 3
	contextMaxCharsLimit         = 100000
)

// ContextRequest is the input for building a cognitive context projection.
// TaskDescription is required. TaskID is optional: when empty, BuildContext
// allocates a UUIDv4 and returns it in CognitiveContext.TaskID so the caller
// can reuse it for subsequent calls in the same task. Zero or negative limits
// select the defaults; values above the maxima are clamped.
type ContextRequest struct {
	TaskID          string
	TaskDescription string
	WorkingContext  string
	AgentID         string
	SessionID       string
	MemoryLimit     int
	KnowledgeLimit  int
	SeedLimit       int
	MaxChars        int
}

// ActivationFilter narrows Seed activation listings.
type ActivationFilter struct {
	SeedID string
	TaskID string
	Limit  int
}

type seedCandidate struct {
	seed       seed.Seed
	relevance  float64
	activation float64
	rationale  string
}

// BuildContext projects relevant Memories and Knowledge together with every
// applicable active Seed for the task (all active Seeds are considered, without
// a list limit), validates the projection, records every projected Seed
// activation in one transaction, and returns the projection with provenance
// and explicit uncertainties. It never modifies Seed rows.
func (s *Service) BuildContext(ctx context.Context, req ContextRequest) (cogcontext.CognitiveContext, error) {
	if err := ctx.Err(); err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	req.TaskID = strings.TrimSpace(req.TaskID)
	if req.TaskID == "" {
		req.TaskID = s.newID()
	}
	req, err := s.normalizeContextRequest(req)
	if err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	now := s.now().UTC()
	matchText := req.TaskDescription
	if req.WorkingContext != "" {
		matchText += "\n" + req.WorkingContext
	}
	units := queryUnits(matchText)
	if len(units) == 0 {
		return cogcontext.CognitiveContext{}, errors.New("task description has no searchable terms")
	}
	lowerMatch := strings.ToLower(matchText)

	memHits, err := s.memoryHits(ctx, matchText, units, false, []string{string(memory.StatusActive)}, nil)
	if err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	memHits = filterMinRelevance(memHits, contextMinRelevance)
	if len(memHits) > req.MemoryLimit {
		memHits = memHits[:req.MemoryLimit]
	}

	knStatuses := []string{string(knowledge.StatusSupported), string(knowledge.StatusValidated)}
	if s.requireKnowledgeReview {
		knStatuses = []string{string(knowledge.StatusValidated)}
	}
	knHits, err := s.knowledgeHits(ctx, matchText, units, false, knStatuses, nil)
	if err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	knHits = filterMinRelevanceKnowledge(knHits, contextMinRelevance)
	if len(knHits) > req.KnowledgeLimit {
		knHits = knHits[:req.KnowledgeLimit]
	}

	seeds, err := s.store.ListActiveSeeds(ctx)
	if err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	seedCands := make([]seedCandidate, 0, len(seeds))
	for _, sd := range seeds {
		if cand, ok := evaluateSeed(sd, lowerMatch, units); ok {
			seedCands = append(seedCands, cand)
		}
	}
	sort.SliceStable(seedCands, func(i, j int) bool {
		a, b := seedCands[i], seedCands[j]
		if a.activation != b.activation {
			return a.activation > b.activation
		}
		if a.relevance != b.relevance {
			return a.relevance > b.relevance
		}
		if !a.seed.CreatedAt.Equal(b.seed.CreatedAt) {
			return a.seed.CreatedAt.After(b.seed.CreatedAt)
		}
		return a.seed.ID < b.seed.ID
	})
	if len(seedCands) > req.SeedLimit {
		seedCands = seedCands[:req.SeedLimit]
	}

	used, omitted, admitted := 0, 0, 0
	withinLimits := func(cost int) bool {
		if s.maxContextItems > 0 && admitted >= s.maxContextItems {
			return false
		}
		return used+cost <= req.MaxChars
	}
	memRefs := make([]cogcontext.MemoryReference, 0, len(memHits))
	for _, hit := range memHits {
		m := hit.Memory
		cost := utf8.RuneCountInString(m.Content) + utf8.RuneCountInString(m.Summary)
		if !withinLimits(cost) {
			omitted++
			continue
		}
		used += cost
		admitted++
		memRefs = append(memRefs, memoryReference(m, hit.Relevance))
	}

	knRefs := make([]cogcontext.KnowledgeReference, 0, len(knHits))
	for _, hit := range knHits {
		k := hit.Knowledge
		cost := utf8.RuneCountInString(k.Title) + utf8.RuneCountInString(k.Claim)
		if !withinLimits(cost) {
			omitted++
			continue
		}
		used += cost
		admitted++
		knRefs = append(knRefs, knowledgeReference(k, hit.Relevance))
	}

	includedSeeds := make([]seedCandidate, 0, len(seedCands))
	for _, cand := range seedCands {
		cost := utf8.RuneCountInString(cand.seed.Name) +
			utf8.RuneCountInString(cand.seed.Disposition) +
			utf8.RuneCountInString(cand.rationale)
		if !withinLimits(cost) {
			omitted++
			continue
		}
		used += cost
		admitted++
		includedSeeds = append(includedSeeds, cand)
	}

	seedRefs := make([]cogcontext.SeedActivation, 0, len(includedSeeds))
	records := make([]activation.Activation, 0, len(includedSeeds))
	for _, cand := range includedSeeds {
		rec := activation.Activation{
			ID:              s.newID(),
			SeedID:          cand.seed.ID,
			TaskID:          req.TaskID,
			AgentID:         req.AgentID,
			SessionID:       req.SessionID,
			Relevance:       cand.relevance,
			Activation:      cand.activation,
			Rationale:       cand.rationale,
			TaskDescription: req.TaskDescription,
			Context:         req.WorkingContext,
			CreatedAt:       now,
		}
		rec.Normalize()
		if err := rec.Validate(); err != nil {
			return cogcontext.CognitiveContext{}, err
		}
		records = append(records, rec)
		seedRefs = append(seedRefs, seedReference(cand, rec.ID))
	}

	uncertainties := make([]string, 0, 4)
	if len(seedRefs) > 0 {
		uncertainties = append(uncertainties, "seed activation is contextual and does not establish causal contribution")
	}
	for _, cand := range includedSeeds {
		if cand.seed.Maturity < 0.5 {
			uncertainties = append(uncertainties, fmt.Sprintf("seed %s has low maturity (%.2f)", cand.seed.ID, cand.seed.Maturity))
		}
	}
	for _, ref := range knRefs {
		if ref.Status != string(knowledge.StatusValidated) {
			uncertainties = append(uncertainties, fmt.Sprintf("knowledge %s is %s, not validated", ref.KnowledgeID, ref.Status))
		}
	}
	if omitted > 0 {
		uncertainties = append(uncertainties, fmt.Sprintf("context size limit omitted %d candidate item(s)", omitted))
	}

	out := cogcontext.CognitiveContext{
		TaskID:        req.TaskID,
		AgentID:       req.AgentID,
		SessionID:     req.SessionID,
		Memories:      memRefs,
		Knowledge:     knRefs,
		Seeds:         seedRefs,
		Uncertainties: uncertainties,
		GeneratedAt:   now,
	}
	out.Normalize()
	if err := out.Validate(); err != nil {
		return cogcontext.CognitiveContext{}, err
	}
	// Projection is fully validated before any activation row is written, so a
	// validation failure never leaves committed activations behind.
	if len(records) > 0 {
		if err := s.store.Transaction(ctx, func(tx Tx) error {
			for _, rec := range records {
				if err := tx.RecordActivation(ctx, rec); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return cogcontext.CognitiveContext{}, err
		}
	}
	s.logger.Info("context built",
		"task_id", req.TaskID,
		"memories", len(memRefs),
		"knowledge", len(knRefs),
		"seeds", len(seedRefs),
		"omitted", omitted,
	)
	for _, cand := range includedSeeds {
		s.logger.Info("seed activated",
			"seed_id", cand.seed.ID,
			"task_id", req.TaskID,
			"relevance", cand.relevance,
			"activation", cand.activation,
		)
	}
	return out, nil
}

// ListActivations returns recorded Seed activations, newest first.
func (s *Service) ListActivations(ctx context.Context, filter ActivationFilter) ([]activation.Activation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	filter.SeedID = strings.TrimSpace(filter.SeedID)
	filter.TaskID = strings.TrimSpace(filter.TaskID)
	filter.Limit = normalizeLimit(filter.Limit)
	items, err := s.store.ListActivations(ctx, filter)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []activation.Activation{}
	}
	return items, nil
}

func (s *Service) normalizeContextRequest(in ContextRequest) (ContextRequest, error) {
	return normalizeContextRequestWithDefault(in, s.defaultMaxChars)
}

func normalizeContextRequest(in ContextRequest) (ContextRequest, error) {
	return normalizeContextRequestWithDefault(in, contextDefaultMaxChars)
}

func normalizeContextRequestWithDefault(in ContextRequest, defaultMaxChars int) (ContextRequest, error) {
	in.TaskID = strings.TrimSpace(in.TaskID)
	if in.TaskID == "" {
		return in, errors.New("task_id is required")
	}
	in.TaskDescription = strings.TrimSpace(in.TaskDescription)
	if in.TaskDescription == "" {
		return in, errors.New("task_description is required")
	}
	in.WorkingContext = strings.TrimSpace(in.WorkingContext)
	in.AgentID = strings.TrimSpace(in.AgentID)
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.MemoryLimit = normalizeContextSectionLimit(in.MemoryLimit, contextDefaultMemoryLimit)
	in.KnowledgeLimit = normalizeContextSectionLimit(in.KnowledgeLimit, contextDefaultKnowledgeLimit)
	in.SeedLimit = normalizeContextSectionLimit(in.SeedLimit, contextDefaultSeedLimit)
	in.MaxChars = normalizeContextMaxChars(in.MaxChars, defaultMaxChars)
	return in, nil
}

func normalizeContextSectionLimit(limit, def int) int {
	switch {
	case limit <= 0:
		return def
	case limit > contextMaxSectionLimit:
		return contextMaxSectionLimit
	default:
		return limit
	}
}

func normalizeContextMaxChars(limit, def int) int {
	if def <= 0 {
		def = contextDefaultMaxChars
	}
	switch {
	case limit <= 0:
		return def
	case limit > contextMaxCharsLimit:
		return contextMaxCharsLimit
	default:
		return limit
	}
}

func evaluateSeed(s seed.Seed, lowerMatchText string, units []string) (seedCandidate, bool) {
	terms := applicabilityTerms(s.Applicability)
	var fit float64
	var rationale string
	if len(terms) == 0 {
		fit = 0.5
		rationale = "no applicability constraint"
	} else {
		matched := 0
		for _, term := range terms {
			if strings.Contains(lowerMatchText, term) {
				matched++
			}
		}
		if matched == 0 {
			return seedCandidate{}, false
		}
		fit = 0.5 + 0.5*float64(matched)/float64(len(terms))
		rationale = fmt.Sprintf("applicability matched %d/%d terms", matched, len(terms))
	}
	seedText := strings.ToLower(strings.Join([]string{
		s.Name, s.Description, s.Disposition, s.Applicability, s.ExpectedEffect,
	}, "\n"))
	covered := 0
	for _, u := range units {
		if strings.Contains(seedText, u) {
			covered++
		}
	}
	overlap := 0.0
	if len(units) > 0 {
		overlap = float64(covered) / float64(len(units))
	}
	relevance := round4(clamp01(0.6*fit + 0.4*overlap))
	weight := 0.4*s.Strength + 0.3*s.Confidence + 0.3*s.Maturity
	act := round4(clamp01(relevance * weight))
	if act <= 0 {
		return seedCandidate{}, false
	}
	rationale = fmt.Sprintf("%s; text overlap %.2f; seed scores strength=%.2f confidence=%.2f maturity=%.2f",
		rationale, overlap, s.Strength, s.Confidence, s.Maturity)
	return seedCandidate{seed: s, relevance: relevance, activation: act, rationale: rationale}, true
}

// applicabilityTerms splits a Seed applicability expression on whitespace,
// punctuation and symbols into lowercase deduplicated terms.
func applicabilityTerms(text string) []string {
	text = strings.ToLower(text)
	var terms []string
	seen := make(map[string]struct{})
	var current []rune
	flush := func() {
		if len(current) == 0 {
			return
		}
		term := string(current)
		current = current[:0]
		if _, ok := seen[term]; ok {
			return
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
	}
	for _, r := range text {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			flush()
			continue
		}
		current = append(current, r)
	}
	flush()
	return terms
}

func filterMinRelevance(hits []MemoryHit, min float64) []MemoryHit {
	out := hits[:0]
	for _, h := range hits {
		if h.Relevance >= min {
			out = append(out, h)
		}
	}
	return out
}

func filterMinRelevanceKnowledge(hits []KnowledgeHit, min float64) []KnowledgeHit {
	out := hits[:0]
	for _, h := range hits {
		if h.Relevance >= min {
			out = append(out, h)
		}
	}
	return out
}

func memoryReference(m memory.Memory, relevance float64) cogcontext.MemoryReference {
	return cogcontext.MemoryReference{
		MemoryID:            m.ID,
		MemoryType:          string(m.Type),
		Summary:             m.Summary,
		Content:             m.Content,
		Tags:                copyStrings(m.Tags),
		Relevance:           relevance,
		SourceExperienceIDs: copyStrings(m.SourceExperienceIDs),
		SourceEventIDs:      copyStrings(m.SourceEventIDs),
	}
}

func knowledgeReference(k knowledge.Knowledge, relevance float64) cogcontext.KnowledgeReference {
	return cogcontext.KnowledgeReference{
		KnowledgeID:     k.ID,
		Title:           k.Title,
		Claim:           k.Claim,
		Confidence:      k.Confidence,
		Status:          string(k.Status),
		Relevance:       relevance,
		EvidenceRefs:    copyStrings(k.EvidenceRefs),
		SourceMemoryIDs: copyStrings(k.SourceMemoryIDs),
	}
}

func seedReference(cand seedCandidate, activationID string) cogcontext.SeedActivation {
	return cogcontext.SeedActivation{
		SeedID:              cand.seed.ID,
		Name:                cand.seed.Name,
		Disposition:         cand.seed.Disposition,
		Relevance:           cand.relevance,
		Activation:          cand.activation,
		Rationale:           cand.rationale,
		ActivationID:        activationID,
		SourceExperienceIDs: copyStrings(cand.seed.SourceExperienceIDs),
		SourceKnowledgeIDs:  copyStrings(cand.seed.SourceKnowledgeIDs),
	}
}

func copyStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	return append([]string(nil), in...)
}
