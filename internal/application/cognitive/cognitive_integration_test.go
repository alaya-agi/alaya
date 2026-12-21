package cognitive_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
	"github.com/alaya-agi/alaya/migrations"
)

type testEnv struct {
	t      *testing.T
	db     *sql.DB
	ingest *lifecycle.IngestionService
	store  *sqlite.CognitiveStore
	svc    *cognitive.Service
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "alaya.db")
	db, err := sqlite.Open(ctx, sqlite.Options{Path: path, BusyTimeout: 5 * time.Second, Create: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := sqlite.Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := sqlite.NewCognitiveStore(db)
	return &testEnv{
		t:      t,
		db:     db,
		ingest: lifecycle.NewIngestionService(sqlite.NewLifecycleStore(db), nil, lifecycle.IngestionOptions{}),
		store:  store,
		svc:    cognitive.NewService(store, nil),
	}
}

type seededTask struct {
	taskID   string
	eventIDs []string
}

func (e *testEnv) seedTask() seededTask {
	e.t.Helper()
	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	src := event.EventSource{Provider: "claude-code", Adapter: "claude-code-jsonl"}
	results := make([]lifecycle.IngestResult, 0, 4)
	events := []event.LifecycleEvent{
		{Source: src, AgentID: "agent-1", SessionID: "session-1", EventType: event.EventSessionStarted, OccurredAt: base, Payload: json.RawMessage(`{}`)},
		{Source: src, AgentID: "agent-1", SessionID: "session-1", EventType: event.EventTaskStarted, OccurredAt: base.Add(time.Minute), Payload: json.RawMessage(`{"title":"Implement feature","description":"desc"}`)},
		{Source: src, AgentID: "agent-1", SessionID: "session-1", EventType: event.EventPromptSubmitted, OccurredAt: base.Add(2 * time.Minute), Payload: json.RawMessage(`{"prompt":"fix the bug"}`)},
	}
	for _, evt := range events {
		res, err := e.ingest.Ingest(context.Background(), evt)
		if err != nil {
			e.t.Fatalf("ingest %s: %v", evt.EventType, err)
		}
		results = append(results, res)
	}
	taskID := results[1].Event.TaskID
	complete, err := e.ingest.Ingest(context.Background(), event.LifecycleEvent{
		Source: src, AgentID: "agent-1", SessionID: "session-1", TaskID: taskID,
		EventType: event.EventTaskCompleted, OccurredAt: base.Add(3 * time.Minute),
		Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		e.t.Fatalf("ingest task.completed: %v", err)
	}
	results = append(results, complete)
	eventIDs := []string{results[1].Event.ID, results[2].Event.ID, results[3].Event.ID}
	return seededTask{taskID: taskID, eventIDs: eventIDs}
}

func marshal(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func (e *testEnv) createProposal(typ governance.ProposalType, payload any, sourceTaskID string) governance.CognitiveProposal {
	e.t.Helper()
	var raw json.RawMessage
	if b, ok := payload.(json.RawMessage); ok {
		raw = b
	} else {
		raw = marshal(e.t, payload)
	}
	p, err := e.svc.CreateProposal(context.Background(), cognitive.CreateProposalInput{
		Type: typ, Payload: raw, SourceTaskID: sourceTaskID, Actor: "tester",
	})
	if err != nil {
		e.t.Fatalf("create %s proposal: %v", typ, err)
	}
	return p
}

func (e *testEnv) count(table string) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		e.t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func experiencePayload(taskID string, eventIDs []string) map[string]any {
	return map[string]any{
		"task_id":          taskID,
		"summary":          "Fixed the parser bug",
		"situation":        "Parser test failed",
		"actions":          []string{"reproduced", "patched parser"},
		"outcome":          "tests pass",
		"lessons":          []string{"handle escaped quotes"},
		"evidence_refs":    []string{"event:" + eventIDs[0]},
		"source_event_ids": eventIDs,
		"confidence":       0.8,
	}
}

func memoryPayload(experienceID, eventID string) map[string]any {
	return map[string]any{
		"memory_type":           "episodic",
		"content":               "Parser failures came from unescaped quotes.",
		"summary":               "Quote escaping bug",
		"source_experience_ids": []string{experienceID},
		"source_event_ids":      []string{eventID},
		"tags":                  []string{"parser", "bug"},
	}
}

func knowledgePayload(memoryID string) map[string]any {
	return map[string]any{
		"title":             "Escape quotes before parsing",
		"claim":             "Parser tests fail when escaped quotes are not handled.",
		"explanation":       "Observed in a completed task.",
		"context":           "Go parser",
		"evidence_refs":     []string{"event:evt-1"},
		"source_memory_ids": []string{memoryID},
		"confidence":        0.7,
		"limitations":       "Single observation",
	}
}

func seedPayload(experienceID, knowledgeID string) map[string]any {
	return map[string]any{
		"name":                  "Verify edge cases first",
		"description":           "Inspect boundary inputs before implementing.",
		"disposition":           "Tend to test edge cases before coding.",
		"applicability":         "Parser implementation tasks",
		"expected_effect":       "Fewer follow-up defects",
		"origin_type":           "experience",
		"source_experience_ids": []string{experienceID},
		"source_knowledge_ids":  []string{knowledgeID},
		"strength":              0.5,
		"confidence":            0.4,
		"maturity":              0.2,
	}
}

func TestHighImpactProposalCreationDoesNotCreateCognitiveState(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()

	payload := seedPayload("missing-experience", "missing-knowledge")
	payload["applicability"] = "global"
	p := env.createProposal(governance.ProposalSeed, payload, seeded.taskID)
	if p.Status != governance.ProposalPending || p.ReviewedAt != nil || p.ID == "" {
		t.Fatalf("created proposal = %+v", p)
	}
	for _, table := range []string{"experiences", "memories", "knowledge", "seeds"} {
		if n := env.count(table); n != 0 {
			t.Errorf("%s has %d rows after proposal creation, want 0", table, n)
		}
	}
	if n := env.count("cognitive_transitions"); n != 1 {
		t.Errorf("transitions = %d, want 1 (proposal created)", n)
	}
	if n := env.count("audit_logs"); n != 1 {
		t.Errorf("audit logs = %d, want 1 (proposal created)", n)
	}
	transitions, err := env.store.ListTransitions(context.Background(), governance.EntityProposal, p.ID)
	if err != nil {
		t.Fatalf("list transitions: %v", err)
	}
	if len(transitions) != 1 || transitions[0].FromStatus != "" || transitions[0].ToStatus != "pending" || transitions[0].Actor != "tester" ||
		transitions[0].Metadata["governance_level"] != "L3" {
		t.Errorf("transitions = %+v", transitions)
	}
	audits, err := env.store.ListAuditLogs(context.Background(), governance.EntityProposal, p.ID)
	if err != nil {
		t.Fatalf("list audits: %v", err)
	}
	if len(audits) != 1 || audits[0].Action != "proposal.created" || audits[0].Actor != "tester" {
		t.Errorf("audits = %+v", audits)
	}
	listed, err := env.svc.ListProposals(context.Background(), cognitive.ProposalFilter{})
	if err != nil || len(listed) != 1 || listed[0].ID != p.ID {
		t.Errorf("ListProposals = %+v, err = %v", listed, err)
	}
}

func TestAutomaticExperienceProposalCreatesProvenance(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	// task_id is inherited from the proposal's source_task_id when omitted.
	payload := experiencePayload("", seeded.eventIDs)
	delete(payload, "task_id")
	p := env.createProposal(governance.ProposalExperience, payload, seeded.taskID)

	storedProposal, err := env.svc.GetProposal(ctx, p.ID)
	if err != nil {
		t.Fatalf("get proposal: %v", err)
	}
	if storedProposal.Status != governance.ProposalAccepted || storedProposal.ReviewedAt == nil ||
		storedProposal.Metadata["governance_level"] != "L0" {
		t.Errorf("accepted proposal = %+v", storedProposal)
	}
	entityID := proposalEntityID(t, env, p.ID, "experience")
	exp, err := env.svc.GetExperience(ctx, entityID)
	if err != nil {
		t.Fatalf("get experience: %v", err)
	}
	if exp.TaskID != seeded.taskID || exp.Summary != "Fixed the parser bug" || exp.Confidence != 0.8 {
		t.Errorf("experience = %+v", exp)
	}
	if len(exp.SourceEventIDs) != len(seeded.eventIDs) {
		t.Fatalf("source event ids = %#v, want %#v", exp.SourceEventIDs, seeded.eventIDs)
	}
	for i, id := range seeded.eventIDs {
		if exp.SourceEventIDs[i] != id {
			t.Errorf("source event ids = %#v, want %#v", exp.SourceEventIDs, seeded.eventIDs)
			break
		}
	}
	if len(exp.Actions) != 2 || len(exp.Lessons) != 1 || exp.EvidenceRefs[0] != "event:"+seeded.eventIDs[0] {
		t.Errorf("derived fields = %+v", exp)
	}

	proposalTransitions, _ := env.store.ListTransitions(ctx, governance.EntityProposal, p.ID)
	if len(proposalTransitions) != 2 || proposalTransitions[0].ToStatus != "pending" || proposalTransitions[1].FromStatus != "pending" ||
		proposalTransitions[1].ToStatus != "accepted" || proposalTransitions[1].Trigger != "proposal.applied" ||
		proposalTransitions[1].Actor != "runtime" {
		t.Errorf("proposal transitions = %+v", proposalTransitions)
	}
	entityTransitions, _ := env.store.ListTransitions(ctx, governance.EntityExperience, entityID)
	if len(entityTransitions) != 1 || entityTransitions[0].ToStatus != "created" || entityTransitions[0].Metadata["proposal_id"] != p.ID {
		t.Errorf("entity transitions = %+v", entityTransitions)
	}
	entityAudits, _ := env.store.ListAuditLogs(ctx, governance.EntityExperience, entityID)
	if len(entityAudits) != 1 || entityAudits[0].Action != "experience.created" || entityAudits[0].Metadata["proposal_id"] != p.ID {
		t.Errorf("entity audits = %+v", entityAudits)
	}

	// A reviewed proposal cannot be approved again.
	if _, err := env.svc.ApproveProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("second approve error = %v, want ErrNotPending", err)
	}
	if n := env.count("experiences"); n != 1 {
		t.Errorf("experiences = %d, want 1", n)
	}
}

func TestAutomaticMemoryKnowledgeSeedChain(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	// Experience, Memory and Knowledge are applied by Runtime policy.
	pExp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, pExp.ID, "experience")

	// Memory references the Experience.
	pMem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[1]), "")
	memID := proposalEntityID(t, env, pMem.ID, "memory")
	mem, err := env.svc.GetMemory(ctx, memID)
	if err != nil {
		t.Fatalf("get memory: %v", err)
	}
	if mem.Type != "episodic" || mem.Status != "active" || mem.Content == "" || len(mem.SourceExperienceIDs) != 1 || mem.SourceExperienceIDs[0] != expID {
		t.Errorf("memory = %+v", mem)
	}
	if len(mem.SourceEventIDs) != 1 || mem.SourceEventIDs[0] != seeded.eventIDs[1] || len(mem.Tags) != 2 {
		t.Errorf("memory provenance = %+v", mem)
	}

	// Knowledge references the Memory and evidence.
	pKn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), "")
	knID := proposalEntityID(t, env, pKn.ID, "knowledge")
	kn, err := env.svc.GetKnowledge(ctx, knID)
	if err != nil {
		t.Fatalf("get knowledge: %v", err)
	}
	if kn.Status != "supported" || kn.Confidence != 0.7 || len(kn.SourceMemoryIDs) != 1 || kn.SourceMemoryIDs[0] != memID {
		t.Errorf("knowledge = %+v", kn)
	}
	if len(kn.EvidenceRefs) != 1 || kn.EvidenceRefs[0] != "event:evt-1" {
		t.Errorf("knowledge evidence = %#v", kn.EvidenceRefs)
	}

	// A local low-risk Seed is automatically validated and adopted.
	pSeed := env.createProposal(governance.ProposalSeed, seedPayload(expID, knID), "")
	seedID := proposalEntityID(t, env, pSeed.ID, "seed")
	detail, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("inspect seed: %v", err)
	}
	s := detail.Seed
	if s.Status != seed.StatusActive || s.Name != "Verify edge cases first" || s.Strength != 0.5 || s.Confidence != 0.4 || s.Maturity != 0.2 {
		t.Errorf("seed = %+v", s)
	}
	if len(s.SourceExperienceIDs) != 1 || s.SourceExperienceIDs[0] != expID ||
		len(s.SourceKnowledgeIDs) != 1 || s.SourceKnowledgeIDs[0] != knID {
		t.Errorf("seed provenance = %+v", s)
	}
	if len(detail.Transitions) != 3 || detail.Transitions[0].ToStatus != "candidate" || detail.Transitions[2].ToStatus != "active" ||
		detail.Transitions[0].Metadata["proposal_id"] != pSeed.ID {
		t.Errorf("seed transitions = %+v", detail.Transitions)
	}
	if len(detail.AuditLogs) != 2 || detail.AuditLogs[0].Action != "seed.created" || detail.AuditLogs[1].Action != "seed.adopted" ||
		detail.AuditLogs[0].Metadata["proposal_id"] != pSeed.ID {
		t.Errorf("seed audits = %+v", detail.AuditLogs)
	}

	// Seed listing respects status/origin filters.
	seeds, err := env.svc.ListSeeds(ctx, cognitive.SeedFilter{Status: seed.StatusCandidate, OriginType: "experience"})
	if err != nil || len(seeds) != 0 {
		t.Errorf("ListSeeds = %+v, err = %v", seeds, err)
	}
	if seeds, err := env.svc.ListSeeds(ctx, cognitive.SeedFilter{Status: seed.StatusActive}); err != nil || len(seeds) != 1 || seeds[0].ID != seedID {
		t.Errorf("active seeds = %+v, err = %v", seeds, err)
	}
}

