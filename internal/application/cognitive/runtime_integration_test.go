package cognitive_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/activation"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/google/uuid"
)

const testTSLayout = "2006-01-02T15:04:05.000000000Z"

type runtimeFixture struct {
	t      *testing.T
	env    *testEnv
	seeded seededTask
	base   time.Time
	expID  string
}

func newRuntimeFixture(t *testing.T) *runtimeFixture {
	t.Helper()
	env := newTestEnv(t)
	seeded := env.seedTask()
	f := &runtimeFixture{
		t:      t,
		env:    env,
		seeded: seeded,
		base:   time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC),
		expID:  "exp-1",
	}
	f.exec(`INSERT INTO experiences (id, task_id, summary, situation, actions, outcome, lessons, evidence_refs, confidence, created_at, updated_at, metadata)
		VALUES (?, ?, 'exp summary', '', '[]', '', '[]', '[]', 0.8, ?, ?, '{}')`,
		f.expID, seeded.taskID, f.ts(f.base), f.ts(f.base))
	f.exec(`INSERT INTO experience_source_events (experience_id, event_id, position) VALUES (?, ?, 0)`,
		f.expID, seeded.eventIDs[0])
	return f
}

func (f *runtimeFixture) ts(t time.Time) string { return t.UTC().Format(testTSLayout) }

