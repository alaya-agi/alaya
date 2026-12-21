package cognitive

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/seed"
)

// Governance levels used by the Runtime policy evaluator. The strings are
// stable audit identifiers; changing them changes the meaning of history.
const (
	GovernanceL0 = "L0"
	GovernanceL1 = "L1"
	GovernanceL2 = "L2"
	GovernanceL3 = "L3"
)

const governancePolicyVersion = "governance-revision-v1"

// reservedGovernanceMetadataKeys are assigned only by Runtime governance
// code. Caller- or LLM-supplied metadata carrying these keys is discarded so
// it cannot forge audit decisions or lower a governance level.
var reservedGovernanceMetadataKeys = []string{
	"governance_level",
	"policy_version",
	"decision_reason",
	"evidence_refs",
	"decision_status",
	"proposal_id",
	"actor_role",
	"human_note",
	"decision_note",
}

// Seed high-impact thresholds are deliberately explicit and conservative:
// low-confidence, immature, single-source, cross-context, security/permission,
// or potentially irreversible Seeds require human authorization.
const (
	seedHighImpactMinimumConfidence = 0.4
	seedHighImpactMinimumMaturity   = 0.2
	seedHighImpactMinimumSources    = 2
)

// ErrHumanAuthorizationRequired is returned when a transition is governed at
// L3 and explicit human authorization has not been granted.
var ErrHumanAuthorizationRequired = errors.New("cognitive: human authorization required")

// ErrPrivacyRestricted is returned when a proposal payload contains a
// credential-like key or token and must not be persisted.
var ErrPrivacyRestricted = errors.New("cognitive: proposal payload contains restricted sensitive data")

// governancePolicy is the small trusted Runtime policy used to classify and
// execute cognitive changes. It is not a generic policy engine and is not
// serialized through agent-facing APIs.
type governancePolicy struct {
	requireSeedApproval bool
}

// autoApply returns true when the Runtime is authorized to execute this
// proposal without human review. A permissive global policy alone is never
// enough: an unknown proposal type remains L3 and every proposal must pass
// provenance validation before adoption.
func (p governancePolicy) autoApply(proposal governance.CognitiveProposal) bool {
	if p.requireSeedApproval && proposal.ProposalType == governance.ProposalSeed {
		return false
	}
	return p.classifyProposal(proposal) != GovernanceL3
}

func (p governancePolicy) classifyProposal(proposal governance.CognitiveProposal) string {
	switch proposal.ProposalType {
	case governance.ProposalExperience:
		return GovernanceL0
	case governance.ProposalMemory:
		if payloadContainsProtectedPolicy(proposal.Payload) {
			return GovernanceL3
		}
		return GovernanceL0
	case governance.ProposalKnowledge:
		if payloadContainsProtectedPolicy(proposal.Payload) {
			return GovernanceL3
		}
		return GovernanceL1
	case governance.ProposalSeed:
		level := GovernanceL2
		if p.classifySeedPayload(proposal) == GovernanceL3 {
			level = GovernanceL3
		}
		if p.requireSeedApproval {
			level = GovernanceL3
		}
		return level
	case governance.ProposalEvaluation:
		return GovernanceL0
	default:
		return GovernanceL3
	}
}

// classifySeedPayload derives impact from proposal properties interpreted by
// Runtime code. LLM-supplied metadata cannot lower or raise the level, and
// payload fields can only escalate a Seed to L3. L2 additionally requires
// database-verified provenance at execution time (see verifiedSeedProvenance).
func (p governancePolicy) classifySeedPayload(proposal governance.CognitiveProposal) string {
	view, err := decodeSeedPolicyView(proposal.Payload)
	if err != nil {
		return GovernanceL3
	}
	if view.highImpact() {
		return GovernanceL3
	}
	return GovernanceL2
}