func TestApproveMissingReferencesRollsBack(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	p := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, []string{seeded.eventIDs[0], "missing-event"}), seeded.taskID)
	_, err := env.svc.ApproveProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "reviewer"})
	if !errors.Is(err, cognitive.ErrNotFound) {
		t.Fatalf("approve with missing event error = %v, want ErrNotFound", err)
	}
	if !strings.Contains(err.Error(), "missing event") {
		t.Errorf("error does not name missing reference: %v", err)
	}
	// Transaction rolled back: proposal still pending, no entity, only the
	// creation transition plus creation and validation-deferred audits remain.
	still, err := env.svc.GetProposal(ctx, p.ID)
	if err != nil {
		t.Fatalf("get proposal: %v", err)
	}
	if still.Status != governance.ProposalPending || still.ReviewedAt != nil {
		t.Errorf("proposal after failed approval = %+v", still)
	}
	if n := env.count("experiences"); n != 0 {
		t.Errorf("experiences = %d, want 0", n)
	}
	if n := env.count("cognitive_transitions"); n != 1 {
		t.Errorf("transitions = %d, want 1", n)
	}
	if n := env.count("audit_logs"); n != 2 {
		t.Errorf("audit logs = %d, want 2", n)
	}

	// Missing experience for a Memory proposal.
	pMem := env.createProposal(governance.ProposalMemory, memoryPayload("missing-exp", seeded.eventIDs[0]), "")
	if _, err := env.svc.ApproveProposal(ctx, pMem.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("memory missing experience error = %v, want ErrNotFound", err)
	}
	if n := env.count("memories"); n != 0 {
		t.Errorf("memories = %d, want 0", n)
	}

	// Missing knowledge and lineage for Seed proposals.
	pSeed := env.createProposal(governance.ProposalSeed, seedPayload("missing-exp", "missing-kn"), "")
	if _, err := env.svc.ApproveProposal(ctx, pSeed.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("seed missing source error = %v, want ErrNotFound", err)
	}
	if n := env.count("seeds"); n != 0 {
		t.Errorf("seeds = %d, want 0", n)
	}
}

