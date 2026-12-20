package activation_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/activation"
)

func validActivation() activation.Activation {
	return activation.Activation{
		ID:              "act-1",
		SeedID:          "seed-1",
		TaskID:          "task-1",
		Relevance:       0.7,
		Activation:      0.42,
		Rationale:       "applicability matched 1/1 terms",
		TaskDescription: "fix parser bug",
		CreatedAt:       time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC),
		Metadata:        map[string]string{"source": "test"},
	}
}

func TestActivationNormalizeAndValidate(t *testing.T) {
	a := activation.Activation{
		ID:              " act-1 ",
		SeedID:          " seed-1 ",
		TaskID:          " task-1 ",
		AgentID:         " agent-1 ",
		SessionID:       " session-1 ",
		Relevance:       0.5,
		Activation:      0.25,
		Rationale:       " rationale ",
		TaskDescription: " description ",
		Context:         " context ",
		CreatedAt:       time.Date(2026, 7, 1, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600)),
	}
	a.Normalize()
	if a.ID != "act-1" || a.SeedID != "seed-1" || a.TaskID != "task-1" || a.AgentID != "agent-1" ||
		a.SessionID != "session-1" || a.Rationale != "rationale" || a.TaskDescription != "description" ||
		a.Context != "context" {
		t.Errorf("normalized activation = %+v", a)
	}
	loc := a.CreatedAt.Location()
	if loc != time.UTC || a.CreatedAt.Hour() != 2 {
		t.Errorf("created_at = %v (loc %v), want 2026-07-01T02:00:00Z", a.CreatedAt, loc)
	}
	if err := a.Validate(); err != nil {
		t.Errorf("valid activation rejected: %v", err)
	}
}

func TestActivationValidateReportsAllProblems(t *testing.T) {
	a := activation.Activation{Relevance: math.NaN(), Activation: 1.2}
	err := a.Validate()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{
		"id is required",
		"seed_id is required",
		"task_id is required",
		"relevance must be between 0 and 1",
		"activation must be between 0 and 1",
		"created_at is required",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err.Error(), want)
		}
	}
}

func TestActivationScoreBounds(t *testing.T) {
	cases := []struct {
		name string
		mod  func(*activation.Activation)
		ok   bool
	}{
		{"zero scores", func(a *activation.Activation) { a.Relevance, a.Activation = 0, 0 }, true},
		{"one scores", func(a *activation.Activation) { a.Relevance, a.Activation = 1, 1 }, true},
		{"negative relevance", func(a *activation.Activation) { a.Relevance = -0.01 }, false},
		{"activation above one", func(a *activation.Activation) { a.Activation = 1.01 }, false},
		{"inf activation", func(a *activation.Activation) { a.Activation = math.Inf(1) }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := validActivation()
			tc.mod(&a)
			err := a.Validate()
			if tc.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestActivationNormalizeCopiesMetadata(t *testing.T) {
	a := validActivation()
	src := a.Metadata
	a.Normalize()
	if len(a.Metadata) != 1 || a.Metadata["source"] != "test" {
		t.Fatalf("normalized metadata = %v", a.Metadata)
	}
	src["source"] = "mutated"
	src["extra"] = "x"
	if len(a.Metadata) != 1 || a.Metadata["source"] != "test" {
		t.Errorf("normalized metadata aliases caller map: %v", a.Metadata)
	}
}