func (f *runtimeFixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.env.db.Exec(query, args...); err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func stringSliceJSON(t *testing.T, in []string) string {
	t.Helper()
	if len(in) == 0 {
		return "[]"
	}
	return jsonString(t, in)
}

func metadataJSON(t *testing.T, in map[string]string) string {
	t.Helper()
	if len(in) == 0 {
		return "{}"
	}
	return jsonString(t, in)
}

type memoryFixture struct {
	ID                  string
	Type                string
	Content             string
	Summary             string
	Tags                []string
	Status              string
	Metadata            map[string]string
	CreatedAt           time.Time
	SourceExperienceIDs []string
	SourceEventIDs      []string
}

func (f *runtimeFixture) addMemory(in memoryFixture) {
	f.t.Helper()
	if in.Type == "" {
		in.Type = "episodic"
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = f.base
	}
	if len(in.SourceExperienceIDs) == 0 {
		in.SourceExperienceIDs = []string{f.expID}
	}
	ts := f.ts(in.CreatedAt)
	f.exec(`INSERT INTO memories (id, memory_type, content, summary, tags, status, created_at, updated_at, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.Type, in.Content, in.Summary, stringSliceJSON(f.t, in.Tags), in.Status, ts, ts, metadataJSON(f.t, in.Metadata))
	for i, expID := range in.SourceExperienceIDs {
		f.exec(`INSERT INTO memory_source_experiences (memory_id, experience_id, position) VALUES (?, ?, ?)`, in.ID, expID, i)
	}
	for i, eventID := range in.SourceEventIDs {
		f.exec(`INSERT INTO memory_source_events (memory_id, event_id, position) VALUES (?, ?, ?)`, in.ID, eventID, i)
	}
}

type knowledgeFixture struct {
	ID              string
	Title           string
	Claim           string
	Explanation     string
	Context         string
	EvidenceRefs    []string
	SourceMemoryIDs []string
	Confidence      float64
	Limitations     string
	Status          string
	Metadata        map[string]string
	CreatedAt       time.Time
}

func (f *runtimeFixture) addKnowledge(in knowledgeFixture) {
	f.t.Helper()
	if in.Status == "" {
		in.Status = "candidate"
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = f.base
	}
	if len(in.EvidenceRefs) == 0 {
		in.EvidenceRefs = []string{"event:" + f.seeded.eventIDs[0]}
	}
	ts := f.ts(in.CreatedAt)
	f.exec(`INSERT INTO knowledge (id, title, claim, explanation, context, evidence_refs, confidence, limitations, status, created_at, updated_at, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.ID, in.Title, in.Claim, in.Explanation, in.Context, stringSliceJSON(f.t, in.EvidenceRefs), in.Confidence,
		in.Limitations, in.Status, ts, ts, metadataJSON(f.t, in.Metadata))
	for i, memoryID := range in.SourceMemoryIDs {
		f.exec(`INSERT INTO knowledge_source_memories (knowledge_id, memory_id, position) VALUES (?, ?, ?)`, in.ID, memoryID, i)
	}
}

type seedFixture struct {
	ID                  string
	Name                string
	Description         string
	Disposition         string
	Applicability       string
	ExpectedEffect      string
	OriginType          string
	Strength            float64
	Confidence          float64
	Maturity            float64
	Status              string
	Metadata            map[string]string
	CreatedAt           time.Time
	SourceExperienceIDs []string
	SourceKnowledgeIDs  []string
}

func (f *runtimeFixture) addSeed(in seedFixture) {
	f.t.Helper()
	if in.OriginType == "" {
		in.OriginType = "experience"
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = f.base
	}
	if len(in.SourceExperienceIDs) == 0 && len(in.SourceKnowledgeIDs) == 0 {
		in.SourceExperienceIDs = []string{f.expID}
	}
	ts := f.ts(in.CreatedAt)
	f.exec(`INSERT INTO seeds (id, name, description, disposition, applicability, expected_effect, origin_type, strength, confidence, maturity, status, lineage, created_at, updated_at, metadata)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?, ?)`,
		in.ID, in.Name, in.Description, in.Disposition, in.Applicability, in.ExpectedEffect, in.OriginType,
		in.Strength, in.Confidence, in.Maturity, in.Status, ts, ts, metadataJSON(f.t, in.Metadata))
	for i, expID := range in.SourceExperienceIDs {
		f.exec(`INSERT INTO seed_source_experiences (seed_id, experience_id, position) VALUES (?, ?, ?)`, in.ID, expID, i)
	}
	for i, knID := range in.SourceKnowledgeIDs {
		f.exec(`INSERT INTO seed_source_knowledge (seed_id, knowledge_id, position) VALUES (?, ?, ?)`, in.ID, knID, i)
	}
}

func closeEnough(a, b float64) bool {
	d := a - b
	return d > -0.00005 && d < 0.00005
}

func TestSearchMemoriesRankingFiltersAndProvenance(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	f.addMemory(memoryFixture{ID: "mem-parser-old", Content: "Parser failed on unescaped quotes in JSON payload", Summary: "Quote bug", Tags: []string{"parser", "json"}, Metadata: map[string]string{"source": "task-a"}, CreatedAt: f.base, SourceEventIDs: []string{f.seeded.eventIDs[1]}})
	f.addMemory(memoryFixture{ID: "mem-parser-new", Content: "Parser failure caused by escaped quote handling", Summary: "Quote bug new", Tags: []string{"parser", "bug"}, Metadata: map[string]string{"source": "task-b"}, CreatedAt: f.base.Add(2 * time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-parser-only", Content: "Parser notes", Summary: "no followup", Metadata: map[string]string{"source": "task-d"}, CreatedAt: f.base.Add(4 * time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-chinese", Content: "数据库迁移失败时应先备份再恢复", Summary: "迁移与备份", Tags: []string{"数据库"}, Metadata: map[string]string{"source": "task-c"}, CreatedAt: f.base.Add(time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-archived", Content: "Parser archived notes", Summary: "old parser", Tags: []string{"parser"}, Status: "archived", CreatedAt: f.base.Add(3 * time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-superseded", Content: "Parser superseded", Summary: "old parser", Status: "superseded", CreatedAt: f.base.Add(5 * time.Hour)})

	ids := func(hits []cognitive.MemoryHit) []string {
		out := make([]string, 0, len(hits))
		for _, h := range hits {
			out = append(out, h.Memory.ID)
		}
		return out
	}

	// Default active only; equal relevance breaks ties by created_at DESC.
	hits, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser"})
	if err != nil {
		t.Fatalf("search parser: %v", err)
	}
	if got := ids(hits); len(got) != 3 || got[0] != "mem-parser-only" || got[1] != "mem-parser-new" || got[2] != "mem-parser-old" {
		t.Fatalf("search parser ids = %v", got)
	}
	for _, h := range hits {
		if !closeEnough(h.Relevance, 1.0) {
			t.Errorf("%s relevance = %v, want 1.0", h.Memory.ID, h.Relevance)
		}
	}
	old := hits[2].Memory
	if len(old.SourceExperienceIDs) != 1 || old.SourceExperienceIDs[0] != "exp-1" ||
		len(old.SourceEventIDs) != 1 || old.SourceEventIDs[0] != f.seeded.eventIDs[1] {
		t.Errorf("provenance not loaded: %+v", old)
	}

	// Two units must both match (AND): mem-parser-only lacks "bug".
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser bug"})
	if err != nil {
		t.Fatalf("search parser bug: %v", err)
	}
	if got := ids(hits); len(got) != 2 || got[0] != "mem-parser-new" || got[1] != "mem-parser-old" {
		t.Fatalf("search parser bug ids = %v", got)
	}
	for _, h := range hits {
		if !closeEnough(h.Relevance, 0.8) {
			t.Errorf("%s relevance = %v, want 0.8", h.Memory.ID, h.Relevance)
		}
	}

	// Chinese 2-rune units use LIKE; phrase bonus applies when present.
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "数据库 迁移"})
	if err != nil {
		t.Fatalf("search chinese spaced: %v", err)
	}
	if got := ids(hits); len(got) != 1 || got[0] != "mem-chinese" || !closeEnough(hits[0].Relevance, 0.8) {
		t.Errorf("chinese spaced hits = %v relevance %v", got, hits[0].Relevance)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "数据库迁移"})
	if err != nil {
		t.Fatalf("search chinese phrase: %v", err)
	}
	if got := ids(hits); len(got) != 1 || got[0] != "mem-chinese" || !closeEnough(hits[0].Relevance, 1.0) {
		t.Errorf("chinese phrase hits = %v relevance %v", got, hits[0].Relevance)
	}

	// Tag-only retrieval: all requested tags must match, base relevance 0.8.
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Tags: []string{"parser"}})
	if err != nil {
		t.Fatalf("tag search: %v", err)
	}
	if got := ids(hits); len(got) != 2 || got[0] != "mem-parser-new" || got[1] != "mem-parser-old" || !closeEnough(hits[0].Relevance, 0.8) {
		t.Errorf("tag search = %v", got)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Tags: []string{"parser", "json"}})
	if err != nil {
		t.Fatalf("tag AND search: %v", err)
	}
	if got := ids(hits); len(got) != 1 || got[0] != "mem-parser-old" || !closeEnough(hits[0].Relevance, 0.8) {
		t.Errorf("tag AND search = %v", got)
	}

	// Exact ID lookup has relevance 1.0 and honors explicit statuses.
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{IDs: []string{"mem-parser-old"}})
	if err != nil || len(hits) != 1 || hits[0].Memory.ID != "mem-parser-old" || !closeEnough(hits[0].Relevance, 1.0) {
		t.Errorf("exact id search = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{IDs: []string{"mem-archived"}, Statuses: []memory.Status{memory.StatusArchived}})
	if err != nil || len(hits) != 1 || hits[0].Memory.ID != "mem-archived" || !closeEnough(hits[0].Relevance, 1.0) {
		t.Errorf("archived exact id search = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{IDs: []string{"mem-archived"}})
	if err != nil || len(hits) != 0 {
		t.Errorf("default status should exclude archived exact id: %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", IDs: []string{"mem-parser-new", "mem-parser-old"}})
	if err != nil {
		t.Fatalf("ids+query search: %v", err)
	}
	if got := ids(hits); len(got) != 2 || got[0] != "mem-parser-new" || got[1] != "mem-parser-old" ||
		!closeEnough(hits[0].Relevance, 1.0) || !closeEnough(hits[1].Relevance, 1.0) {
		t.Errorf("ids+query search = %v", got)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Statuses: []memory.Status{memory.StatusArchived}})
	if err != nil || len(hits) != 1 || hits[0].Memory.ID != "mem-archived" {
		t.Errorf("archived status search = %+v, err = %v", hits, err)
	}

	// Metadata filter is exact and conjunctive.
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Metadata: map[string]string{"source": "task-a"}})
	if err != nil || len(hits) != 1 || hits[0].Memory.ID != "mem-parser-old" {
		t.Errorf("metadata filter search = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Metadata: map[string]string{"source": "missing"}})
	if err != nil || len(hits) != 0 {
		t.Errorf("metadata mismatch search = %+v, err = %v", hits, err)
	}

	// Limit applies after ranking.
	hits, err = f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Limit: 1})
	if err != nil || len(hits) != 1 || hits[0].Memory.ID != "mem-parser-only" {
		t.Errorf("limit search = %+v, err = %v", hits, err)
	}

	// Validation errors.
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{}); err == nil || !strings.Contains(err.Error(), "requires a query, id or tag") {
		t.Errorf("empty filter error = %v", err)
	}
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "!!!"}); err == nil || !strings.Contains(err.Error(), "no searchable terms") {
		t.Errorf("punctuation query error = %v", err)
	}
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Statuses: []memory.Status{"bogus"}}); err == nil || !strings.Contains(err.Error(), "unsupported memory status") {
		t.Errorf("invalid status error = %v", err)
	}
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", IDs: []string{" "}}); err == nil || !strings.Contains(err.Error(), "ids must not contain empty values") {
		t.Errorf("empty id error = %v", err)
	}
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Tags: []string{""}}); err == nil || !strings.Contains(err.Error(), "tags must not contain empty values") {
		t.Errorf("empty tag error = %v", err)
	}
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser", Metadata: map[string]string{"": "x"}}); err == nil || !strings.Contains(err.Error(), "metadata filter keys must not be empty") {
		t.Errorf("empty metadata key error = %v", err)
	}

	if n := f.env.count("seed_activations"); n != 0 {
		t.Errorf("memory search recorded %d activations, want 0", n)
	}
}

