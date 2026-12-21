package cognitive_test

import (
	"context"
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

func TestLLMCannotApproveRuntimeProposal(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t)
	seeded := env.seedTask()
	proposal := env.createProposal(governance.ProposalExperience, experiencePayload(seeded.taskID, seeded.eventIDs), seeded.taskID)

	_, err := env.svc.ApproveProposal(ctx, proposal.ID, cognitive.ReviewOptions{Actor: "llm"})
	if err == nil {
		t.Fatal("LLM approval unexpectedly succeeded")
	}
	stored, err := env.svc.GetProposal(ctx, proposal.ID)
	if err != nil || stored.Status != governance.ProposalAccepted {
		t.Fatalf("stored proposal = %+v, err = %v", stored, err)
	}
	if n := env.count("experiences"); n != 1 {
		t.Fatalf("experiences = %d, want 1", n)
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
	seedProposal := env.createProposal(governance.ProposalSeed, seedPayload(experienceEntityID, knowledgeEntityID), seeded.taskID)
	if seedProposal.Status != governance.ProposalAccepted {
		t.Fatalf("seed proposal = %+v", seedProposal)
	}

	seedEntityID := proposalEntityID(t, env, seedProposal.ID, "seed")
	if _, err := env.svc.AdoptSeed(ctx, seedEntityID, cognitive.ReviewOptions{Actor: "llm"}); err == nil {
		t.Fatal("LLM seed adoption unexpectedly succeeded")
	}
	detail, err := env.svc.InspectSeed(ctx, seedEntityID)
	if err != nil || detail.Seed.Status != seed.StatusActive {
		t.Fatalf("seed after failed LLM adoption = %+v, err = %v", detail.Seed, err)
	}
	for _, record := range detail.Transitions {
		if record.Metadata["governance_level"] != cognitive.GovernanceL2 || record.Metadata["policy_version"] == "" {
			t.Fatalf("transition = %+v", record)
		}
	}
	for _, record := range detail.AuditLogs {
		if record.Metadata["governance_level"] != cognitive.GovernanceL2 || record.Metadata["policy_version"] == "" {
			t.Fatalf("audit = %+v", record)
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
	validPayload := knowledgePayload(memID)
	validPayload["title"] = "Parser validated claim"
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
		proposal.Metadata["evidence_refs"] != "event:"+seeded.eventIDs[0] ||
		proposal.Metadata["decision_status"] != "auto_applied" ||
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
		item.Metadata["evidence_refs"] != "event:"+seeded.eventIDs[0] ||
		item.Metadata["decision_status"] != "" ||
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
			tr.Metadata["evidence_refs"] != "experience:"+expID {
			t.Errorf("seed adoption transition[%d] = %+v", i, tr)
		}
	}
	for i, audit := range lowDetail.AuditLogs {
		if audit.Metadata["governance_level"] != cognitive.GovernanceL2 ||
			audit.Metadata["evidence_refs"] != "experience:"+expID {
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
		lastTransition.Metadata["evidence_refs"] != "experience:"+expID {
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
