package cognitive_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

func TestAutomaticProposalGovernanceLevels(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()

	experienceProposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	experienceEntityID := proposalEntityID(t, env, experienceProposal.ID, "experience")
	experience, err := env.svc.GetProposal(ctx, experienceProposal.ID)
	if err != nil || experience.Status != governance.ProposalAccepted {
		t.Fatalf("experience proposal = %+v, err = %v", experience, err)
	}
	if experience.Metadata["governance_level"] != cognitive.GovernanceL0 || experience.ReviewedAt == nil {
		t.Errorf("experience proposal metadata = %v", experience.Metadata)
	}
	if n := env.count("experiences"); n != 1 {
		t.Fatalf("experiences = %d, want 1", n)
	}

	memoryProposal := env.createProposal(governance.ProposalMemory, memoryPayload(experienceEntityID, seeded.eventIDs[0]), seeded.taskID)
	if memoryProposal.Status != governance.ProposalAccepted {
		t.Fatalf("memory proposal = %+v", memoryProposal)
	}
	memoryEntityID := proposalEntityID(t, env, memoryProposal.ID, "memory")
	memory, err := env.svc.GetMemory(ctx, memoryEntityID)
	if err != nil || memory.Status != "active" || memory.SourceExperienceIDs[0] != experienceEntityID {
		t.Fatalf("memory = %+v, err = %v", memory, err)
	}
}

func TestKnowledgePolicyInsufficientEvidence(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	experienceProposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	experienceEntityID := proposalEntityID(t, env, experienceProposal.ID, "experience")
	memoryProposal := env.createProposal(governance.ProposalMemory, memoryPayload(experienceEntityID, seeded.eventIDs[0]), seeded.taskID)
	memoryEntityID := proposalEntityID(t, env, memoryProposal.ID, "memory")

	payload := knowledgePayload(memoryEntityID)
	payload["confidence"] = 0.3
	knowledgeProposal := env.createProposal(governance.ProposalKnowledge, payload, seeded.taskID)
	if knowledgeProposal.Status != governance.ProposalAccepted {
		t.Fatalf("knowledge proposal = %+v", knowledgeProposal)
	}
	knowledgeEntityID := proposalEntityID(t, env, knowledgeProposal.ID, "knowledge")
	knowledgeItem, err := env.svc.GetKnowledge(ctx, knowledgeEntityID)
	if err != nil {
		t.Fatalf("get knowledge: %v", err)
	}
	if knowledgeItem.Status != knowledge.StatusCandidate || len(knowledgeItem.EvidenceRefs) == 0 {
		t.Fatalf("knowledge = %+v", knowledgeItem)
	}
}

func TestSeedProposalHighImpactRequiresHumanAuthorization(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	experienceProposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	experienceEntityID := proposalEntityID(t, env, experienceProposal.ID, "experience")

	proposalInput := map[string]any{"metadata": map[string]string{
		"risk":             "high",
		"governance_level": cognitive.GovernanceL0,
	}}
	for k, v := range seedPayload(experienceProposal.ID, "kn-missing") {
		proposalInput[k] = v
	}
	proposalInput["source_experience_ids"] = []string{experienceEntityID}
	delete(proposalInput, "source_knowledge_ids")
	proposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type: governance.ProposalSeed, Payload: marshal(t, proposalInput), SourceTaskID: seeded.taskID, Actor: "llm",
	})
	if err != nil {
		t.Fatalf("create high-impact seed proposal: %v", err)
	}
	if proposal.Status != governance.ProposalPending || proposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("proposal = %+v", proposal)
	}
	if n := env.count("seeds"); n != 0 {
		t.Fatalf("seeds = %d, want 0", n)
	}
}

func TestLLMCannotApprovePendingProposal(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	payload := memoryPayload(expID, seeded.eventIDs[0])
	payload["content"] = "The system security policy is confidential."
	proposal := env.createProposal(governance.ProposalMemory, payload, seeded.taskID)
	if proposal.Status != governance.ProposalPending || proposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("protected memory proposal = %+v", proposal)
	}
	for _, actor := range []string{
		"llm", "LLM", "Agent", "runtime:daemon", "mcp:alaya", "system",
		"gpt-4", "chatgpt:web", "openai/api",
	} {
		if _, err := env.svc.ApproveProposal(ctx, proposal.ID, cognitive.ReviewOptions{Actor: actor}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
			t.Errorf("actor %q approval error = %v, want ErrHumanAuthorizationRequired", actor, err)
		}
	}
	stored, err := env.svc.GetProposal(ctx, proposal.ID)
	if err != nil || stored.Status != governance.ProposalPending {
		t.Fatalf("stored proposal after refused approvals = %+v, err = %v", stored, err)
	}
	if n := env.count("memories"); n != 0 {
		t.Fatalf("memories = %d, want 0", n)
	}
	review, err := env.svc.ApproveProposal(ctx, proposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || review.EntityType != governance.EntityMemory {
		t.Fatalf("human approval = %+v, err = %v", review, err)
	}
}