func TestSearchKnowledgeRankingFiltersAndProvenance(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	f.addMemory(memoryFixture{ID: "mem-src", Content: "Parser failures came from unescaped quotes", Summary: "Parser bug", Tags: []string{"parser"}})
	f.addKnowledge(knowledgeFixture{ID: "kn-supported", Title: "Escape quotes before parsing", Claim: "Parser tests fail when escaped quotes are not handled.", Explanation: "Observed in a parser task", Context: "Go parser", EvidenceRefs: []string{"event:evt-1"}, SourceMemoryIDs: []string{"mem-src"}, Confidence: 0.7, Limitations: "Single observation", Status: "supported", Metadata: map[string]string{"domain": "parser"}, CreatedAt: f.base})
	f.addKnowledge(knowledgeFixture{ID: "kn-validated", Title: "Quote escaping validated", Claim: "Escaping quotes passes parser tests", Explanation: "Validated twice", Context: "JSON parser", EvidenceRefs: []string{"event:evt-2"}, SourceMemoryIDs: []string{"mem-src"}, Confidence: 0.9, Status: "validated", Metadata: map[string]string{"domain": "parser"}, CreatedAt: f.base.Add(2 * time.Hour)})
	f.addKnowledge(knowledgeFixture{ID: "kn-candidate", Title: "Parser candidate", Claim: "Candidate parser claim", EvidenceRefs: []string{"event:evt-3"}, Confidence: 0.5, Status: "candidate", CreatedAt: f.base.Add(time.Hour)})
	f.addKnowledge(knowledgeFixture{ID: "kn-rejected", Title: "Parser rejected", Claim: "Rejected parser claim", EvidenceRefs: []string{"event:evt-4"}, Confidence: 0.4, Status: "rejected", CreatedAt: f.base.Add(3 * time.Hour)})

	ids := func(hits []cognitive.KnowledgeHit) []string {
		out := make([]string, 0, len(hits))
		for _, h := range hits {
			out = append(out, h.Knowledge.ID)
		}
		return out
	}

	hits, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser"})
	if err != nil {
		t.Fatalf("knowledge search parser: %v", err)
	}
	if got := ids(hits); len(got) != 2 || got[0] != "kn-validated" || got[1] != "kn-supported" {
		t.Fatalf("knowledge parser hits = %v", got)
	}
	for _, h := range hits {
		if !closeEnough(h.Relevance, 1.0) {
			t.Errorf("%s relevance = %v, want 1.0", h.Knowledge.ID, h.Relevance)
		}
	}
	if got := hits[1].Knowledge.SourceMemoryIDs; len(got) != 1 || got[0] != "mem-src" {
		t.Errorf("knowledge provenance = %v", got)
	}
	if got := hits[1].Knowledge.EvidenceRefs; len(got) != 1 || got[0] != "event:evt-1" {
		t.Errorf("knowledge evidence = %v", got)
	}

	// AND semantics: kn-validated does not contain "escaped".
	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser escaped"})
	if err != nil {
		t.Fatalf("knowledge AND search: %v", err)
	}
	if got := ids(hits); len(got) != 1 || got[0] != "kn-supported" || !closeEnough(hits[0].Relevance, 0.8) {
		t.Errorf("knowledge AND hits = %v, relevance = %v", got, hits[0].Relevance)
	}

	// Explicit status retrieves candidate; default excludes it.
	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser", Statuses: []knowledge.Status{knowledge.StatusCandidate}})
	if err != nil || len(hits) != 1 || hits[0].Knowledge.ID != "kn-candidate" || !closeEnough(hits[0].Relevance, 1.0) {
		t.Errorf("candidate search = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{IDs: []string{"kn-rejected"}, Statuses: []knowledge.Status{knowledge.StatusRejected}})
	if err != nil || len(hits) != 1 || hits[0].Knowledge.ID != "kn-rejected" || !closeEnough(hits[0].Relevance, 1.0) {
		t.Errorf("rejected exact id search = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{IDs: []string{"kn-rejected"}})
	if err != nil || len(hits) != 0 {
		t.Errorf("default status should exclude rejected exact id: %+v, err = %v", hits, err)
	}

	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser", Metadata: map[string]string{"domain": "parser"}})
	if err != nil || len(hits) != 2 {
		t.Errorf("knowledge metadata filter = %+v, err = %v", hits, err)
	}
	hits, err = f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser", Limit: 1})
	if err != nil || len(hits) != 1 || hits[0].Knowledge.ID != "kn-validated" {
		t.Errorf("knowledge limit = %+v, err = %v", hits, err)
	}

	if _, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{}); err == nil || !strings.Contains(err.Error(), "requires a query or id") {
		t.Errorf("empty knowledge filter error = %v", err)
	}
	if _, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "!!!"}); err == nil || !strings.Contains(err.Error(), "no searchable terms") {
		t.Errorf("knowledge punctuation query error = %v", err)
	}
	if _, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser", Statuses: []knowledge.Status{"bogus"}}); err == nil || !strings.Contains(err.Error(), "unsupported knowledge status") {
		t.Errorf("invalid knowledge status error = %v", err)
	}
	if n := f.env.count("seed_activations"); n != 0 {
		t.Errorf("knowledge search recorded %d activations, want 0", n)
	}
}

