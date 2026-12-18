package task_test

import (
	"strings"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/task"
)

func TestTaskValidate(t *testing.T) {
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	valid := task.Task{ID: "task-1", AgentID: "agent-1", Title: "Do work", Status: task.StatusActive, StartedAt: start}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid task rejected: %v", err)
	}
	// SessionID is optional.
	if err := (task.Task{ID: "t", AgentID: "a", Title: "x", Status: task.StatusActive, StartedAt: start}).Validate(); err != nil {
		t.Fatalf("task without session should be valid: %v", err)
	}
	before := start.Add(-time.Second)
	cases := []struct {
		name   string
		mutate func(*task.Task)
		want   string
	}{
		{"missing id", func(tk *task.Task) { tk.ID = "" }, "id is required"},
		{"missing agent", func(tk *task.Task) { tk.AgentID = "" }, "agent_id is required"},
		{"missing title", func(tk *task.Task) { tk.Title = " " }, "title is required"},
		{"invalid status", func(tk *task.Task) { tk.Status = "running" }, "unsupported status"},
		{"missing started_at", func(tk *task.Task) { tk.StartedAt = time.Time{} }, "started_at is required"},
		{"completed before started", func(tk *task.Task) { tk.CompletedAt = &before; tk.Status = task.StatusCompleted }, "completed_at must not be before started_at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := valid
			tc.mutate(&tk)
			err := tk.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want contains %q", err, tc.want)
			}
		})
	}
}

func TestTaskStatusHelpers(t *testing.T) {
	for _, s := range []task.Status{task.StatusActive, task.StatusCompleted, task.StatusFailed, task.StatusAborted} {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	if task.StatusActive.Terminal() {
		t.Error("active must not be terminal")
	}
	for _, s := range []task.Status{task.StatusCompleted, task.StatusFailed, task.StatusAborted} {
		if !s.Terminal() {
			t.Errorf("%q should be terminal", s)
		}
	}
	if task.Status("running").Valid() {
		t.Error("running must be invalid")
	}
}

func TestTaskFinishPreservesFirstTerminalState(t *testing.T) {
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	tk := task.Task{ID: "t", AgentID: "a", Title: "x", Status: task.StatusActive, StartedAt: start}

	if tk.Finish(task.StatusActive, start.Add(time.Minute)) {
		t.Error("Finish accepted a non-terminal target status")
	}
	if tk.Status != task.StatusActive {
		t.Errorf("status = %q after rejected finish", tk.Status)
	}

	completedAt := start.Add(2 * time.Minute)
	if !tk.Finish(task.StatusCompleted, completedAt) {
		t.Fatal("Finish rejected completed")
	}
	if tk.Status != task.StatusCompleted || tk.CompletedAt == nil || !tk.CompletedAt.Equal(completedAt) {
		t.Errorf("task after Finish = %+v", tk)
	}

	// A later terminal event must not overwrite the first terminal state.
	if tk.Finish(task.StatusFailed, completedAt.Add(time.Minute)) {
		t.Error("Finish overwrote an existing terminal state")
	}
	if tk.Status != task.StatusCompleted {
		t.Errorf("status = %q, want completed", tk.Status)
	}
	if !tk.CompletedAt.Equal(completedAt) {
		t.Errorf("completed_at = %v, want %v", tk.CompletedAt, completedAt)
	}
}

func TestTaskNormalize(t *testing.T) {
	zone := time.FixedZone("UTC+8", 8*3600)
	start := time.Date(2026, 2, 1, 10, 0, 0, 0, zone)
	completed := start.Add(time.Hour)
	tk := task.Task{StartedAt: start, CompletedAt: &completed}
	tk.Normalize()
	if tk.StartedAt.Location() != time.UTC || tk.StartedAt.Hour() != 2 {
		t.Errorf("started_at not normalized: %v", tk.StartedAt)
	}
	if tk.CompletedAt.Location() != time.UTC || tk.CompletedAt.Hour() != 3 {
		t.Errorf("completed_at not normalized: %v", tk.CompletedAt)
	}
}