// seedPolicyView holds the Seed payload properties the trusted policy
// evaluates. It is a subset of the strict Seed proposal payload.
type seedPolicyView struct {
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	Disposition         string   `json:"disposition"`
	Applicability       string   `json:"applicability"`
	ExpectedEffect      string   `json:"expected_effect"`
	SourceExperienceIDs []string `json:"source_experience_ids"`
	SourceKnowledgeIDs  []string `json:"source_knowledge_ids"`
	Confidence          float64  `json:"confidence"`
	Maturity            float64  `json:"maturity"`
}

func decodeSeedPolicyView(raw json.RawMessage) (seedPolicyView, error) {
	var view seedPolicyView
	if err := json.Unmarshal(raw, &view); err != nil {
		return seedPolicyView{}, err
	}
	return view, nil
}

// highImpact treats payload properties as escalation signals only: a low
// score, thin declared provenance or high-impact wording makes the Seed L3.
// High declared scores never reduce the level below the default L2 gate.
func (v seedPolicyView) highImpact() bool {
	if v.Confidence < seedHighImpactMinimumConfidence ||
		v.Maturity < seedHighImpactMinimumMaturity ||
		uniqueProvenanceCount(v.SourceExperienceIDs, v.SourceKnowledgeIDs) < seedHighImpactMinimumSources ||
		seedTextHighImpact(v.Name, v.Description, v.Disposition, v.Applicability, v.ExpectedEffect) {
		return true
	}
	return false
}

func (p governancePolicy) classificationReason(level string) string {
	switch level {
	case GovernanceL0:
		return "low-risk reversible runtime maintenance"
	case GovernanceL1:
		return "knowledge validation requirements evaluated by runtime"
	case GovernanceL2:
		return "local low-risk seed evidence requirements satisfied"
	default:
		return "explicit human authorization required by runtime policy"
	}
}

func (p governancePolicy) classifyProposalForAudit(proposal governance.CognitiveProposal) (string, string) {
	level := p.classifyProposal(proposal)
	return level, p.classificationReason(level)
}

func governanceDecisionMetadata(meta map[string]string, level, reason string, evidence []string) {
	if meta == nil {
		return
	}
	sanitizeGovernanceMetadata(meta)
	meta["governance_level"] = level
	meta["policy_version"] = governancePolicyVersion
	meta["decision_reason"] = reason
	if len(evidence) > 0 {
		meta["evidence_refs"] = strings.Join(evidence, ",")
	}
}

func sanitizeGovernanceMetadata(meta map[string]string) {
	if meta == nil {
		return
	}
	for _, key := range reservedGovernanceMetadataKeys {
		delete(meta, key)
	}
}

func setEntityGovernanceMetadata(b *builtEntity, proposalID, level, reason string, evidence []string) {
	if b == nil {
		return
	}
	var meta map[string]string
	switch {
	case b.experience != nil:
		meta = cloneMetadata(b.experience.Metadata)
		b.experience.Metadata = meta
	case b.memory != nil:
		meta = cloneMetadata(b.memory.Metadata)
		b.memory.Metadata = meta
	case b.knowledge != nil:
		meta = cloneMetadata(b.knowledge.Metadata)
		b.knowledge.Metadata = meta
	case b.seed != nil:
		meta = cloneMetadata(b.seed.Metadata)
		b.seed.Metadata = meta
	case b.evaluation != nil:
		meta = cloneMetadata(b.evaluation.Metadata)
		b.evaluation.Metadata = meta
	default:
		return
	}
	governanceDecisionMetadata(meta, level, reason, evidence)
	if proposalID != "" {
		meta["proposal_id"] = proposalID
	}
}

func entityGovernanceMetadata(b builtEntity) map[string]string {
	switch {
	case b.experience != nil:
		return cloneMetadata(b.experience.Metadata)
	case b.memory != nil:
		return cloneMetadata(b.memory.Metadata)
	case b.knowledge != nil:
		return cloneMetadata(b.knowledge.Metadata)
	case b.seed != nil:
		return cloneMetadata(b.seed.Metadata)
	case b.evaluation != nil:
		return cloneMetadata(b.evaluation.Metadata)
	default:
		return map[string]string{}
	}
}

