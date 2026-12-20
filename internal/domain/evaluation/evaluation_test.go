package evaluation_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/evaluation"
)

func validExperienceRecord() evaluation.Record {
	at := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	return evaluation.Record{
		ID:               "eval-1",
		Kind:             evaluation.KindExperience,
		TaskID:           "task-1",
		TaskDescription:  "Fix the parser",
		Context:          "parser bug",
		ExperienceID:     "exp-1",
		ObservedBehavior: "reproduced the failure before editing",
		TaskOutcome:      "parser tests pass",
		EvidenceRefs:     []string{"event:evt-1"},
		Conclusion:       evaluation.ConclusionInconclusive,
		CausalStatus:     evaluation.CausalNotEstablished,
		CreatedAt:        at,
	}
}

func validSeedRecord() evaluation.Record {
	at := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	return evaluation.Record{
		ID:               "eval-2",
		Kind:             evaluation.KindSeedContribution,
		TaskID:           "task-2",
		TaskDescription:  "Fix parser regression",
		Context:          "new session",
		SeedID:           "seed-1",
		SeedActivationID: "act-1",
		ObservedBehavior: "checked boundary inputs first",
		TaskOutcome:      "regression fixed",
		EvidenceRefs:     []string{"event:evt-2", "activation:act-1"},
		HasComparison:    true,
		Comparison:       "Task A ran before adoption without the Seed",
		ComparisonTaskID: "task-1",
		Conclusion:       evaluation.ConclusionConsistentWithComparison,
		CausalStatus:     evaluation.CausalNotEstablished,
		CreatedAt:        at,
	}
}

func TestRecordNormalizeDefaultsAndCopy(t *testing.T) {
	loc := time.FixedZone("UTC+2", 7200)
	meta := map[string]string{"k": "v"}
	r := evaluation.Record{
		ID:               " eval-1 ",
		Kind:             " experience ",
		TaskID:           " task-1 ",
		TaskDescription:  " desc ",
		Context:          " ctx ",
		ExperienceID:     " exp-1 ",
		ObservedBehavior: " behavior ",
		TaskOutcome:      " outcome ",
		EvidenceRefs:     []string{" ref ", "ref", "other"},
		CreatedAt:        time.Date(2026, 10, 1, 9, 0, 0, 0, loc),
		Metadata:         meta,
	}
	r.Normalize()
	if r.ID != "eval-1" || r.Kind != evaluation.KindExperience || r.TaskID != "task-1" ||
		r.ExperienceID != "exp-1" || r.TaskOutcome != "outcome" || r.TaskDescription != "desc" ||
		r.Context != "ctx" || r.ObservedBehavior != "behavior" {
		t.Errorf("normalized scalars = %+v", r)
	}
	if len(r.EvidenceRefs) != 2 || r.EvidenceRefs[0] != "ref" || r.EvidenceRefs[1] != "other" {
		t.Errorf("evidence refs = %#v", r.EvidenceRefs)
	}
	if r.Conclusion != evaluation.ConclusionInconclusive {
		t.Errorf("default conclusion = %q, want inconclusive", r.Conclusion)
	}
	if r.CausalStatus != evaluation.CausalNotEstablished {
		t.Errorf("default causal_status = %q, want not_established", r.CausalStatus)
	}
	if r.CreatedAt.Location() != time.UTC {
		t.Errorf("created_at not UTC: %v", r.CreatedAt)
	}
	r.Metadata["k"] = "changed"
	if meta["k"] != "v" {
		t.Error("Normalize shared caller metadata map")
	}
	if err := r.Validate(); err != nil {
		t.Errorf("normalized record invalid: %v", err)
	}
}

func TestRecordValidateKinds(t *testing.T) {
	if err := validExperienceRecord().Validate(); err != nil {
		t.Fatalf("valid experience record rejected: %v", err)
	}
	if err := validSeedRecord().Validate(); err != nil {
		t.Fatalf("valid seed contribution record rejected: %v", err)
	}
	for _, k := range []evaluation.Kind{evaluation.KindExperience, evaluation.KindSeedContribution} {
		if !k.Valid() {
			t.Errorf("kind %q should be valid", k)
		}
	}
	if evaluation.Kind("other").Valid() {
		t.Error("unknown kind accepted")
	}
	for _, c := range []evaluation.Conclusion{
		evaluation.ConclusionInconclusive,
		evaluation.ConclusionNotAttributed,
		evaluation.ConclusionConsistentWithComparison,
		evaluation.ConclusionInconsistentWithComparison,
	} {
		if !c.Valid() {
			t.Errorf("conclusion %q should be valid", c)
		}
	}
	if evaluation.Conclusion("causal").Valid() {
		t.Error("unknown conclusion accepted")
	}
	if evaluation.CausalStatus("proven").Valid() || !evaluation.CausalNotEstablished.Valid() {
		t.Error("causal status validity wrong")
	}
}