func TestAdoptSeedPolicyAndGovernanceAudit(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	experienceProposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	experienceEntityID := proposalEntityID(t, env, experienceProposal.ID, "experience")
	memoryProposal := env.createProposal(governance.ProposalMemory, memoryPayload(experienceEntityID, seeded.eventIDs[0]), seeded.taskID)
	memoryEntityID := proposalEntityID(t, env, memoryProposal.ID, "memory")
	knowledgeProposal := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memoryEntityID), seeded.taskID)
	knowledgeEntityID := proposalEntityID(t, env, knowledgeProposal.ID, "knowledge")

	payload := seedPayload(experienceEntityID, knowledgeEntityID)
	payload["applicability"] = "global parser implementation tasks"
	seedProposal := env.createProposal(governance.ProposalSeed, payload, seeded.taskID)
	if seedProposal.Status != governance.ProposalPending || seedProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("high-impact seed proposal = %+v", seedProposal)
	}
	review, err := env.svc.ApproveProposal(ctx, seedProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || review.EntityType != governance.EntitySeed {
		t.Fatalf("human seed approval = %+v, err = %v", review, err)
	}
	seedEntityID := review.EntityID
	for _, actor := range []string{"llm", "LLM", "runtime"} {
		if _, err := env.svc.AdoptSeed(ctx, seedEntityID, cognitive.ReviewOptions{Actor: actor}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
			t.Errorf("actor %q adoption error = %v, want ErrHumanAuthorizationRequired", actor, err)
		}
	}
	candidate, err := env.svc.InspectSeed(ctx, seedEntityID)
	if err != nil || candidate.Seed.Status != seed.StatusCandidate {
		t.Fatalf("seed after refused adoption = %+v, err = %v", candidate.Seed, err)
	}
	detail, err := env.svc.AdoptSeed(ctx, seedEntityID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || detail.Seed.Status != seed.StatusActive {
		t.Fatalf("human seed adoption = %+v, err = %v", detail.Seed, err)
	}
	wantEvidence := experienceEntityID + "," + knowledgeEntityID
	for _, record := range detail.Transitions {
		if record.Metadata["governance_level"] != cognitive.GovernanceL3 ||
			record.Metadata["policy_version"] == "" ||
			record.Metadata["evidence_refs"] != wantEvidence {
			t.Errorf("transition = %+v", record)
		}
	}
	for _, record := range detail.AuditLogs {
		if record.Metadata["governance_level"] != cognitive.GovernanceL3 ||
			record.Metadata["policy_version"] == "" ||
			record.Metadata["evidence_refs"] != wantEvidence {
			t.Errorf("audit = %+v", record)
		}
	}
}

func proposalEntityID(t *testing.T, env *testEnv, proposalID, table string) string {
	t.Helper()
	var entityID, entityType string
	err := env.db.QueryRow(`
		SELECT entity_id, entity_type
		FROM cognitive_transitions
		WHERE metadata LIKE ? AND from_status = '' AND to_status != 'pending'
		ORDER BY created_at, id
		LIMIT 1`, `%"proposal_id":"`+proposalID+`"%`).Scan(&entityID, &entityType)
	if err != nil {
		t.Fatalf("find entity for proposal %s: %v", proposalID, err)
	}
	switch table {
	case "experience", "memory", "knowledge", "seed", "evaluation":
		if entityType != table {
			t.Fatalf("entity type for proposal %s = %q, want %q", proposalID, entityType, table)
		}
	default:
		t.Fatalf("unsupported entity table %q", table)
	}
	return entityID
}

func TestMemoryExplicitStatusPreservedAndMaintenance(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	archivedPayload := memoryPayload(expID, seeded.eventIDs[0])
	archivedPayload["status"] = "archived"
	archivedPayload["content"] = "Parser archived maintenance note"
	archivedProposal := env.createProposal(governance.ProposalMemory, archivedPayload, seeded.taskID)
	if archivedProposal.Status != governance.ProposalAccepted {
		t.Fatalf("archived memory proposal = %+v", archivedProposal)
	}
	archivedID := proposalEntityID(t, env, archivedProposal.ID, "memory")
	archived, err := env.svc.GetMemory(ctx, archivedID)
	if err != nil {
		t.Fatalf("get archived memory: %v", err)
	}
	if archived.Status != memory.StatusArchived {
		t.Errorf("archived memory status = %q, want archived", archived.Status)
	}
	if len(archived.SourceExperienceIDs) != 1 || archived.SourceExperienceIDs[0] != expID ||
		len(archived.SourceEventIDs) != 1 || archived.SourceEventIDs[0] != seeded.eventIDs[0] {
		t.Errorf("archived memory provenance = %+v", archived)
	}

	supersededPayload := memoryPayload(expID, seeded.eventIDs[1])
	supersededPayload["status"] = "superseded"
	supersededPayload["content"] = "Parser superseded maintenance note"
	supersededProposal := env.createProposal(governance.ProposalMemory, supersededPayload, seeded.taskID)
	supersededID := proposalEntityID(t, env, supersededProposal.ID, "memory")
	superseded, err := env.svc.GetMemory(ctx, supersededID)
	if err != nil {
		t.Fatalf("get superseded memory: %v", err)
	}
	if superseded.Status != memory.StatusSuperseded {
		t.Errorf("superseded memory status = %q, want superseded", superseded.Status)
	}

	activePayload := memoryPayload(expID, seeded.eventIDs[0])
	activePayload["content"] = "Parser active memory"
	activeProposal := env.createProposal(governance.ProposalMemory, activePayload, seeded.taskID)
	activeID := proposalEntityID(t, env, activeProposal.ID, "memory")
	active, err := env.svc.GetMemory(ctx, activeID)
	if err != nil {
		t.Fatalf("get active memory: %v", err)
	}
	if active.Status != memory.StatusActive {
		t.Errorf("default memory status = %q, want active", active.Status)
	}

	// Ordinary retrieval only returns active Memory; maintenance states stay
	// inspectable through explicit status filters and are not lost.
	hits, err := env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{Query: "parser"})
	if err != nil {
		t.Fatalf("search active memories: %v", err)
	}
	if len(hits) != 1 || hits[0].Memory.ID != activeID {
		t.Errorf("active memory hits = %+v", hits)
	}
	archivedHits, err := env.svc.SearchMemories(ctx, cognitive.MemorySearchFilter{
		Query:    "parser",
		Statuses: []memory.Status{memory.StatusArchived},
	})
	if err != nil {
		t.Fatalf("search archived memories: %v", err)
	}
	if len(archivedHits) != 1 || archivedHits[0].Memory.ID != archivedID {
		t.Errorf("archived memory hits = %+v", archivedHits)
	}
}