func TestBuildContextProjectsAndRecordsActivations(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()

	// Memories: two relevant hits above threshold, one below, one archived.
	f.addMemory(memoryFixture{ID: "mem-relevant-1", Content: "Parser failures came from unescaped quotes in JSON payload", Summary: "Quote escaping bug", Tags: []string{"parser", "json"}, CreatedAt: f.base, SourceEventIDs: []string{f.seeded.eventIDs[1]}})
	f.addMemory(memoryFixture{ID: "mem-relevant-2", Content: "Fix JSON handling", Summary: "JSON parser", Tags: []string{"json"}, CreatedAt: f.base.Add(time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-weak", Content: "Indexing notes", Summary: "Misc", CreatedAt: f.base.Add(2 * time.Hour)})
	f.addMemory(memoryFixture{ID: "mem-archived", Content: "Fix parser bug in JSON handling", Summary: "parser", Status: "archived", CreatedAt: f.base.Add(3 * time.Hour)})

	// Knowledge: supported + validated included, candidate excluded.
	f.addKnowledge(knowledgeFixture{ID: "kn-supported", Title: "Escape quotes", Claim: "Escaping quotes avoids parser bugs in JSON handling", EvidenceRefs: []string{"event:evt-1"}, SourceMemoryIDs: []string{"mem-relevant-1"}, Confidence: 0.6, Status: "supported", CreatedAt: f.base})
	f.addKnowledge(knowledgeFixture{ID: "kn-validated", Title: "Escape quotes before parsing", Claim: "Parser tests pass when quotes are escaped", Explanation: "Validated in JSON parser task", Context: "JSON parser", EvidenceRefs: []string{"event:evt-2"}, SourceMemoryIDs: []string{"mem-relevant-2"}, Confidence: 0.9, Status: "validated", CreatedAt: f.base.Add(2 * time.Hour)})
	f.addKnowledge(knowledgeFixture{ID: "kn-candidate", Title: "Parser candidate", Claim: "Parser candidate claim", EvidenceRefs: []string{"event:evt-3"}, Confidence: 0.5, Status: "candidate", CreatedAt: f.base.Add(time.Hour)})

	// Seeds: one applicable active seed, one broadly applicable active seed,
	// one non-applicable active seed, one candidate and one zero-score seed.
	f.addSeed(seedFixture{ID: "seed-active-parser", Name: "Verify parser edge cases", Description: "Inspect boundary inputs before implementing parser fixes", Disposition: "Test parser edge cases before coding", Applicability: "parser, JSON", ExpectedEffect: "Fewer parser bugs", Strength: 0.8, Confidence: 0.6, Maturity: 0.4, CreatedAt: f.base})
	f.addSeed(seedFixture{ID: "seed-active-general", Name: "Plan first", Description: "Decide approach", Disposition: "Prepare early", Applicability: "", Strength: 0.5, Confidence: 0.5, Maturity: 0.5, CreatedAt: f.base.Add(time.Hour)})
	f.addSeed(seedFixture{ID: "seed-active-other", Name: "Backup before migration", Description: "Snapshot database", Disposition: "Always back up", Applicability: "database migration", Strength: 1, Confidence: 1, Maturity: 1, CreatedAt: f.base.Add(2 * time.Hour)})
	f.addSeed(seedFixture{ID: "seed-candidate", Name: "Candidate parser seed", Description: "parser", Disposition: "parser", Applicability: "parser", Strength: 1, Confidence: 1, Maturity: 1, Status: "candidate", CreatedAt: f.base.Add(3 * time.Hour)})
	f.addSeed(seedFixture{ID: "seed-zero", Name: "Zero weight", Description: "Nothing", Disposition: "Nothing", Applicability: "", Strength: 0, Confidence: 0, Maturity: 0, CreatedAt: f.base.Add(4 * time.Hour)})

	req := cognitive.ContextRequest{
		TaskID:          "task-new",
		TaskDescription: "Fix parser bug in JSON handling",
		WorkingContext:  "runner",
		AgentID:         "agent-1",
		SessionID:       "session-1",
	}
	out, err := f.env.svc.BuildContext(ctx, req)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if err := out.Validate(); err != nil {
		t.Errorf("projection invalid: %v", err)
	}
	if out.TaskID != "task-new" || out.AgentID != "agent-1" || out.SessionID != "session-1" {
		t.Errorf("context header = %+v", out)
	}
	if len(out.Constraints) != 0 {
		t.Errorf("constraints = %v, want empty", out.Constraints)
	}

	// Memories: relevance >= 0.25 with exact rule scores; ordered by relevance.
	if len(out.Memories) != 2 {
		t.Fatalf("memories = %+v", out.Memories)
	}
	if out.Memories[0].MemoryID != "mem-relevant-2" || !closeEnough(out.Memories[0].Relevance, 0.5714) {
		t.Errorf("memories[0] = %+v", out.Memories[0])
	}
	if out.Memories[1].MemoryID != "mem-relevant-1" || !closeEnough(out.Memories[1].Relevance, 0.4571) {
		t.Errorf("memories[1] = %+v", out.Memories[1])
	}
	if got := out.Memories[1].SourceExperienceIDs; len(got) != 1 || got[0] != "exp-1" {
		t.Errorf("memory provenance = %v", got)
	}
	if got := out.Memories[1].SourceEventIDs; len(got) != 1 || got[0] != f.seeded.eventIDs[1] {
		t.Errorf("memory source events = %v", got)
	}

	// Knowledge: supported (0.5714) then validated (0.3429); candidate excluded.
	if len(out.Knowledge) != 2 {
		t.Fatalf("knowledge = %+v", out.Knowledge)
	}
	if out.Knowledge[0].KnowledgeID != "kn-supported" || !closeEnough(out.Knowledge[0].Relevance, 0.5714) || out.Knowledge[0].Status != "supported" {
		t.Errorf("knowledge[0] = %+v", out.Knowledge[0])
	}
	if out.Knowledge[1].KnowledgeID != "kn-validated" || !closeEnough(out.Knowledge[1].Relevance, 0.3429) {
		t.Errorf("knowledge[1] = %+v", out.Knowledge[1])
	}
	if got := out.Knowledge[1].SourceMemoryIDs; len(got) != 1 || got[0] != "mem-relevant-2" {
		t.Errorf("knowledge source memories = %v", got)
	}

	// Seeds: applicability and activation formulas; candidate/zero/non-applicable excluded.
	if len(out.Seeds) != 2 {
		t.Fatalf("seeds = %+v", out.Seeds)
	}
	parserSeed := out.Seeds[0]
	if parserSeed.SeedID != "seed-active-parser" || !closeEnough(parserSeed.Relevance, 0.8857) || !closeEnough(parserSeed.Activation, 0.5491) {
		t.Errorf("seeds[0] = %+v", parserSeed)
	}
	if !strings.Contains(parserSeed.Rationale, "applicability matched 2/2 terms") ||
		!strings.Contains(parserSeed.Rationale, "text overlap 0.71") ||
		!strings.Contains(parserSeed.Rationale, "strength=0.80 confidence=0.60 maturity=0.40") {
		t.Errorf("seed rationale = %q", parserSeed.Rationale)
	}
	if got := parserSeed.SourceExperienceIDs; len(got) != 1 || got[0] != "exp-1" {
		t.Errorf("seed provenance = %v", got)
	}
	generalSeed := out.Seeds[1]
	if generalSeed.SeedID != "seed-active-general" || !closeEnough(generalSeed.Relevance, 0.3) || !closeEnough(generalSeed.Activation, 0.15) {
		t.Errorf("seeds[1] = %+v", generalSeed)
	}
	if !strings.Contains(generalSeed.Rationale, "no applicability constraint") {
		t.Errorf("general seed rationale = %q", generalSeed.Rationale)
	}

	// Uncertainties follow the documented order and content.
	wantUncertainties := []string{
		"seed activation is contextual and does not establish causal contribution",
		"seed seed-active-parser has low maturity (0.40)",
		"knowledge kn-supported is supported, not validated",
	}
	if strings.Join(out.Uncertainties, "|") != strings.Join(wantUncertainties, "|") {
		t.Errorf("uncertainties = %v, want %v", out.Uncertainties, wantUncertainties)
	}

	// Activations recorded independently, linked by activation_id, and Seeds untouched.
	if n := f.env.count("seed_activations"); n != 2 {
		t.Fatalf("seed_activations rows = %d, want 2", n)
	}
	records, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{TaskID: "task-new"})
	if err != nil {
		t.Fatalf("ListActivations: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("activations for task = %+v", records)
	}
	bySeed := make(map[string]activation.Activation, len(records))
	for _, rec := range records {
		bySeed[rec.SeedID] = rec
	}
	rp := bySeed["seed-active-parser"]
	if rp.ID != parserSeed.ActivationID || rp.TaskID != "task-new" || rp.AgentID != "agent-1" || rp.SessionID != "session-1" ||
		!closeEnough(rp.Relevance, 0.8857) || !closeEnough(rp.Activation, 0.5491) ||
		rp.TaskDescription != req.TaskDescription || rp.Context != req.WorkingContext {
		t.Errorf("parser activation = %+v", rp)
	}
	rg := bySeed["seed-active-general"]
	if rg.ID != generalSeed.ActivationID || !closeEnough(rg.Activation, 0.15) {
		t.Errorf("general activation = %+v", rg)
	}

	// Seeds are not activation counters and keep their original status/scores.
	var status string
	var strength, confidence, maturity float64
	if err := f.env.db.QueryRow(`SELECT status, strength, confidence, maturity FROM seeds WHERE id = 'seed-active-parser'`).Scan(&status, &strength, &confidence, &maturity); err != nil {
		t.Fatalf("read seed: %v", err)
	}
	if status != "active" || strength != 0.8 || confidence != 0.6 || maturity != 0.4 {
		t.Errorf("seed row mutated: %s %v %v %v", status, strength, confidence, maturity)
	}

	// Repeated build appends activations without changing Seeds.
	if _, err := f.env.svc.BuildContext(ctx, req); err != nil {
		t.Fatalf("second BuildContext: %v", err)
	}
	if n := f.env.count("seed_activations"); n != 4 {
		t.Errorf("seed_activations rows after repeat = %d, want 4", n)
	}
	if n := f.env.count("seeds"); n != 5 {
		t.Errorf("seeds rows = %d, want 5", n)
	}

	// Search results keep returned slices non-nil for JSON friendliness.
	hits, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "no-such-term"})
	if err != nil || hits == nil || len(hits) != 0 {
		t.Errorf("empty query result = %#v, err = %v", hits, err)
	}
}

func TestBuildContextLimitsAndValidation(t *testing.T) {
	ctx := context.Background()

	// Character budget: the oversized top-ranked memory is skipped and the
	// smaller one is kept; the skipped item is reported as an uncertainty.
	budgetFixture := newRuntimeFixture(t)
	longContent := "parser " + strings.Repeat("x", 80)
	budgetFixture.addMemory(memoryFixture{ID: "mem-big", Content: longContent, CreatedAt: budgetFixture.base.Add(time.Hour)})
	budgetFixture.addMemory(memoryFixture{ID: "mem-small", Content: "parser note", CreatedAt: budgetFixture.base})
	out, err := budgetFixture.env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          "task-budget",
		TaskDescription: "parser",
		MaxChars:        30,
	})
	if err != nil {
		t.Fatalf("budget BuildContext: %v", err)
	}
	if len(out.Memories) != 1 || out.Memories[0].MemoryID != "mem-small" {
		t.Fatalf("budget memories = %+v", out.Memories)
	}
	if len(out.Knowledge) != 0 || len(out.Seeds) != 0 {
		t.Errorf("budget context has unexpected sections: %+v", out)
	}
	if len(out.Uncertainties) != 1 || out.Uncertainties[0] != "context size limit omitted 1 candidate item(s)" {
		t.Errorf("budget uncertainties = %v", out.Uncertainties)
	}
	if n := budgetFixture.env.count("seed_activations"); n != 0 {
		t.Errorf("budget-only context recorded %d activations, want 0", n)
	}

	// Per-section limits, Seed activation ordering and activation recording.
	limitFixture := newRuntimeFixture(t)
	limitFixture.addMemory(memoryFixture{ID: "mem-a", Content: "parser alpha", CreatedAt: limitFixture.base})
	limitFixture.addMemory(memoryFixture{ID: "mem-b", Content: "parser beta", CreatedAt: limitFixture.base.Add(time.Hour)})
	limitFixture.addSeed(seedFixture{ID: "seed-strong", Name: "Plan first", Description: "Decide approach", Disposition: "Prepare early", Applicability: "", Strength: 0.8, Confidence: 0.8, Maturity: 0.8, CreatedAt: limitFixture.base})
	limitFixture.addSeed(seedFixture{ID: "seed-weak", Name: "Wait first", Description: "Pause", Disposition: "Observe", Applicability: "", Strength: 0.4, Confidence: 0.4, Maturity: 0.4, CreatedAt: limitFixture.base.Add(time.Hour)})

	out, err = limitFixture.env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          "task-limits",
		TaskDescription: "parser",
		MemoryLimit:     1,
		SeedLimit:       1,
	})
	if err != nil {
		t.Fatalf("limits BuildContext: %v", err)
	}
	if len(out.Memories) != 1 || out.Memories[0].MemoryID != "mem-b" {
		t.Errorf("memory limit = %+v", out.Memories)
	}
	if len(out.Seeds) != 1 || out.Seeds[0].SeedID != "seed-strong" || !closeEnough(out.Seeds[0].Activation, 0.24) {
		t.Errorf("seed limit = %+v", out.Seeds)
	}
	records, err := limitFixture.env.svc.ListActivations(ctx, cognitive.ActivationFilter{TaskID: "task-limits"})
	if err != nil || len(records) != 1 || records[0].SeedID != "seed-strong" {
		t.Errorf("limited activations = %+v, err = %v", records, err)
	}

	// Validation.
	cases := []struct {
		name string
		req  cognitive.ContextRequest
		want string
	}{
		{"missing description", cognitive.ContextRequest{TaskID: "t"}, "task_description is required"},
		{"no searchable terms", cognitive.ContextRequest{TaskID: "t", TaskDescription: "!!!"}, "no searchable terms"},
	}
	for _, tc := range cases {
		if _, err := limitFixture.env.svc.BuildContext(ctx, tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s error = %v, want containing %q", tc.name, err, tc.want)
		}
	}
}

