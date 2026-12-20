package memory_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/memory"
)

func validMemory() memory.Memory {
	at := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	return memory.Memory{
		ID:                  "mem-1",
		Type:                memory.TypeEpisodic,
		Content:             "The parser failed on escaped quotes.",
		Summary:             "Quote escaping bug",
		SourceExperienceIDs: []string{"exp-1", "exp-2"},
		SourceEventIDs:      []string{"evt-1"},
		Tags:                []string{"parser", "bug"},
		Status:              memory.StatusActive,
		CreatedAt:           at,
		UpdatedAt:           at,
	}
}

func TestMemoryValidate(t *testing.T) {
	if err := validMemory().Validate(); err != nil {
		t.Fatalf("valid memory rejected: %v", err)
	}
	if !memory.TypeEpisodic.Valid() || !memory.TypeSemantic.Valid() || !memory.TypeProcedural.Valid() || memory.Type("x").Valid() {
		t.Error("memory type validity mismatch")
	}
	if !memory.StatusActive.Valid() || !memory.StatusSuperseded.Valid() || !memory.StatusArchived.Valid() || memory.Status("x").Valid() {
		t.Error("memory status validity mismatch")
	}

	tests := []struct {
		name    string
		mutate  func(*memory.Memory)
		wantErr string
	}{
		{"missing id", func(m *memory.Memory) { m.ID = "" }, "id is required"},
		{"invalid type", func(m *memory.Memory) { m.Type = "working" }, "unsupported memory_type"},
		{"missing content", func(m *memory.Memory) { m.Content = " " }, "content is required"},
		{"invalid status", func(m *memory.Memory) { m.Status = "deleted" }, "unsupported status"},
		{"missing source experience", func(m *memory.Memory) { m.SourceExperienceIDs = nil }, "source_experience_ids must contain at least one experience id"},
		{"empty source experience", func(m *memory.Memory) { m.SourceExperienceIDs = []string{""} }, "source_experience_ids must not contain empty values"},
		{"empty source event", func(m *memory.Memory) { m.SourceEventIDs = []string{""} }, "source_event_ids must not contain empty values"},
		{"empty tag", func(m *memory.Memory) { m.Tags = []string{""} }, "tags must not contain empty values"},
		{"missing created_at", func(m *memory.Memory) { m.CreatedAt = time.Time{} }, "created_at is required"},
		{"missing updated_at", func(m *memory.Memory) { m.UpdatedAt = time.Time{} }, "updated_at is required"},
		{"updated before created", func(m *memory.Memory) { m.UpdatedAt = m.CreatedAt.Add(-time.Second) }, "updated_at must not be before created_at"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := validMemory()
			tc.mutate(&m)
			err := m.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestMemoryNormalize(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*3600)
	m := memory.Memory{
		ID:                  " mem-1 ",
		Type:                " episodic ",
		Content:             "  content  ",
		Summary:             " summary ",
		SourceExperienceIDs: []string{" exp-1 ", "exp-1", "exp-2"},
		SourceEventIDs:      []string{" evt-1 ", "evt-1"},
		Tags:                []string{" tag ", "tag", "other"},
		Status:              " active ",
		CreatedAt:           time.Date(2026, 3, 2, 17, 0, 0, 0, loc),
		UpdatedAt:           time.Date(2026, 3, 2, 18, 0, 0, 0, loc),
	}
	m.Normalize()
	if m.ID != "mem-1" || m.Type != memory.TypeEpisodic || m.Content != "content" || m.Summary != "summary" || m.Status != memory.StatusActive {
		t.Errorf("scalars not normalized: %+v", m)
	}
	if len(m.SourceExperienceIDs) != 2 || m.SourceExperienceIDs[0] != "exp-1" || m.SourceExperienceIDs[1] != "exp-2" {
		t.Errorf("source experiences = %#v", m.SourceExperienceIDs)
	}
	if len(m.SourceEventIDs) != 1 || len(m.Tags) != 2 {
		t.Errorf("events = %#v tags = %#v", m.SourceEventIDs, m.Tags)
	}
	if m.CreatedAt.Location() != time.UTC || m.UpdatedAt.Location() != time.UTC {
		t.Errorf("timestamps not UTC: %v %v", m.CreatedAt, m.UpdatedAt)
	}
}