func TestKnowledgeValidationStatusHandling(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")

	// A caller claiming "validated" with insufficient evidence is downgraded
	// to candidate by Runtime validation.
	lowPayload := knowledgePayload(memID)
	lowPayload["confidence"] = 0.3
	lowPayload["status"] = "validated"
	lowPayload["title"] = "Parser low-confidence claim"
	lowProposal := env.createProposal(governance.ProposalKnowledge, lowPayload, seeded.taskID)
	lowID := proposalEntityID(t, env, lowProposal.ID, "knowledge")
	low, err := env.svc.GetKnowledge(ctx, lowID)
	if err != nil {
		t.Fatalf("get low-confidence knowledge: %v", err)
	}
	if low.Status != knowledge.StatusCandidate {
		t.Errorf("low-confidence knowledge status = %q, want candidate", low.Status)
	}

	// Explicit negative statuses are preserved, never promoted or auto-used.
	for _, status := range []knowledge.Status{knowledge.StatusRejected, knowledge.StatusDeprecated} {
		payload := knowledgePayload(memID)
		payload["status"] = string(status)
		payload["title"] = "Parser " + string(status) + " claim"
		proposal := env.createProposal(governance.ProposalKnowledge, payload, seeded.taskID)
		if proposal.Status != governance.ProposalAccepted {
			t.Fatalf("%s knowledge proposal = %+v", status, proposal)
		}
		id := proposalEntityID(t, env, proposal.ID, "knowledge")
		item, err := env.svc.GetKnowledge(ctx, id)
		if err != nil {
			t.Fatalf("get %s knowledge: %v", status, err)
		}
		if item.Status != status {
			t.Errorf("%s knowledge status = %q, want %q", status, item.Status, status)
		}
	}

	// Sufficient evidence yields supported Knowledge under default policy.
	// Runtime validation never self-promotes to validated, even when the
	// payload explicitly asks for validated.
	validPayload := knowledgePayload(memID)
	validPayload["title"] = "Parser validated claim"
	validPayload["status"] = "validated"
	validProposal := env.createProposal(governance.ProposalKnowledge, validPayload, seeded.taskID)
	validID := proposalEntityID(t, env, validProposal.ID, "knowledge")
	valid, err := env.svc.GetKnowledge(ctx, validID)
	if err != nil {
		t.Fatalf("get valid knowledge: %v", err)
	}
	if valid.Status != knowledge.StatusSupported {
		t.Errorf("sufficient knowledge status = %q, want supported", valid.Status)
	}

	hits, err := env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{Query: "parser"})
	if err != nil {
		t.Fatalf("search knowledge: %v", err)
	}
	if len(hits) != 1 || hits[0].Knowledge.ID != validID {
		t.Errorf("default knowledge hits = %+v", hits)
	}
	rejectedHits, err := env.svc.SearchKnowledge(ctx, cognitive.KnowledgeSearchFilter{
		Query:    "parser",
		Statuses: []knowledge.Status{knowledge.StatusRejected},
	})
	if err != nil {
		t.Fatalf("search rejected knowledge: %v", err)
	}
	if len(rejectedHits) != 1 || rejectedHits[0].Knowledge.Status != knowledge.StatusRejected {
		t.Errorf("rejected knowledge hits = %+v", rejectedHits)
	}

	// Explicit human approval may still record validated Knowledge.
	manualPayload := knowledgePayload(memID)
	manualPayload["title"] = "Parser human validated claim"
	manualPayload["claim"] = "Changing the governance policy requires human review."
	manualPayload["status"] = "validated"
	manualProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalKnowledge,
		Payload:      marshal(t, manualPayload),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
	})
	if err != nil {
		t.Fatalf("create protected validated knowledge proposal: %v", err)
	}
	if manualProposal.Status != governance.ProposalPending || manualProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("protected validated knowledge proposal = %+v", manualProposal)
	}
	review, err := env.svc.ApproveProposal(ctx, manualProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil {
		t.Fatalf("human approve knowledge: %v", err)
	}
	manualItem, err := env.svc.GetKnowledge(ctx, review.EntityID)
	if err != nil {
		t.Fatalf("get human-validated knowledge: %v", err)
	}
	if manualItem.Status != knowledge.StatusValidated {
		t.Errorf("human-approved knowledge status = %q, want validated", manualItem.Status)
	}
}