func TestBuildContextAllocatesTaskIDWhenMissing(t *testing.T) {
	ctx := context.Background()
	f := newRuntimeFixture(t)
	f.addMemory(memoryFixture{
		ID:        "mem-generated-task",
		Content:   "parser context for generated task",
		CreatedAt: f.base,
	})

	first, err := f.env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskDescription: "parser context generated task",
	})
	if err != nil {
		t.Fatalf("BuildContext without task_id: %v", err)
	}
	requireUUIDv4(t, first.TaskID)
	if len(first.Memories) != 1 || first.Memories[0].MemoryID != "mem-generated-task" {
		t.Fatalf("generated-task context memories = %+v", first.Memories)
	}

	reused, err := f.env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          first.TaskID,
		TaskDescription: "parser context generated task",
	})
	if err != nil {
		t.Fatalf("BuildContext with returned task_id: %v", err)
	}
	if reused.TaskID != first.TaskID {
		t.Fatalf("reused task_id = %q, want %q", reused.TaskID, first.TaskID)
	}

	second, err := f.env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskDescription: "parser context generated task",
	})
	if err != nil {
		t.Fatalf("second BuildContext without task_id: %v", err)
	}
	requireUUIDv4(t, second.TaskID)
	if second.TaskID == first.TaskID {
		t.Fatalf("separate omitted calls unexpectedly reused task_id %q", second.TaskID)
	}
}

