package experience_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/experience"
)

func validExperience() experience.Experience {
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	return experience.Experience{
		ID:             "exp-1",
		TaskID:         "task-1",
		Summary:        "Fixed the failing test",
		Situation:      "CI failed on the parser test",
		Actions:        []string{"reproduced", "fixed parser"},
		Outcome:        "tests pass",
		Lessons:        []string{"check edge cases first"},
		EvidenceRefs:   []string{"event:evt-1"},
		SourceEventIDs: []string{"evt-1", "evt-2"},
		Confidence:     0.8,
		CreatedAt:      at,
		UpdatedAt:      at,
		Metadata:       map[string]string{"origin": "test"},
	}
}

func TestExperienceValidate(t *testing.T) {
	if err := validExperience().Validate(); err != nil {
		t.Fatalf("valid experience rejected: %v", err)
	}

	tests := []struct {
		name    string
		mutate  func(*experience.Experience)
		wantErr string
	}{
		{"missing id", func(e *experience.Experience) { e.ID = " " }, "id is required"},
		{"missing task", func(e *experience.Experience) { e.TaskID = "" }, "task_id is required"},
		{"missing summary", func(e *experience.Experience) { e.Summary = "" }, "summary is required"},
		{"missing source events", func(e *experience.Experience) { e.SourceEventIDs = nil }, "source_event_ids must contain at least one event id"},
		{"empty source event", func(e *experience.Experience) { e.SourceEventIDs = []string{"evt-1", ""} }, "source_event_ids must not contain empty values"},
		{"confidence too high", func(e *experience.Experience) { e.Confidence = 1.1 }, "confidence must be between 0 and 1"},
		{"confidence negative", func(e *experience.Experience) { e.Confidence = -0.1 }, "confidence must be between 0 and 1"},
		{"confidence NaN", func(e *experience.Experience) { e.Confidence = math.NaN() }, "confidence must be between 0 and 1"},
		{"empty evidence ref", func(e *experience.Experience) { e.EvidenceRefs = []string{" "} }, "evidence_refs must not contain empty values"},
		{"empty action", func(e *experience.Experience) { e.Actions = []string{""} }, "actions must not contain empty values"},
		{"empty lesson", func(e *experience.Experience) { e.Lessons = []string{""} }, "lessons must not contain empty values"},
		{"missing created_at", func(e *experience.Experience) { e.CreatedAt = time.Time{} }, "created_at is required"},
		{"missing updated_at", func(e *experience.Experience) { e.UpdatedAt = time.Time{} }, "updated_at is required"},
		{"updated before created", func(e *experience.Experience) { e.UpdatedAt = e.CreatedAt.Add(-time.Second) }, "updated_at must not be before created_at"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := validExperience()
			tc.mutate(&e)
			err := e.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestExperienceValidateReportsAllProblems(t *testing.T) {
	err := experience.Experience{}.Validate()
	if err == nil {
		t.Fatal("zero experience accepted")
	}
	for _, want := range []string{"id is required", "task_id is required", "summary is required", "source_event_ids must contain", "created_at is required", "updated_at is required"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestExperienceNormalize(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	e := experience.Experience{
		ID:             " exp-1 ",
		TaskID:         " task-1 ",
		Summary:        "  did work  ",
		Actions:        []string{" a ", "b", "a", " "},
		Lessons:        []string{" l1 ", "l1"},
		EvidenceRefs:   []string{" ref ", "ref"},
		SourceEventIDs: []string{" evt-2 ", "evt-1", "evt-2"},
		CreatedAt:      time.Date(2026, 3, 1, 18, 0, 0, 0, loc),
		UpdatedAt:      time.Date(2026, 3, 1, 19, 0, 0, 0, loc),
	}
	e.Normalize()
	if e.ID != "exp-1" || e.TaskID != "task-1" || e.Summary != "did work" {
		t.Errorf("scalars not normalized: %+v", e)
	}
	if len(e.Actions) != 3 || e.Actions[0] != "a" || e.Actions[2] != "" {
		t.Errorf("actions = %#v", e.Actions)
	}
	if len(e.Lessons) != 1 || e.Lessons[0] != "l1" {
		t.Errorf("lessons = %#v", e.Lessons)
	}
	if len(e.EvidenceRefs) != 1 || e.EvidenceRefs[0] != "ref" {
		t.Errorf("evidence_refs = %#v", e.EvidenceRefs)
	}
	if len(e.SourceEventIDs) != 2 || e.SourceEventIDs[0] != "evt-2" || e.SourceEventIDs[1] != "evt-1" {
		t.Errorf("source_event_ids = %#v", e.SourceEventIDs)
	}
	if e.CreatedAt.Location() != time.UTC || e.UpdatedAt.Location() != time.UTC {
		t.Errorf("timestamps not UTC: %v %v", e.CreatedAt, e.UpdatedAt)
	}
	if !e.CreatedAt.Equal(time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("created_at = %v", e.CreatedAt)
	}
}