func TestAutomaticSeedWithLineage(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	pExp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, pExp.ID, "experience")
	pMem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), "")
	memID := proposalEntityID(t, env, pMem.ID, "memory")
	pKn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), "")
	knID := proposalEntityID(t, env, pKn.ID, "knowledge")

	first := seedPayload(expID, knID)
	first["lineage"] = []string{"missing-seed"}
	pBad := env.createProposal(governance.ProposalSeed, first, "")
	if _, err := env.svc.ApproveProposal(ctx, pBad.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("missing lineage seed error = %v, want ErrNotFound", err)
	}

	first["lineage"] = []string{}
	pFirst := env.createProposal(governance.ProposalSeed, first, "")
	firstID := proposalEntityID(t, env, pFirst.ID, "seed")
	second := seedPayload(expID, knID)
	second["name"] = "Derived seed"
	second["lineage"] = []string{firstID}
	pSecond := env.createProposal(governance.ProposalSeed, second, "")
	secondID := proposalEntityID(t, env, pSecond.ID, "seed")
	detail, err := env.svc.InspectSeed(ctx, secondID)
	if err != nil {
		t.Fatalf("inspect derived seed: %v", err)
	}
	if detail.Seed.Status != seed.StatusActive {
		t.Errorf("derived seed status = %q, want active", detail.Seed.Status)
	}
	if len(detail.Seed.Lineage) != 1 || detail.Seed.Lineage[0] != firstID {
		t.Errorf("lineage = %#v, want [%s]", detail.Seed.Lineage, firstID)
	}
	// Listing multiple Seeds loads each Seed's provenance after closing the
	// main row set.
	listed, err := env.svc.ListSeeds(ctx, cognitive.SeedFilter{})
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListSeeds = %d, err = %v", len(listed), err)
	}
	for _, item := range listed {
		if len(item.SourceExperienceIDs) != 1 || item.SourceExperienceIDs[0] != expID ||
			len(item.SourceKnowledgeIDs) != 1 || item.SourceKnowledgeIDs[0] != knID {
			t.Errorf("seed %q provenance not loaded: %+v", item.ID, item)
		}
	}
}