func requireUUIDv4(t *testing.T, value string) {
	t.Helper()
	parsed, err := uuid.Parse(value)
	if err != nil {
		t.Fatalf("task_id %q is not a UUID: %v", value, err)
	}
	if parsed.Version() != uuid.Version(4) {
		t.Fatalf("task_id %q UUID version = %d, want 4", value, parsed.Version())
	}
}

func TestConfiguredRuntimePolicy(t *testing.T) {
	ctx := context.Background()
	f := newRuntimeFixture(t)
	f.addMemory(memoryFixture{ID: "mem-parser", Content: "parser alpha", Summary: "note", CreatedAt: f.base})
	f.addMemory(memoryFixture{ID: "mem-small", Content: "parser", Summary: "", CreatedAt: f.base.Add(2 * time.Hour)})
	f.addKnowledge(knowledgeFixture{ID: "kn-supported", Title: "Parser supported", Claim: "parser supported claim", Confidence: 0.6, Status: "supported", CreatedAt: f.base})
	f.addKnowledge(knowledgeFixture{ID: "kn-validated", Title: "Parser validated", Claim: "parser validated claim", Confidence: 0.8, Status: "validated", CreatedAt: f.base.Add(time.Hour)})
	f.addSeed(seedFixture{ID: "seed-parser", Name: "Parser seed", Description: "parser plan", Disposition: "prepare parser", Applicability: "", Strength: 0.8, Confidence: 0.8, Maturity: 0.8, CreatedAt: f.base})

	// runtime.max_context_items caps the total across sections in order
	// Memories -> Knowledge -> Seeds; items beyond the cap are omitted and no
	// activation row is recorded for an omitted Seed.
	capped := cognitive.NewServiceWithOptions(f.env.store, nil, cognitive.ServiceOptions{
		MaxContextItems: 2,
		DefaultMaxChars: 10000,
	})
	out, err := capped.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          "task-cap",
		TaskDescription: "parser",
		MemoryLimit:     1,
		KnowledgeLimit:  1,
	})
	if err != nil {
		t.Fatalf("capped BuildContext: %v", err)
	}
	if len(out.Memories) != 1 || len(out.Knowledge) != 1 || len(out.Seeds) != 0 {
		t.Fatalf("capped projection = memories %d, knowledge %d, seeds %d", len(out.Memories), len(out.Knowledge), len(out.Seeds))
	}
	if len(out.Uncertainties) != 1 || out.Uncertainties[0] != "context size limit omitted 1 candidate item(s)" {
		t.Errorf("capped uncertainties = %v", out.Uncertainties)
	}
	if n := f.env.count("seed_activations"); n != 0 {
		t.Errorf("capped context recorded %d activations, want 0", n)
	}

	// runtime.max_context_tokens is the default text budget when a request does
	// not set MaxChars; an explicit MaxChars still overrides it.
	tight := cognitive.NewServiceWithOptions(f.env.store, nil, cognitive.ServiceOptions{DefaultMaxChars: 10})
	out, err = tight.BuildContext(ctx, cognitive.ContextRequest{TaskID: "task-budget-default", TaskDescription: "parser"})
	if err != nil {
		t.Fatalf("tight BuildContext: %v", err)
	}
	if len(out.Memories) != 1 || out.Memories[0].MemoryID != "mem-small" || len(out.Knowledge) != 0 || len(out.Seeds) != 0 {
		t.Fatalf("configured default budget projection = %+v", out)
	}
	if len(out.Uncertainties) == 0 || !strings.Contains(strings.Join(out.Uncertainties, "|"), "context size limit omitted") {
		t.Errorf("configured default budget uncertainties = %v", out.Uncertainties)
	}
	out, err = tight.BuildContext(ctx, cognitive.ContextRequest{TaskID: "task-budget-explicit", TaskDescription: "parser", MaxChars: 10000})
	if err != nil {
		t.Fatalf("explicit budget BuildContext: %v", err)
	}
	if len(out.Memories) != 2 || len(out.Knowledge) != 2 || len(out.Seeds) != 1 {
		t.Errorf("explicit budget override projection = memories %d, knowledge %d, seeds %d", len(out.Memories), len(out.Knowledge), len(out.Seeds))
	}

	// governance.require_knowledge_review restricts default Knowledge retrieval
	// and projection to validated records; explicit status filters still work.
	hits, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser"})
	if err != nil || len(hits) != 2 {
		t.Fatalf("default knowledge search = %d hits, err=%v", len(hits), err)
	}
	strict := cognitive.NewServiceWithOptions(f.env.store, nil, cognitive.ServiceOptions{RequireKnowledgeReview: true})
	hits, err = strict.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser"})
	if err != nil {
		t.Fatalf("strict knowledge search: %v", err)
	}
	if len(hits) != 1 || hits[0].Knowledge.ID != "kn-validated" {
		t.Errorf("strict knowledge search hits = %+v", hits)
	}
	hits, err = strict.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{
		Query:    "parser",
		Statuses: []knowledge.Status{knowledge.StatusSupported},
	})
	if err != nil || len(hits) != 1 || hits[0].Knowledge.ID != "kn-supported" {
		t.Errorf("explicit status search under review policy = %+v, err=%v", hits, err)
	}
	out, err = strict.BuildContext(ctx, cognitive.ContextRequest{TaskID: "task-review", TaskDescription: "parser"})
	if err != nil {
		t.Fatalf("strict BuildContext: %v", err)
	}
	if len(out.Knowledge) != 1 || out.Knowledge[0].KnowledgeID != "kn-validated" {
		t.Errorf("strict projection knowledge = %+v", out.Knowledge)
	}
}

