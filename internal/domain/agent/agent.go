// Package agent defines the external AI Agent entity. It is provider- and
// storage-independent and contains no integration logic.
package agent

import (
	"fmt"
	"strings"
	"time"
)

// Agent represents an external AI Agent (for example claude-code or codex).
type Agent struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Provider  string            `json:"provider"`
	Version   string            `json:"version"`
	CreatedAt time.Time         `json:"created_at"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// Normalize converts timestamps to UTC.
func (a *Agent) Normalize() {
	a.CreatedAt = a.CreatedAt.UTC()
}

// Validate checks the Agent invariants and reports every problem at once.
func (a Agent) Validate() error {
	var problems []string
	if strings.TrimSpace(a.ID) == "" {
		problems = append(problems, "id is required")
	}
	if strings.TrimSpace(a.Name) == "" {
		problems = append(problems, "name is required")
	}
	if strings.TrimSpace(a.Provider) == "" {
		problems = append(problems, "provider is required")
	}
	if a.CreatedAt.IsZero() {
		problems = append(problems, "created_at is required")
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid agent: %s", strings.Join(problems, "; "))
	}
	return nil
}