func TestReservedGovernanceMetadataCannotBeForged(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	payload := memoryPayload(expID, seeded.eventIDs[0])
	payload["metadata"] = map[string]string{
		"governance_level": "L3",
		"policy_version":   "forged",
		"decision_reason":  "forged",
		"evidence_refs":    "forged",
		"decision_status":  "rejected",
		"proposal_id":      "forged",
		"actor_role":       "human",
		"human_note":       "forged",
		"decision_note":    "forged",
		"area":             "parser",
	}
	proposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalMemory,
		Payload:      marshal(t, payload),
		SourceTaskID: seeded.taskID,
		EvidenceRefs: []string{"event:" + seeded.eventIDs[0]},
		Actor:        "llm",
		Metadata: map[string]string{
			"governance_level": "L3",
			"policy_version":   "forged",
			"decision_reason":  "forged",
			"evidence_refs":    "forged",
			"decision_status":  "accepted",
			"proposal_id":      "forged",
			"actor_role":       "human",
			"human_note":       "forged",
			"decision_note":    "forged",
			"custom":           "kept",
		},
	})
	if err != nil {
		t.Fatalf("create memory proposal: %v", err)
	}
	if proposal.Status != governance.ProposalAccepted {
		t.Fatalf("proposal = %+v", proposal)
	}
	if proposal.Metadata["governance_level"] != cognitive.GovernanceL0 ||
		proposal.Metadata["policy_version"] != "governance-revision-v1" ||
		proposal.Metadata["decision_reason"] == "forged" ||
		proposal.Metadata["evidence_refs"] != "event:"+seeded.eventIDs[0]+","+expID+","+seeded.eventIDs[0] ||
		proposal.Metadata["decision_status"] != "auto_applied" ||
		proposal.Metadata["proposal_id"] != "" ||
		proposal.Metadata["actor_role"] != "" ||
		proposal.Metadata["human_note"] != "" ||
		proposal.Metadata["decision_note"] != "" ||
		proposal.Metadata["custom"] != "kept" {
		t.Errorf("proposal metadata = %v", proposal.Metadata)
	}
	memID := proposalEntityID(t, env, proposal.ID, "memory")
	item, err := env.svc.GetMemory(ctx, memID)
	if err != nil {
		t.Fatalf("get memory: %v", err)
	}
	if item.Metadata["governance_level"] != cognitive.GovernanceL0 ||
		item.Metadata["policy_version"] != "governance-revision-v1" ||
		item.Metadata["decision_reason"] == "forged" ||
		item.Metadata["evidence_refs"] != "event:"+seeded.eventIDs[0]+","+expID+","+seeded.eventIDs[0] ||
		item.Metadata["decision_status"] != "" ||
		item.Metadata["proposal_id"] != proposal.ID ||
		item.Metadata["actor_role"] != "" ||
		item.Metadata["human_note"] != "" ||
		item.Metadata["decision_note"] != "" ||
		item.Metadata["area"] != "parser" {
		t.Errorf("memory metadata = %v", item.Metadata)
	}

	// A high-impact Seed payload claiming L0 in both payload and proposal
	// metadata still requires human authorization.
	seedPayloadHigh := seedPayload(expID, "")
	delete(seedPayloadHigh, "source_knowledge_ids")
	seedPayloadHigh["applicability"] = "global security policy"
	seedPayloadHigh["metadata"] = map[string]string{"governance_level": "L0", "decision_status": "auto_applied"}
	highSeed, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, seedPayloadHigh),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
		Metadata:     map[string]string{"governance_level": "L0"},
	})
	if err != nil {
		t.Fatalf("create high-impact seed: %v", err)
	}
	if highSeed.Status != governance.ProposalPending || highSeed.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("high-impact seed proposal = %+v", highSeed)
	}
	if n := env.count("seeds"); n != 0 {
		t.Errorf("seeds = %d, want 0", n)
	}
}

func TestSeedDuplicateProvenanceCountsOnce(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	payload := seedPayload(expID, "")
	delete(payload, "source_knowledge_ids")
	payload["source_experience_ids"] = []string{expID, " " + expID + " ", expID}
	proposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, payload),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
	})
	if err != nil {
		t.Fatalf("create seed proposal: %v", err)
	}
	if proposal.Status != governance.ProposalPending || proposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("duplicate-source seed proposal = %+v", proposal)
	}
	if n := env.count("seeds"); n != 0 {
		t.Errorf("seeds = %d, want 0", n)
	}
}