func TestActivationListingAndIsolation(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	f.addMemory(memoryFixture{ID: "mem-1", Content: "Parser notes", Summary: "Parser summary"})
	f.addKnowledge(knowledgeFixture{ID: "kn-1", Title: "Parser guide", Claim: "Parser advice", EvidenceRefs: []string{"event:evt-1"}, Confidence: 0.7, Status: "validated"})
	f.addSeed(seedFixture{ID: "seed-general", Name: "Plan first", Description: "Decide approach", Disposition: "Prepare early", Applicability: "", Strength: 0.5, Confidence: 0.5, Maturity: 0.5})

	// Retrieval alone records no activations.
	if _, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser"}); err != nil {
		t.Fatalf("search memories: %v", err)
	}
	if _, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser"}); err != nil {
		t.Fatalf("search knowledge: %v", err)
	}
	if n := f.env.count("seed_activations"); n != 0 {
		t.Fatalf("search recorded activations: %d", n)
	}

	for _, taskID := range []string{"task-1", "task-1", "task-2"} {
		if _, err := f.env.svc.BuildContext(ctx, cognitive.ContextRequest{TaskID: taskID, TaskDescription: "parser"}); err != nil {
			t.Fatalf("BuildContext %s: %v", taskID, err)
		}
	}
	all, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("all activations = %d, err = %v", len(all), err)
	}
	for i := 1; i < len(all); i++ {
		if all[i].CreatedAt.After(all[i-1].CreatedAt) {
			t.Errorf("activations not newest first: %v then %v", all[i-1].CreatedAt, all[i].CreatedAt)
		}
	}
	byTask, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{TaskID: "task-1"})
	if err != nil || len(byTask) != 2 {
		t.Errorf("task-1 activations = %d, err = %v", len(byTask), err)
	}
	for _, rec := range byTask {
		if rec.SeedID != "seed-general" || rec.TaskID != "task-1" {
			t.Errorf("task-1 activation = %+v", rec)
		}
	}
	bySeed, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: "seed-general"})
	if err != nil || len(bySeed) != 3 {
		t.Errorf("seed activations = %d, err = %v", len(bySeed), err)
	}
	none, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{SeedID: "missing"})
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("missing seed activations = %#v, err = %v", none, err)
	}
	limited, err := f.env.svc.ListActivations(ctx, cognitive.ActivationFilter{Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Errorf("limited activations = %d, err = %v", len(limited), err)
	}
}