func TestCreateProposalPayloadValidation(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	if n := env.count("proposals"); n != 0 {
		t.Fatalf("proposals not empty: %d", n)
	}
	tests := []struct {
		name    string
		typ     governance.ProposalType
		payload string
		wantErr string
	}{
		{"unknown field", governance.ProposalSeed, `{"name":"n","description":"d","disposition":"x","origin_type":"experience","source_experience_ids":["e"],"status":"active"}`, "unknown field"},
		{"invalid JSON", governance.ProposalExperience, `{`, "valid JSON"},
		{"trailing data", governance.ProposalExperience, `{"summary":"x"} {}`, "payload must be valid JSON"},
		{"confidence out of range", governance.ProposalExperience, `{"summary":"s","source_event_ids":["evt"],"confidence":1.5}`, "confidence must be between 0 and 1"},
		{"missing source events", governance.ProposalExperience, `{"summary":"s"}`, "source_event_ids must contain at least one event id"},
		{"memory missing source experience", governance.ProposalMemory, `{"memory_type":"episodic","content":"c"}`, "source_experience_ids must contain at least one experience id"},
		{"memory bad type", governance.ProposalMemory, `{"memory_type":"working","content":"c","source_experience_ids":["e"]}`, "unsupported memory_type"},
		{"knowledge missing evidence", governance.ProposalKnowledge, `{"title":"t","claim":"c"}`, "evidence_refs must contain at least one evidence reference"},
		{"seed missing provenance", governance.ProposalSeed, `{"name":"n","description":"d","disposition":"x","origin_type":"experience"}`, "at least one of source_experience_ids or source_knowledge_ids is required"},
		{"seed score out of range", governance.ProposalSeed, `{"name":"n","description":"d","disposition":"x","origin_type":"experience","source_experience_ids":["e"],"maturity":2}`, "maturity must be between 0 and 1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
				Type: tc.typ, Payload: json.RawMessage(tc.payload), SourceTaskID: seeded.taskID, Actor: "tester",
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("CreateProposal error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
	if n := env.count("proposals"); n != 0 {
		t.Errorf("invalid proposals were persisted: %d", n)
	}

	// task_id and source_task_id must agree when both are supplied.
	payload := experiencePayload("other-task", seeded.eventIDs)
	if _, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type: governance.ProposalExperience, Payload: marshal(t, payload), SourceTaskID: seeded.taskID, Actor: "tester",
	}); err == nil || !strings.Contains(err.Error(), "does not match source_task_id") {
		t.Errorf("mismatched task ids error = %v", err)
	}
}

func TestCreateProposalMissingSourceTask(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	// An explicit source_task_id is checked before insert so a missing task is
	// reported as ErrNotFound instead of a raw foreign-key failure.
	_, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalExperience,
		Payload:      marshal(t, experiencePayload("missing-task", seeded.eventIDs)),
		SourceTaskID: "missing-task",
		Actor:        "tester",
	})
	if !errors.Is(err, cognitive.ErrNotFound) {
		t.Fatalf("CreateProposal missing source_task_id error = %v, want ErrNotFound", err)
	}
	for _, table := range []string{"proposals", "cognitive_transitions", "audit_logs"} {
		if n := env.count(table); n != 0 {
			t.Errorf("%s rows after failed create = %d, want 0", table, n)
		}
	}

	// source_task_id stays optional: the payload may name an existing task.
	p, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:    governance.ProposalExperience,
		Payload: marshal(t, experiencePayload(seeded.taskID, seeded.eventIDs)),
		Actor:   "tester",
	})
	if err != nil {
		t.Fatalf("CreateProposal without source_task_id: %v", err)
	}
	if p.Status != governance.ProposalAccepted || p.SourceTaskID != "" {
		t.Errorf("proposal = %+v", p)
	}
}