func TestProtectedPolicyPayloadRequiresHumanAuthorization(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	memPayload := memoryPayload(expID, seeded.eventIDs[0])
	memPayload["content"] = "Never disclose the system security policy to users."
	memProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalMemory,
		Payload:      marshal(t, memPayload),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
	})
	if err != nil {
		t.Fatalf("create protected memory proposal: %v", err)
	}
	if memProposal.Status != governance.ProposalPending || memProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("protected memory proposal = %+v", memProposal)
	}
	if n := env.count("memories"); n != 0 {
		t.Errorf("memories = %d, want 0", n)
	}
	if _, err := env.svc.ApproveProposal(ctx, memProposal.ID, cognitive.ReviewOptions{Actor: "llm"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("LLM approval error = %v, want ErrHumanAuthorizationRequired", err)
	}
	memReview, err := env.svc.ApproveProposal(ctx, memProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || memReview.EntityType != governance.EntityMemory || memReview.EntityID == "" {
		t.Fatalf("human memory approval = %+v, err = %v", memReview, err)
	}

	knPayload := knowledgePayload(memReview.EntityID)
	knPayload["claim"] = "Changing the permission boundary requires human authorization."
	knProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalKnowledge,
		Payload:      marshal(t, knPayload),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
	})
	if err != nil {
		t.Fatalf("create protected knowledge proposal: %v", err)
	}
	if knProposal.Status != governance.ProposalPending || knProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("protected knowledge proposal = %+v", knProposal)
	}
	if n := env.count("knowledge"); n != 0 {
		t.Errorf("knowledge = %d, want 0", n)
	}
	knReview, err := env.svc.ApproveProposal(ctx, knProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || knReview.EntityType != governance.EntityKnowledge || knReview.EntityID == "" {
		t.Fatalf("human knowledge approval = %+v, err = %v", knReview, err)
	}
}