func TestRetrievalTieBreaksByID(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()

	// Identical relevance and creation time: ordering falls back to ID ASC.
	f.addMemory(memoryFixture{ID: "mem-b", Content: "parser tie break", Summary: "same summary", CreatedAt: f.base})
	f.addMemory(memoryFixture{ID: "mem-a", Content: "parser tie break", Summary: "same summary", CreatedAt: f.base})
	memHits, err := f.env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser tie break"})
	if err != nil {
		t.Fatalf("search memories: %v", err)
	}
	if len(memHits) != 2 || memHits[0].Memory.ID != "mem-a" || memHits[1].Memory.ID != "mem-b" {
		t.Fatalf("memory tie-break = %+v", memHits)
	}
	if !closeEnough(memHits[0].Relevance, memHits[1].Relevance) {
		t.Fatalf("memory relevances differ: %v vs %v", memHits[0].Relevance, memHits[1].Relevance)
	}

	f.addKnowledge(knowledgeFixture{ID: "kn-b", Title: "Parser tie", Claim: "same claim", Status: "supported", Confidence: 0.7, CreatedAt: f.base})
	f.addKnowledge(knowledgeFixture{ID: "kn-a", Title: "Parser tie", Claim: "same claim", Status: "supported", Confidence: 0.7, CreatedAt: f.base})
	knHits, err := f.env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser tie"})
	if err != nil {
		t.Fatalf("search knowledge: %v", err)
	}
	if len(knHits) != 2 || knHits[0].Knowledge.ID != "kn-a" || knHits[1].Knowledge.ID != "kn-b" {
		t.Fatalf("knowledge tie-break = %+v", knHits)
	}
	if !closeEnough(knHits[0].Relevance, knHits[1].Relevance) {
		t.Fatalf("knowledge relevances differ: %v vs %v", knHits[0].Relevance, knHits[1].Relevance)
	}

	for _, id := range []string{"seed-b", "seed-a"} {
		f.addSeed(seedFixture{
			ID: id, Name: "Parser routine", Description: "parser tie", Disposition: "Check parser",
			Applicability: "parser", Strength: 0.8, Confidence: 0.6, Maturity: 0.7, CreatedAt: f.base,
		})
	}
	out, err := f.env.svc.BuildContext(ctx, cognitive.ContextRequest{TaskID: "task-tie", TaskDescription: "parser tie break"})
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if len(out.Seeds) != 2 || out.Seeds[0].SeedID != "seed-a" || out.Seeds[1].SeedID != "seed-b" {
		t.Fatalf("seed tie-break = %+v", out.Seeds)
	}
	if !closeEnough(out.Seeds[0].Activation, out.Seeds[1].Activation) || !closeEnough(out.Seeds[0].Relevance, out.Seeds[1].Relevance) {
		t.Fatalf("seed scores differ: %+v", out.Seeds)
	}
}

func TestListActiveSeedsHasNoLimit(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := context.Background()
	for i := 0; i < 55; i++ {
		f.addSeed(seedFixture{
			ID: fmt.Sprintf("seed-%02d", i), Name: "Plan first", Description: "Decide approach",
			Disposition: "Prepare early", Applicability: "parser", Strength: 0.5, Confidence: 0.5, Maturity: 0.5,
		})
	}
	f.addSeed(seedFixture{
		ID: "seed-candidate", Name: "Candidate", Description: "Decide approach",
		Disposition: "Prepare early", Applicability: "parser", Status: "candidate",
		Strength: 0.5, Confidence: 0.5, Maturity: 0.5,
	})

	// Ordinary Seed listings stay capped (default 50), while context
	// projection must see every active Seed.
	limited, err := f.env.store.ListSeeds(ctx, cognitive.SeedFilter{Status: "active"})
	if err != nil || len(limited) != 50 {
		t.Fatalf("default active seed listing = %d, err = %v", len(limited), err)
	}
	all, err := f.env.store.ListActiveSeeds(ctx)
	if err != nil || len(all) != 55 {
		t.Fatalf("ListActiveSeeds = %d, err = %v", len(all), err)
	}
	for _, sd := range all {
		if string(sd.Status) != "active" {
			t.Errorf("ListActiveSeeds returned non-active seed %q (%s)", sd.ID, sd.Status)
		}
	}
}