func TestRejectProposal(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	payload := seedPayload("e1", "k1")
	payload["applicability"] = "global"
	p := env.createProposal(governance.ProposalSeed, payload, seeded.taskID)
	res, err := env.svc.RejectProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "reviewer", Note: "not enough evidence"})
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if res.Proposal.Status != governance.ProposalRejected || res.Proposal.ReviewedAt == nil || res.EntityID != "" {
		t.Errorf("reject result = %+v", res)
	}
	for _, table := range []string{"experiences", "memories", "knowledge", "seeds"} {
		if n := env.count(table); n != 0 {
			t.Errorf("%s = %d, want 0", table, n)
		}
	}
	transitions, _ := env.store.ListTransitions(ctx, governance.EntityProposal, p.ID)
	if len(transitions) != 2 || transitions[1].FromStatus != "pending" || transitions[1].ToStatus != "rejected" ||
		transitions[1].Trigger != "proposal.rejected" || transitions[1].Reason != "not enough evidence" {
		t.Errorf("transitions = %+v", transitions)
	}
	audits, _ := env.store.ListAuditLogs(ctx, governance.EntityProposal, p.ID)
	if len(audits) != 2 || audits[1].Action != "proposal.rejected" || audits[1].Actor != "reviewer" {
		t.Errorf("audits = %+v", audits)
	}
	if _, err := env.svc.RejectProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("second reject error = %v, want ErrNotPending", err)
	}
	if _, err := env.svc.ApproveProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "reviewer"}); !errors.Is(err, governance.ErrNotPending) {
		t.Errorf("approve rejected error = %v, want ErrNotPending", err)
	}
}