func (p governancePolicy) validateKnowledge(initial knowledge.Status, k knowledge.Knowledge) knowledge.Status {
	if initial == knowledge.StatusRejected || initial == knowledge.StatusDeprecated {
		return initial
	}
	if !knowledgeEvidenceIsSufficient(k) {
		return knowledge.StatusCandidate
	}
	// Runtime validation never self-promotes Knowledge to the strongest
	// "validated" status; explicit validation remains a human review outcome.
	return knowledge.StatusSupported
}

func knowledgeEvidenceIsSufficient(k knowledge.Knowledge) bool {
	return k.Confidence >= 0.7 && len(k.EvidenceRefs) >= 1 && len(k.SourceMemoryIDs) >= 1
}

func (p governancePolicy) seedAdoptionDecision(actor string, current seed.Seed) (string, bool, string) {
	return p.seedAdoptionDecisionAtLevel(actor, current, p.seedLevel(current))
}

func (p governancePolicy) seedAdoptionDecisionAtLevel(actor string, current seed.Seed, level string) (string, bool, string) {
	if current.Status != seed.StatusCandidate {
		return level, false, fmt.Sprintf("seed %s is not candidate (current status %s)", current.ID, current.Status)
	}
	if level == GovernanceL3 {
		if !isHumanActor(actor) {
			return level, false, "explicit human authorization required"
		}
		return level, true, "explicit human authorization granted"
	}
	if !isRuntimeActor(actor) && !isHumanActor(actor) {
		return level, false, "actor identity is required"
	}
	return level, true, "runtime seed policy requirements satisfied"
}

// seedTransitionDecision authorizes Seed rejection and retirement. Human
// actors may always withdraw a Seed; the trusted Runtime actor may withdraw
// only low-risk (L2) Seeds, while L3 Seeds need explicit human authorization.
func (p governancePolicy) seedTransitionDecision(actor string, current seed.Seed) (string, bool, string) {
	return p.seedTransitionDecisionAtLevel(actor, current, p.seedLevel(current))
}

func (p governancePolicy) seedTransitionDecisionAtLevel(actor string, current seed.Seed, level string) (string, bool, string) {
	if isHumanActor(actor) {
		return level, true, "explicit human authorization granted"
	}
	if !isRuntimeActor(actor) {
		return level, false, "actor identity is required"
	}
	if level == GovernanceL3 {
		return level, false, "explicit human authorization required"
	}
	return level, true, "runtime low-risk seed lifecycle policy satisfied"
}

