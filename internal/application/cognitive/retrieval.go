package cognitive

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
)

const (
	searchDefaultLimit  = 10
	searchMaxLimit      = 100
	contextMinRelevance = 0.25
)

// MemorySearchFilter narrows Memory retrieval. At least one of Query, IDs or
// Tags is required. Statuses defaults to active only.
type MemorySearchFilter struct {
	Query    string
	IDs      []string
	Tags     []string
	Statuses []memory.Status
	Metadata map[string]string
	Limit    int
}

// MemoryHit is a ranked Memory search result.
type MemoryHit struct {
	Memory    memory.Memory `json:"memory"`
	Relevance float64       `json:"relevance"`
}

// KnowledgeSearchFilter narrows Knowledge retrieval. At least one of Query or
// IDs is required. Statuses defaults to supported and validated.
type KnowledgeSearchFilter struct {
	Query    string
	IDs      []string
	Statuses []knowledge.Status
	Metadata map[string]string
	Limit    int
}

// KnowledgeHit is a ranked Knowledge search result.
type KnowledgeHit struct {
	Knowledge knowledge.Knowledge `json:"knowledge"`
	Relevance float64             `json:"relevance"`
}

// SearchMemories retrieves Memories matching the filter. Query units must all
// match (AND); proximity is reflected by relevance, not by relaxation of the
// match. Every returned hit includes its provenance.
func (s *Service) SearchMemories(ctx context.Context, filter MemorySearchFilter) ([]MemoryHit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := normalizeSearchLimit(filter.Limit)
	ids, err := normalizeRefFilter(filter.IDs, "ids")
	if err != nil {
		return nil, err
	}
	tags, err := normalizeRefFilter(filter.Tags, "tags")
	if err != nil {
		return nil, err
	}
	metadata, err := normalizeMetadataFilter(filter.Metadata)
	if err != nil {
		return nil, err
	}
	statuses, err := memoryStatusFilter(filter.Statuses)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(filter.Query)
	units := queryUnits(query)
	if query != "" && len(units) == 0 {
		return nil, errors.New("memory search query has no searchable terms")
	}
	if len(units) == 0 && len(ids) == 0 && len(tags) == 0 {
		return nil, errors.New("memory search requires a query, id or tag")
	}

	hits, err := s.memoryHits(ctx, query, units, true, statuses, ids)
	if err != nil {
		return nil, err
	}
	filtered := make([]MemoryHit, 0, len(hits))
	for _, hit := range hits {
		if !containsAllStrings(hit.Memory.Tags, tags) {
			continue
		}
		if !matchesAllMetadata(hit.Memory.Metadata, metadata) {
			continue
		}
		filtered = append(filtered, hit)
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

// SearchKnowledge retrieves Knowledge items matching the filter. Query units
// must all match (AND). Every returned hit includes its provenance.
func (s *Service) SearchKnowledge(ctx context.Context, filter KnowledgeSearchFilter) ([]KnowledgeHit, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	limit := normalizeSearchLimit(filter.Limit)
	ids, err := normalizeRefFilter(filter.IDs, "ids")
	if err != nil {
		return nil, err
	}
	metadata, err := normalizeMetadataFilter(filter.Metadata)
	if err != nil {
		return nil, err
	}
	statuses, err := knowledgeStatusFilter(filter.Statuses, s.requireKnowledgeReview)
	if err != nil {
		return nil, err
	}
	query := strings.TrimSpace(filter.Query)
	units := queryUnits(query)
	if query != "" && len(units) == 0 {
		return nil, errors.New("knowledge search query has no searchable terms")
	}
	if len(units) == 0 && len(ids) == 0 {
		return nil, errors.New("knowledge search requires a query or id")
	}

	hits, err := s.knowledgeHits(ctx, query, units, true, statuses, ids)
	if err != nil {
		return nil, err
	}
	filtered := make([]KnowledgeHit, 0, len(hits))
	for _, hit := range hits {
		if !matchesAllMetadata(hit.Knowledge.Metadata, metadata) {
			continue
		}
		filtered = append(filtered, hit)
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, nil
}

// queryUnits splits text into deterministic matching units: lowercase
// letter/digit runs, plus overlapping 2-rune bigrams for Han runs (a single
// Han rune emits itself). Whitespace, punctuation and symbols separate runs.
func queryUnits(text string) []string {
	text = strings.ToLower(text)
	var units []string
	seen := make(map[string]struct{})
	add := func(u string) {
		if u == "" {
			return
		}
		if _, ok := seen[u]; ok {
			return
		}
		seen[u] = struct{}{}
		units = append(units, u)
	}
	var han, word []rune
	flushWord := func() {
		if len(word) > 0 {
			add(string(word))
			word = word[:0]
		}
	}
	flushHan := func() {
		if len(han) == 0 {
			return
		}
		if len(han) == 1 {
			add(string(han))
		} else {
			for i := 0; i+1 < len(han); i++ {
				add(string(han[i : i+2]))
			}
		}
		han = han[:0]
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushHan()
			word = append(word, r)
		default:
			flushWord()
			flushHan()
		}
	}
	flushWord()
	flushHan()
	return units
}

func (s *Service) memoryHits(ctx context.Context, query string, units []string, matchAll bool, statuses, ids []string) ([]MemoryHit, error) {
	candidates, err := s.store.FindMemories(ctx, MemoryRetrieval{
		Units:    units,
		MatchAll: matchAll,
		IDs:      ids,
		Statuses: statuses,
	})
	if err != nil {
		return nil, err
	}
	idSet := stringSet(ids)
	hits := make([]MemoryHit, 0, len(candidates))
	for _, m := range candidates {
		hits = append(hits, MemoryHit{Memory: m, Relevance: memoryRelevance(m, query, units, idSet)})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.Relevance != b.Relevance {
			return a.Relevance > b.Relevance
		}
		if !a.Memory.CreatedAt.Equal(b.Memory.CreatedAt) {
			return a.Memory.CreatedAt.After(b.Memory.CreatedAt)
		}
		return a.Memory.ID < b.Memory.ID
	})
	return hits, nil
}

func (s *Service) knowledgeHits(ctx context.Context, query string, units []string, matchAll bool, statuses, ids []string) ([]KnowledgeHit, error) {
	candidates, err := s.store.FindKnowledge(ctx, KnowledgeRetrieval{
		Units:    units,
		MatchAll: matchAll,
		IDs:      ids,
		Statuses: statuses,
	})
	if err != nil {
		return nil, err
	}
	idSet := stringSet(ids)
	hits := make([]KnowledgeHit, 0, len(candidates))
	for _, k := range candidates {
		hits = append(hits, KnowledgeHit{Knowledge: k, Relevance: knowledgeRelevance(k, query, units, idSet)})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.Relevance != b.Relevance {
			return a.Relevance > b.Relevance
		}
		if !a.Knowledge.CreatedAt.Equal(b.Knowledge.CreatedAt) {
			return a.Knowledge.CreatedAt.After(b.Knowledge.CreatedAt)
		}
		return a.Knowledge.ID < b.Knowledge.ID
	})
	return hits, nil
}