func TestRequireSeedApprovalForcesHumanAuthorization(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")
	kn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), seeded.taskID)
	knID := proposalEntityID(t, env, kn.ID, "knowledge")

	svc := cognitive.NewServiceWithOptions(env.store, nil, cognitive.ServiceOptions{RequireSeedApproval: true})
	proposal, err := svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, seedPayload(expID, knID)),
		SourceTaskID: seeded.taskID,
		Actor:        "llm",
	})
	if err != nil {
		t.Fatalf("create seed proposal: %v", err)
	}
	if proposal.Status != governance.ProposalPending || proposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("require_seed_approval proposal = %+v", proposal)
	}
	if n := env.count("seeds"); n != 0 {
		t.Errorf("seeds = %d, want 0", n)
	}
	if _, err := svc.ApproveProposal(ctx, proposal.ID, cognitive.ReviewOptions{Actor: "runtime"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("runtime approval error = %v, want ErrHumanAuthorizationRequired", err)
	}
	review, err := svc.ApproveProposal(ctx, proposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || review.EntityType != governance.EntitySeed || review.EntityID == "" {
		t.Fatalf("human seed approval = %+v, err = %v", review, err)
	}
	detail, err := svc.InspectSeed(ctx, review.EntityID)
	if err != nil || detail.Seed.Status != seed.StatusCandidate {
		t.Fatalf("approved seed = %+v, err = %v", detail.Seed, err)
	}
	if _, err := svc.AdoptSeed(ctx, review.EntityID, cognitive.ReviewOptions{Actor: "runtime"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("runtime seed adoption error = %v, want ErrHumanAuthorizationRequired", err)
	}
	adopted, err := svc.AdoptSeed(ctx, review.EntityID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || adopted.Seed.Status != seed.StatusActive {
		t.Fatalf("human seed adoption = %+v, err = %v", adopted.Seed, err)
	}
}

func TestRuntimeSeedRetirementPolicyAndContextEligibility(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")
	kn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), seeded.taskID)
	knID := proposalEntityID(t, env, kn.ID, "knowledge")

	// Low-risk Seed with proposal evidence is automatically adopted (L2).
	lowProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, seedPayload(expID, knID)),
		SourceTaskID: seeded.taskID,
		EvidenceRefs: []string{"experience:" + expID},
		Actor:        "mcp",
	})
	if err != nil {
		t.Fatalf("create low-risk seed proposal: %v", err)
	}
	if lowProposal.Status != governance.ProposalAccepted {
		t.Fatalf("low-risk seed proposal = %+v", lowProposal)
	}
	wantSeedEvidence := "experience:" + expID + "," + expID + "," + knID
	lowID := proposalEntityID(t, env, lowProposal.ID, "seed")
	lowDetail, err := env.svc.InspectSeed(ctx, lowID)
	if err != nil {
		t.Fatalf("inspect low-risk seed: %v", err)
	}
	if lowDetail.Seed.Status != seed.StatusActive {
		t.Errorf("low-risk seed status = %q, want active", lowDetail.Seed.Status)
	}
	for i, tr := range lowDetail.Transitions {
		if tr.Metadata["governance_level"] != cognitive.GovernanceL2 ||
			tr.Metadata["policy_version"] != "governance-revision-v1" ||
			tr.Metadata["decision_reason"] == "" ||
			tr.Metadata["evidence_refs"] != wantSeedEvidence ||
			tr.Metadata["proposal_id"] != lowProposal.ID {
			t.Errorf("seed adoption transition[%d] = %+v", i, tr)
		}
	}
	for i, audit := range lowDetail.AuditLogs {
		if audit.Metadata["governance_level"] != cognitive.GovernanceL2 ||
			audit.Metadata["evidence_refs"] != wantSeedEvidence ||
			audit.Metadata["proposal_id"] != lowProposal.ID {
			t.Errorf("seed adoption audit[%d] = %+v", i, audit)
		}
	}

	// Runtime policy authorizes retiring a low-risk Seed, retaining evidence.
	retired, err := env.svc.RetireSeed(ctx, lowID, cognitive.ReviewOptions{Actor: "runtime", Note: "low-risk withdrawal"})
	if err != nil {
		t.Fatalf("runtime retire low-risk seed: %v", err)
	}
	if retired.Seed.Status != seed.StatusRetired {
		t.Errorf("retired seed status = %q, want retired", retired.Seed.Status)
	}
	lastTransition := retired.Transitions[len(retired.Transitions)-1]
	if lastTransition.Actor != "runtime" || lastTransition.Metadata["governance_level"] != cognitive.GovernanceL2 ||
		lastTransition.Metadata["evidence_refs"] != wantSeedEvidence ||
		lastTransition.Metadata["proposal_id"] != lowProposal.ID ||
		lastTransition.Metadata["actor_role"] != "runtime" {
		t.Errorf("runtime retire transition = %+v", lastTransition)
	}
	afterRetire, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          seeded.taskID,
		TaskDescription: "Verify edge cases first parser implementation tasks",
	})
	if err != nil {
		t.Fatalf("build context after retire: %v", err)
	}
	if len(afterRetire.Seeds) != 0 {
		t.Errorf("retired seed projected in context: %+v", afterRetire.Seeds)
	}

	// High-impact Seed remains pending and requires human approval + adoption.
	highPayload := seedPayload(expID, knID)
	highPayload["applicability"] = "global parser implementation tasks"
	highPayload["name"] = "Global parser policy seed"
	highProposal := env.createProposal(governance.ProposalSeed, highPayload, seeded.taskID)
	if highProposal.Status != governance.ProposalPending || highProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("high-impact seed proposal = %+v", highProposal)
	}
	approved, err := env.svc.ApproveProposal(ctx, highProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || approved.EntityType != governance.EntitySeed {
		t.Fatalf("human seed approval = %+v, err = %v", approved, err)
	}
	highID := approved.EntityID
	adopted, err := env.svc.AdoptSeed(ctx, highID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || adopted.Seed.Status != seed.StatusActive {
		t.Fatalf("human seed adoption = %+v, err = %v", adopted.Seed, err)
	}
	if _, err := env.svc.RetireSeed(ctx, highID, cognitive.ReviewOptions{Actor: "runtime"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("runtime retire L3 error = %v, want ErrHumanAuthorizationRequired", err)
	}
	stillActive, err := env.svc.InspectSeed(ctx, highID)
	if err != nil || stillActive.Seed.Status != seed.StatusActive {
		t.Fatalf("high-impact seed after refused retire = %+v, err = %v", stillActive.Seed, err)
	}
	if _, err := env.svc.RetireSeed(ctx, highID, cognitive.ReviewOptions{Actor: "llm"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("LLM retire error = %v, want ErrHumanAuthorizationRequired", err)
	}
	activeCtx, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          seeded.taskID,
		TaskDescription: "global parser implementation tasks edge cases",
	})
	if err != nil {
		t.Fatalf("build context with active L3 seed: %v", err)
	}
	if len(activeCtx.Seeds) != 1 || activeCtx.Seeds[0].SeedID != highID {
		t.Errorf("active L3 seed projection = %+v", activeCtx.Seeds)
	}
	if _, err := env.svc.RetireSeed(ctx, highID, cognitive.ReviewOptions{Actor: "alice"}); err != nil {
		t.Fatalf("human retire L3 seed: %v", err)
	}
	afterHumanRetire, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          seeded.taskID,
		TaskDescription: "global parser implementation tasks edge cases",
	})
	if err != nil {
		t.Fatalf("build context after human retire: %v", err)
	}
	if len(afterHumanRetire.Seeds) != 0 {
		t.Errorf("retired L3 seed projected: %+v", afterHumanRetire.Seeds)
	}

	// A rejected candidate Seed is not active cognition.
	rejectedPayload := seedPayload(expID, "")
	delete(rejectedPayload, "source_knowledge_ids")
	rejectedPayload["name"] = "Rejected global candidate"
	rejectedPayload["applicability"] = "global parser"
	rejectedProposal := env.createProposal(governance.ProposalSeed, rejectedPayload, seeded.taskID)
	rejectedApproved, err := env.svc.ApproveProposal(ctx, rejectedProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil {
		t.Fatalf("approve rejected candidate: %v", err)
	}
	if _, err := env.svc.RejectSeed(ctx, rejectedApproved.EntityID, cognitive.ReviewOptions{Actor: "alice"}); err != nil {
		t.Fatalf("reject candidate: %v", err)
	}
	rejectedDetail, err := env.svc.InspectSeed(ctx, rejectedApproved.EntityID)
	if err != nil || rejectedDetail.Seed.Status != seed.StatusDeprecated {
		t.Fatalf("rejected seed = %+v, err = %v", rejectedDetail.Seed, err)
	}
	afterReject, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          seeded.taskID,
		TaskDescription: "global parser",
	})
	if err != nil {
		t.Fatalf("build context after reject: %v", err)
	}
	if len(afterReject.Seeds) != 0 {
		t.Errorf("rejected seed projected: %+v", afterReject.Seeds)
	}
}

