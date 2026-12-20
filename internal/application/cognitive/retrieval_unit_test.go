package cognitive

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/memory"
)

var memForTest = memory.Memory{
	ID:                  "mem-1",
	Type:                memory.TypeEpisodic,
	Content:             "Parser failed on unquoted values",
	Summary:             "",
	SourceExperienceIDs: []string{"exp-1"},
	Tags:                []string{"parser"},
	Status:              memory.StatusActive,
	CreatedAt:           time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC),
	UpdatedAt:           time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC),
}

func TestQueryUnits(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"english punctuation", "Fix JSON parser, bug!", []string{"fix", "json", "parser", "bug"}},
		{"cjk bigrams", "修复数据库迁移问题", []string{"修复", "复数", "数据", "据库", "库迁", "迁移", "移问", "问题"}},
		{"mixed cjk and ascii", "修复JSON解析 v2", []string{"修复", "json", "解析", "v2"}},
		{"single han rune", "库", []string{"库"}},
		{"dedupe preserves order", "parser PARSER parser bug", []string{"parser", "bug"}},
		{"repeated cjk deduped", "数据库数据库", []string{"数据", "据库", "库数"}},
		{"punctuation only", "!!! --- ...", nil},
		{"empty", "   ", nil},
		{"numbers and words", "v2 parser 100%", []string{"v2", "parser", "100"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := queryUnits(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("queryUnits(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
		})
	}
}

func TestApplicabilityTerms(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"empty", "   ", nil},
		{"comma and semicolon", "数据库, 解析；parser | code", []string{"数据库", "解析", "parser", "code"}},
		{"whitespace and dedupe", "Parser  parser\tJSON", []string{"parser", "json"}},
		{"symbols split", "edit/code+review", []string{"edit", "code", "review"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := applicabilityTerms(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("applicabilityTerms(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
		})
	}
}

func TestRelevanceFormulas(t *testing.T) {
	// Single-unit query present as a phrase in content: 0.8*1 + 0.2 = 1.0.
	if got := memoryRelevance(memForTest, "parser", queryUnits("parser"), nil); got != 1.0 {
		t.Errorf("phrase relevance = %v, want 1.0", got)
	}
	// Two units, one matched: 0.8*0.5 = 0.4; phrase absent.
	if got := memoryRelevance(memForTest, "parser missing", queryUnits("parser missing"), nil); got != 0.4 {
		t.Errorf("partial relevance = %v, want 0.4", got)
	}
	// Exact ID short-circuits.
	if got := memoryRelevance(memForTest, "", nil, map[string]struct{}{"mem-1": {}}); got != 1.0 {
		t.Errorf("exact id relevance = %v, want 1.0", got)
	}
	// Tag-only retrieval base score.
	if got := memoryRelevance(memForTest, "", nil, nil); got != 0.8 {
		t.Errorf("tag-only relevance = %v, want 0.8", got)
	}
}

func TestNormalizeContextRequest(t *testing.T) {
	if _, err := normalizeContextRequest(ContextRequest{}); err == nil || !strings.Contains(err.Error(), "task_id is required") {
		t.Errorf("missing task error = %v", err)
	}
	if _, err := normalizeContextRequest(ContextRequest{TaskID: " t "}); err == nil || !strings.Contains(err.Error(), "task_description is required") {
		t.Errorf("missing description error = %v", err)
	}
	got, err := normalizeContextRequest(ContextRequest{
		TaskID:          " task-1 ",
		TaskDescription: " desc ",
		WorkingContext:  " ctx ",
		AgentID:         " agent ",
		SessionID:       " session ",
	})
	if err != nil {
		t.Fatalf("normalize defaults: %v", err)
	}
	if got.TaskID != "task-1" || got.TaskDescription != "desc" || got.WorkingContext != "ctx" || got.AgentID != "agent" || got.SessionID != "session" {
		t.Errorf("trimmed request = %+v", got)
	}
	if got.MemoryLimit != contextDefaultMemoryLimit || got.KnowledgeLimit != contextDefaultKnowledgeLimit ||
		got.SeedLimit != contextDefaultSeedLimit || got.MaxChars != contextDefaultMaxChars {
		t.Errorf("default limits = %+v", got)
	}
	got, err = normalizeContextRequest(ContextRequest{
		TaskID:          "task-1",
		TaskDescription: "desc",
		MemoryLimit:     99,
		KnowledgeLimit:  -5,
		SeedLimit:       50,
		MaxChars:        999999,
	})
	if err != nil {
		t.Fatalf("normalize clamps: %v", err)
	}
	if got.MemoryLimit != contextMaxSectionLimit || got.KnowledgeLimit != contextDefaultKnowledgeLimit ||
		got.SeedLimit != 50 || got.MaxChars != contextMaxCharsLimit {
		t.Errorf("clamped limits = %+v", got)
	}
}