func memoryRelevance(m memory.Memory, query string, units []string, ids map[string]struct{}) float64 {
	if _, ok := ids[m.ID]; ok {
		return 1.0
	}
	if len(units) == 0 {
		return 0.8
	}
	searchable := strings.ToLower(strings.Join([]string{m.Content, m.Summary, strings.Join(m.Tags, " ")}, "\n"))
	matched := 0
	for _, u := range units {
		if strings.Contains(searchable, u) {
			matched++
		}
	}
	score := 0.8 * float64(matched) / float64(len(units))
	lowerQuery := strings.ToLower(query)
	if lowerQuery != "" &&
		(strings.Contains(strings.ToLower(m.Content), lowerQuery) || strings.Contains(strings.ToLower(m.Summary), lowerQuery)) {
		score += 0.2
	}
	return round4(clamp01(score))
}

func knowledgeRelevance(k knowledge.Knowledge, query string, units []string, ids map[string]struct{}) float64 {
	if _, ok := ids[k.ID]; ok {
		return 1.0
	}
	fields := []string{k.Title, k.Claim, k.Explanation, k.Context, k.Limitations}
	searchable := strings.ToLower(strings.Join(fields, "\n"))
	matched := 0
	for _, u := range units {
		if strings.Contains(searchable, u) {
			matched++
		}
	}
	score := 0.8 * float64(matched) / float64(len(units))
	lowerQuery := strings.ToLower(query)
	if lowerQuery != "" {
		for _, f := range fields {
			if strings.Contains(strings.ToLower(f), lowerQuery) {
				score += 0.2
				break
			}
		}
	}
	return round4(clamp01(score))
}

func normalizeSearchLimit(limit int) int {
	switch {
	case limit <= 0:
		return searchDefaultLimit
	case limit > searchMaxLimit:
		return searchMaxLimit
	default:
		return limit
	}
}

func normalizeRefFilter(values []string, name string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			return nil, fmt.Errorf("%s must not contain empty values", name)
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out, nil
}

func normalizeMetadataFilter(in map[string]string) (map[string]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, errors.New("metadata filter keys must not be empty")
		}
		out[k] = v
	}
	return out, nil
}

func memoryStatusFilter(in []memory.Status) ([]string, error) {
	if len(in) == 0 {
		return []string{string(memory.StatusActive)}, nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := memory.Status(strings.TrimSpace(string(raw)))
		if !s.Valid() {
			return nil, fmt.Errorf("unsupported memory status %q (supported: active, superseded, archived)", raw)
		}
		if _, ok := seen[string(s)]; ok {
			continue
		}
		seen[string(s)] = struct{}{}
		out = append(out, string(s))
	}
	return out, nil
}

func knowledgeStatusFilter(in []knowledge.Status, requireReview bool) ([]string, error) {
	if len(in) == 0 {
		if requireReview {
			return []string{string(knowledge.StatusValidated)}, nil
		}
		return []string{string(knowledge.StatusSupported), string(knowledge.StatusValidated)}, nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := knowledge.Status(strings.TrimSpace(string(raw)))
		if !s.Valid() {
			return nil, fmt.Errorf("unsupported knowledge status %q (supported: candidate, supported, validated, rejected, deprecated)", raw)
		}
		if _, ok := seen[string(s)]; ok {
			continue
		}
		seen[string(s)] = struct{}{}
		out = append(out, string(s))
	}
	return out, nil
}

func stringSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(values))
	for _, v := range values {
		set[v] = struct{}{}
	}
	return set
}

func containsAllStrings(have, want []string) bool {
	if len(want) == 0 {
		return true
	}
	haveSet := stringSet(have)
	for _, w := range want {
		if _, ok := haveSet[w]; !ok {
			return false
		}
	}
	return true
}

func matchesAllMetadata(have, want map[string]string) bool {
	for k, v := range want {
		got, ok := have[k]
		if !ok || got != v {
			return false
		}
	}
	return true
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