func payloadContainsProtectedPolicy(raw json.RawMessage) bool {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return true
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch item := v.(type) {
		case string:
			text := strings.ToLower(item)
			return strings.Contains(text, "security policy") ||
				strings.Contains(text, "permission policy") ||
				strings.Contains(text, "access control policy") ||
				strings.Contains(text, "governance policy") ||
				strings.Contains(text, "permission boundary")
		case []any:
			for _, child := range item {
				if walk(child) {
					return true
				}
			}
		case map[string]any:
			for _, child := range item {
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	return walk(value)
}

func (p governancePolicy) seedLevel(current seed.Seed) string {
	if p.requireSeedApproval {
		return GovernanceL3
	}
	if current.Confidence < seedHighImpactMinimumConfidence ||
		current.Maturity < seedHighImpactMinimumMaturity ||
		uniqueProvenanceCount(current.SourceExperienceIDs, current.SourceKnowledgeIDs) < seedHighImpactMinimumSources ||
		seedTextHighImpact(current.Name, current.Description, current.Disposition, current.Applicability, current.ExpectedEffect) {
		return GovernanceL3
	}
	return GovernanceL2
}

func uniqueProvenanceCount(groups ...[]string) int {
	seen := make(map[string]struct{})
	for _, group := range groups {
		for _, id := range group {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			seen[id] = struct{}{}
		}
	}
	return len(seen)
}

// seedTextHighImpact scans all human-readable Seed scope/effect text. Terms
// are escalation signals only; "all" is matched as a whole token so ordinary
// words such as "small" or "fallback" do not force L3.
func seedTextHighImpact(values ...string) bool {
	for _, value := range values {
		text := strings.ToLower(value)
		if containsWord(text, "all") ||
			strings.Contains(text, "global") ||
			strings.Contains(text, "security") ||
			strings.Contains(text, "permission") ||
			strings.Contains(text, "irreversible") {
			return true
		}
	}
	return false
}

func containsWord(text, word string) bool {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, field := range fields {
		if field == word {
			return true
		}
	}
	return false
}

// nonHumanActorMarkers are actor names or name prefixes that identify a
// machine actor. Actor identity is an authorization and audit signal; ALAYA
// is local-first and has no authentication provider.
var nonHumanActorMarkers = []string{
	"llm", "mcp", "agent", "runtime", "system", "assistant", "bot", "model",
	"codex", "claude", "gpt", "chatgpt", "openai", "anthropic", "gemini",
	"deepseek", "copilot", "llama", "ai",
}

func isHumanActor(actor string) bool {
	value := strings.ToLower(strings.TrimSpace(actor))
	if value == "" {
		return false
	}
	for _, marker := range nonHumanActorMarkers {
		if value == marker ||
			strings.HasPrefix(value, marker+":") ||
			strings.HasPrefix(value, marker+"-") ||
			strings.HasPrefix(value, marker+"_") ||
			strings.HasPrefix(value, marker+"/") {
			return false
		}
	}
	return true
}

func governanceDecisionReason(level string, passed bool) string {
	if passed {
		return fmt.Sprintf("runtime policy %s level %s requirements passed", governancePolicyVersion, level)
	}
	return fmt.Sprintf("runtime policy %s level %s requirements not satisfied", governancePolicyVersion, level)
}

func authorizationDecisionReason(authorized bool) string {
	if authorized {
		return "explicit human authorization granted"
	}
	return "explicit human authorization required"
}

func isRuntimeActor(actor string) bool {
	return strings.ToLower(strings.TrimSpace(actor)) == "runtime"
}

// entityEvidenceRefs collects the evidence and provenance identifiers carried
// by a built entity so governance transitions and audit rows can reference
// them even when the caller supplied no proposal-level evidence_refs.
func entityEvidenceRefs(b builtEntity) []string {
	var refs []string
	switch {
	case b.experience != nil:
		refs = append(refs, b.experience.EvidenceRefs...)
		refs = append(refs, b.experience.SourceEventIDs...)
	case b.memory != nil:
		refs = append(refs, b.memory.SourceExperienceIDs...)
		refs = append(refs, b.memory.SourceEventIDs...)
	case b.knowledge != nil:
		refs = append(refs, b.knowledge.EvidenceRefs...)
		refs = append(refs, b.knowledge.SourceMemoryIDs...)
	case b.seed != nil:
		refs = append(refs, b.seed.SourceExperienceIDs...)
		refs = append(refs, b.seed.SourceKnowledgeIDs...)
	case b.evaluation != nil:
		refs = append(refs, b.evaluation.EvidenceRefs...)
	}
	return refs
}

func mergeEvidenceRefs(base []string, extra ...string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, group := range [][]string{base, extra} {
		for _, ref := range group {
			ref = strings.TrimSpace(ref)
			if ref == "" {
				continue
			}
			if _, ok := seen[ref]; ok {
				continue
			}
			seen[ref] = struct{}{}
			out = append(out, ref)
		}
	}
	return out
}

// proposalGovernanceEvidence returns the evidence references already stamped
// on a stored proposal (falling back to its proposal-level refs). It lets
// later human review reuse the evidence captured at proposal creation without
// rebuilding the entity.
func proposalGovernanceEvidence(p governance.CognitiveProposal) []string {
	raw := strings.TrimSpace(p.Metadata["evidence_refs"])
	if raw == "" {
		return append([]string(nil), p.EvidenceRefs...)
	}
	parts := strings.Split(raw, ",")
	refs := make([]string, 0, len(parts))
	for _, part := range parts {
		if ref := strings.TrimSpace(part); ref != "" {
			refs = append(refs, ref)
		}
	}
	return mergeEvidenceRefs(refs, p.EvidenceRefs...)
}