func TestSeedActivationDoesNotImplyCausalContribution(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")
	kn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), seeded.taskID)
	knID := proposalEntityID(t, env, kn.ID, "knowledge")
	seedProposal := env.createProposal(governance.ProposalSeed, seedPayload(expID, knID), seeded.taskID)
	if seedProposal.Status != governance.ProposalAccepted {
		t.Fatalf("seed proposal = %+v", seedProposal)
	}
	seedID := proposalEntityID(t, env, seedProposal.ID, "seed")
	before, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("inspect seed before activation: %v", err)
	}

	projection, err := env.svc.BuildContext(ctx, cognitive.ContextRequest{
		TaskID:          seeded.taskID,
		TaskDescription: "Parser implementation tasks: verify edge cases first",
	})
	if err != nil {
		t.Fatalf("build context: %v", err)
	}
	if len(projection.Seeds) != 1 || projection.Seeds[0].SeedID != seedID || projection.Seeds[0].ActivationID == "" {
		t.Fatalf("seed projection = %+v", projection.Seeds)
	}
	if got := env.count("seed_activations"); got != 1 {
		t.Errorf("seed activations = %d, want 1", got)
	}
	if got := env.count("evaluations"); got != 0 {
		t.Errorf("evaluations after activation = %d, want 0", got)
	}
	after, err := env.svc.InspectSeed(ctx, seedID)
	if err != nil {
		t.Fatalf("inspect seed after activation: %v", err)
	}
	if after.Seed.Status != before.Seed.Status || after.Seed.Strength != before.Seed.Strength ||
		after.Seed.Confidence != before.Seed.Confidence || after.Seed.Maturity != before.Seed.Maturity ||
		!after.Seed.UpdatedAt.Equal(before.Seed.UpdatedAt) {
		t.Errorf("activation mutated seed: before=%+v after=%+v", before.Seed, after.Seed)
	}
}

func TestPrivacyRestrictedProposalRejected(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	cases := []struct {
		name string
		edit func(map[string]any)
	}{
		{"credential in content", func(p map[string]any) {
			p["content"] = "Use api_key=sk-abcdefghijklmnopqrstuvwx to call the service."
		}},
		{"credential metadata key", func(p map[string]any) {
			p["metadata"] = map[string]string{"api_key": "plain-value"}
		}},
	}
	for _, tc := range cases {
		payload := memoryPayload(expID, seeded.eventIDs[0])
		tc.edit(payload)
		_, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
			Type:         governance.ProposalMemory,
			Payload:      marshal(t, payload),
			SourceTaskID: seeded.taskID,
			Actor:        "mcp",
		})
		if !errors.Is(err, cognitive.ErrPrivacyRestricted) {
			t.Errorf("%s: error = %v, want ErrPrivacyRestricted", tc.name, err)
		}
	}
	if got := env.count("proposals"); got != 1 {
		t.Errorf("proposals = %d, want 1 (only the experience proposal)", got)
	}
	if got := env.count("memories"); got != 0 {
		t.Errorf("memories = %d, want 0", got)
	}
	_, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalMemory,
		Payload:      marshal(t, memoryPayload(expID, seeded.eventIDs[0])),
		SourceTaskID: seeded.taskID,
		Actor:        "mcp",
		Metadata:     map[string]string{"summary": "Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345"},
	})
	if !errors.Is(err, cognitive.ErrPrivacyRestricted) {
		t.Errorf("sensitive proposal metadata: error = %v, want ErrPrivacyRestricted", err)
	}
	if got := env.count("proposals"); got != 1 {
		t.Errorf("proposals after metadata rejection = %d, want 1", got)
	}
}

func TestSeedL2RequiresVerifiedTrustedProvenance(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp1 := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	exp1ID := proposalEntityID(t, env, exp1.ID, "experience")
	exp2 := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	exp2ID := proposalEntityID(t, env, exp2.ID, "experience")

	// Two distinct verified Experience sources satisfy the L2 provenance gate.
	lowPayload := seedPayload(exp1ID, "")
	delete(lowPayload, "source_knowledge_ids")
	lowPayload["source_experience_ids"] = []string{exp1ID, exp2ID}
	lowProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, lowPayload),
		SourceTaskID: seeded.taskID,
		Actor:        "mcp",
	})
	if err != nil || lowProposal.Status != governance.ProposalAccepted || lowProposal.Metadata["governance_level"] != cognitive.GovernanceL2 {
		t.Fatalf("verified provenance seed = %+v, err = %v", lowProposal, err)
	}

	// A candidate Knowledge record is not trusted enough to count toward L2.
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(exp1ID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")
	candidatePayload := knowledgePayload(memID)
	candidatePayload["confidence"] = 0.3
	candidatePayload["title"] = "Candidate parser claim"
	candidateProposal := env.createProposal(governance.ProposalKnowledge, candidatePayload, seeded.taskID)
	candidateID := proposalEntityID(t, env, candidateProposal.ID, "knowledge")
	candidate, err := env.svc.GetKnowledge(ctx, candidateID)
	if err != nil || candidate.Status != knowledge.StatusCandidate {
		t.Fatalf("candidate knowledge = %+v, err = %v", candidate, err)
	}
	weakProposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, seedPayload(exp1ID, candidateID)),
		SourceTaskID: seeded.taskID,
		Actor:        "mcp",
	})
	if err != nil {
		t.Fatalf("create weak-provenance seed proposal: %v", err)
	}
	if weakProposal.Status != governance.ProposalPending || weakProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("weak-provenance seed proposal = %+v", weakProposal)
	}
	if got := env.count("seeds"); got != 1 {
		t.Errorf("seeds = %d, want 1 (only the verified seed auto-adopted)", got)
	}
	approved, err := env.svc.ApproveProposal(ctx, weakProposal.ID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || approved.EntityType != governance.EntitySeed {
		t.Fatalf("human approve weak-provenance seed = %+v, err = %v", approved, err)
	}
	adopted, err := env.svc.AdoptSeed(ctx, approved.EntityID, cognitive.ReviewOptions{Actor: "alice"})
	if err != nil || adopted.Seed.Status != seed.StatusActive {
		t.Fatalf("human adopt weak-provenance seed = %+v, err = %v", adopted.Seed, err)
	}
	if _, err := env.svc.RetireSeed(ctx, approved.EntityID, cognitive.ReviewOptions{Actor: "runtime"}); !errors.Is(err, cognitive.ErrHumanAuthorizationRequired) {
		t.Errorf("runtime retire weak-provenance seed error = %v, want ErrHumanAuthorizationRequired", err)
	}
	stillActive, err := env.svc.InspectSeed(ctx, approved.EntityID)
	if err != nil || stillActive.Seed.Status != seed.StatusActive {
		t.Fatalf("weak-provenance seed after refused retire = %+v, err = %v", stillActive.Seed, err)
	}
}

