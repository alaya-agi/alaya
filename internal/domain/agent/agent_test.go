package agent_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/agent"
)

func TestAgentValidate(t *testing.T) {
	now := time.Now().UTC()
	valid := agent.Agent{ID: "agent-1", Name: "Claude Code", Provider: "claude-code", Version: "1.0", CreatedAt: now}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid agent rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*agent.Agent)
		want   string
	}{
		{"missing id", func(a *agent.Agent) { a.ID = " " }, "id is required"},
		{"missing name", func(a *agent.Agent) { a.Name = "" }, "name is required"},
		{"missing provider", func(a *agent.Agent) { a.Provider = "" }, "provider is required"},
		{"missing created_at", func(a *agent.Agent) { a.CreatedAt = time.Time{} }, "created_at is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := valid
			tc.mutate(&a)
			err := a.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestAgentNormalize(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	a := agent.Agent{CreatedAt: time.Date(2026, 1, 2, 8, 0, 0, 0, zone)}
	a.Normalize()
	if a.CreatedAt.Location() != time.UTC || a.CreatedAt.Hour() != 0 {
		t.Errorf("created_at not normalized: %v", a.CreatedAt)
	}
}