func TestRecordValidateRejectsInvalid(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*evaluation.Record)
		wantErr string
	}{
		{"missing id", func(r *evaluation.Record) { r.ID = "" }, "id is required"},
		{"invalid kind", func(r *evaluation.Record) { r.Kind = "other" }, "unsupported kind"},
		{"missing task", func(r *evaluation.Record) { r.TaskID = "" }, "task_id is required"},
		{"missing outcome", func(r *evaluation.Record) { r.TaskOutcome = "" }, "task_outcome is required"},
		{"missing evidence", func(r *evaluation.Record) { r.EvidenceRefs = nil }, "evidence_refs must contain"},
		{"empty evidence", func(r *evaluation.Record) { r.EvidenceRefs = []string{"ok", " "} }, "evidence_refs must not contain empty"},
		{"invalid conclusion", func(r *evaluation.Record) { r.Conclusion = "causal" }, "unsupported conclusion"},
		{"invalid causal status", func(r *evaluation.Record) { r.CausalStatus = "proven" }, "unsupported causal_status"},
		{"experience missing experience", func(r *evaluation.Record) { r.ExperienceID = "" }, "experience_id is required"},
		{"experience with seed", func(r *evaluation.Record) { r.SeedID = "seed-1" }, "must be empty for kind experience"},
		{"experience with activation", func(r *evaluation.Record) { r.SeedActivationID = "act-1" }, "must be empty for kind experience"},
		{"seed missing seed", func(r *evaluation.Record) { *r = validSeedRecord(); r.SeedID = "" }, "seed_id is required"},
		{"seed missing activation", func(r *evaluation.Record) { *r = validSeedRecord(); r.SeedActivationID = "" }, "seed_activation_id is required"},
		{"comparison without detail", func(r *evaluation.Record) {
			*r = validSeedRecord()
			r.Comparison = ""
			r.ComparisonTaskID = ""
		}, "comparison or comparison_task_id is required"},
		{"self comparison", func(r *evaluation.Record) {
			*r = validSeedRecord()
			r.ComparisonTaskID = r.TaskID
		}, "comparison_task_id must differ"},
		{"comparison detail when false", func(r *evaluation.Record) {
			r.HasComparison = false
			r.Comparison = "unexpected"
		}, "must be empty when has_comparison is false"},
		{"comparison task when false", func(r *evaluation.Record) {
			r.HasComparison = false
			r.ComparisonTaskID = "task-1"
		}, "must be empty when has_comparison is false"},
		{"conclusion needs comparison", func(r *evaluation.Record) {
			*r = validSeedRecord()
			r.HasComparison = false
			r.Comparison = ""
			r.ComparisonTaskID = ""
		}, "requires a meaningful comparison"},
		{"inconsistent needs comparison", func(r *evaluation.Record) {
			r.Kind = evaluation.KindSeedContribution
			r.ExperienceID = ""
			r.SeedID = "seed-1"
			r.SeedActivationID = "act-1"
			r.HasComparison = false
			r.Comparison = ""
			r.ComparisonTaskID = ""
			r.Conclusion = evaluation.ConclusionInconsistentWithComparison
		}, "requires a meaningful comparison"},
		{"missing created_at", func(r *evaluation.Record) { r.CreatedAt = time.Time{} }, "created_at is required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := validExperienceRecord()
			tc.mutate(&r)
			err := r.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestRecordValidateReportsAllProblemsAtOnce(t *testing.T) {
	r := evaluation.Record{EvidenceRefs: []string{"ok"}}
	err := r.Validate()
	if err == nil {
		t.Fatal("empty record passed validation")
	}
	for _, want := range []string{
		"id is required", "unsupported kind", "task_id is required",
		"task_outcome is required", "unsupported conclusion", "created_at is required",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %v missing %q", err, want)
		}
	}
}

func TestRecordConservativeDefaults(t *testing.T) {
	r := validSeedRecord()
	r.Conclusion = ""
	r.CausalStatus = ""
	r.Normalize()
	if r.Conclusion != evaluation.ConclusionInconclusive || r.CausalStatus != evaluation.CausalNotEstablished {
		t.Errorf("conservative defaults = %q/%q", r.Conclusion, r.CausalStatus)
	}
	// A seed contribution without comparison can stay inconclusive or not_attributed.
	r.HasComparison = false
	r.Comparison = ""
	r.ComparisonTaskID = ""
	if err := r.Validate(); err != nil {
		t.Errorf("inconclusive seed evaluation without comparison rejected: %v", err)
	}
	r.Conclusion = evaluation.ConclusionNotAttributed
	if err := r.Validate(); err != nil {
		t.Errorf("not_attributed seed evaluation without comparison rejected: %v", err)
	}
}