func TestProposalAndSeedQueryFilters(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()

	p1 := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	p2 := env.createProposal(governance.ProposalMemory, memoryPayload("exp-x", seeded.eventIDs[0]), "")
	p3 := env.createProposal(governance.ProposalSeed, seedPayload("exp-x", "kn-x"), "")

	all, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{})
	if err != nil || len(all) != 3 {
		t.Fatalf("ListProposals all = %d, err = %v", len(all), err)
	}
	byType, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{Type: governance.ProposalMemory})
	if err != nil || len(byType) != 1 || byType[0].ID != p2.ID {
		t.Errorf("ListProposals memory = %+v, err = %v", byType, err)
	}
	accepted, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{Status: governance.ProposalAccepted})
	if err != nil || len(accepted) != 1 || accepted[0].ID != p1.ID {
		t.Errorf("accepted proposals = %+v, err = %v", accepted, err)
	}
	if _, err := env.svc.RejectProposal(ctx, p3.ID, cognitive.ReviewOptions{Actor: "reviewer"}); err != nil {
		t.Fatalf("reject p3: %v", err)
	}
	limited, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Errorf("limited proposals = %d, err = %v", len(limited), err)
	}
	if _, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{Status: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported proposal status") {
		t.Errorf("invalid status error = %v", err)
	}
	if _, err := env.svc.ListProposals(ctx, cognitive.ProposalFilter{Type: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported proposal type") {
		t.Errorf("invalid type error = %v", err)
	}

	// Get/Inspect errors.
	if _, err := env.svc.GetProposal(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("GetProposal missing error = %v", err)
	}
	if _, err := env.svc.InspectSeed(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("InspectSeed missing error = %v", err)
	}
	if _, err := env.svc.GetExperience(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("GetExperience missing error = %v", err)
	}
	if _, err := env.svc.GetMemory(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("GetMemory missing error = %v", err)
	}
	if _, err := env.svc.GetKnowledge(ctx, "missing"); !errors.Is(err, cognitive.ErrNotFound) {
		t.Errorf("GetKnowledge missing error = %v", err)
	}
	if _, err := env.svc.ListSeeds(ctx, cognitive.SeedFilter{Status: "bogus"}); err == nil || !strings.Contains(err.Error(), "unsupported seed status") {
		t.Errorf("invalid seed status error = %v", err)
	}
	if items, err := env.svc.ListSeeds(ctx, cognitive.SeedFilter{}); err != nil || len(items) != 0 {
		t.Errorf("ListSeeds empty = %+v, err = %v", items, err)
	}
}

func TestConcurrentApproveOnlyOneWins(t *testing.T) {
	env := newTestEnv(t)
	seeded := env.seedTask()
	ctx := context.Background()
	expProposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, expProposal.ID, "experience")
	payload := seedPayload(expID, "")
	delete(payload, "source_knowledge_ids")
	payload["applicability"] = "global parser tasks"
	p := env.createProposal(governance.ProposalSeed, payload, seeded.taskID)

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := env.svc.ApproveProposal(ctx, p.ID, cognitive.ReviewOptions{Actor: "worker"})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	successes := 0
	notPending := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, governance.ErrNotPending):
			notPending++
		default:
			t.Errorf("unexpected concurrent approve error: %v", err)
		}
	}
	if successes != 1 || notPending != workers-1 {
		t.Errorf("successes = %d, notPending = %d, want 1 and %d", successes, notPending, workers-1)
	}
	if n := env.count("seeds"); n != 1 {
		t.Errorf("seeds = %d, want 1", n)
	}
}