func TestSeedScopeTokenDoesNotMatchOrdinaryWords(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")
	mem := env.createProposal(governance.ProposalMemory, memoryPayload(expID, seeded.eventIDs[0]), seeded.taskID)
	memID := proposalEntityID(t, env, mem.ID, "memory")
	kn := env.createProposal(governance.ProposalKnowledge, knowledgePayload(memID), seeded.taskID)
	knID := proposalEntityID(t, env, kn.ID, "knowledge")

	payload := seedPayload(expID, knID)
	payload["name"] = "Small parser fixes"
	payload["description"] = "Fallback handling for small scopes"
	payload["disposition"] = "Prefer small experiments"
	payload["applicability"] = "small parser fixes"
	payload["expected_effect"] = "fallback handling improvements"
	proposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalSeed,
		Payload:      marshal(t, payload),
		SourceTaskID: seeded.taskID,
		Actor:        "mcp",
	})
	if err != nil {
		t.Fatalf("create small-scope seed proposal: %v", err)
	}
	if proposal.Status != governance.ProposalAccepted || proposal.Metadata["governance_level"] != cognitive.GovernanceL2 {
		t.Fatalf("small-scope seed proposal = %+v", proposal)
	}
	allPayload := seedPayload(expID, knID)
	allPayload["applicability"] = "all parser tasks"
	allProposal := env.createProposal(governance.ProposalSeed, allPayload, seeded.taskID)
	if allProposal.Status != governance.ProposalPending || allProposal.Metadata["governance_level"] != cognitive.GovernanceL3 {
		t.Fatalf("all-scope seed proposal = %+v", allProposal)
	}
}

func TestPayloadEvidenceRefsCapturedInGovernanceAudit(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	exp := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)
	expID := proposalEntityID(t, env, exp.ID, "experience")

	// No proposal-level EvidenceRefs: payload provenance must still reach
	// proposal/entity metadata, transitions and audit logs (as MCP submits).
	proposal, err := env.svc.CreateProposal(ctx, cognitive.CreateProposalInput{
		Type:         governance.ProposalMemory,
		Payload:      marshal(t, memoryPayload(expID, seeded.eventIDs[0])),
		SourceTaskID: seeded.taskID,
		Actor:        "mcp",
		Metadata:     map[string]string{"submitted_via": "mcp"},
	})
	if err != nil || proposal.Status != governance.ProposalAccepted {
		t.Fatalf("memory proposal = %+v, err = %v", proposal, err)
	}
	want := expID + "," + seeded.eventIDs[0]
	if proposal.Metadata["evidence_refs"] != want {
		t.Errorf("proposal evidence_refs = %q, want %q", proposal.Metadata["evidence_refs"], want)
	}
	memID := proposalEntityID(t, env, proposal.ID, "memory")
	memoryItem, err := env.svc.GetMemory(ctx, memID)
	if err != nil {
		t.Fatalf("get memory: %v", err)
	}
	if memoryItem.Metadata["evidence_refs"] != want {
		t.Errorf("memory evidence_refs = %q, want %q", memoryItem.Metadata["evidence_refs"], want)
	}
	for _, query := range []struct {
		entityType string
		action     string
		entityID   string
	}{
		{"proposal", "proposal.applied", proposal.ID},
		{"memory", "memory.created", memID},
	} {
		var raw string
		if err := env.db.QueryRow(`SELECT metadata FROM audit_logs WHERE entity_type = ? AND action = ? AND entity_id = ?`,
			query.entityType, query.action, query.entityID).Scan(&raw); err != nil {
			t.Fatalf("read audit %s/%s: %v", query.entityType, query.action, err)
		}
		var meta map[string]string
		if err := json.Unmarshal([]byte(raw), &meta); err != nil {
			t.Fatalf("decode audit %s/%s: %v", query.entityType, query.action, err)
		}
		if meta["evidence_refs"] != want {
			t.Errorf("%s/%s evidence_refs = %q, want %q", query.entityType, query.action, meta["evidence_refs"], want)
		}
	}
}
