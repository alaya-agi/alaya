package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/alaya-agi/alaya/internal/application/lifecycle"
	"github.com/alaya-agi/alaya/internal/domain/task"
	"github.com/spf13/cobra"
)

func taskStatus(value string) task.Status {
	return task.Status(strings.TrimSpace(value))
}

// withQueryRuntime opens the existing database, runs fn with the lifecycle
// query service and closes the runtime deterministically.
func (e *env) withQueryRuntime(ctx context.Context, fn func(*lifecycle.QueryService) error) error {
	rt, err := e.openExistingRuntime(ctx)
	if err != nil {
		return err
	}
	q, err := rt.LifecycleQueries()
	if err != nil {
		_ = rt.Close()
		return err
	}
	runErr := fn(q)
	closeErr := rt.Close()
	if runErr != nil {
		return runErr
	}
	return closeErr
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func newTabWriter(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func formatCLITime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func formatCLIOptionalTime(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return formatCLITime(*t)
}

func newAgentCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Inspect agents registered from lifecycle events",
	}
	cmd.AddCommand(newAgentListCmd(e))
	return cmd
}

func newAgentListCmd(e *env) *cobra.Command {
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List agents",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withQueryRuntime(cmd.Context(), func(q *lifecycle.QueryService) error {
				items, err := q.ListAgents(cmd.Context(), limit)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No agents found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tNAME\tPROVIDER\tVERSION\tCREATED_AT")
				for _, a := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
						a.ID, a.Name, a.Provider, dashIfEmpty(a.Version), formatCLITime(a.CreatedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of agents to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newSessionCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "session",
		Short: "Inspect agent sessions",
	}
	cmd.AddCommand(newSessionListCmd(e))
	return cmd
}

func newSessionListCmd(e *env) *cobra.Command {
	var limit int
	var agentID string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withQueryRuntime(cmd.Context(), func(q *lifecycle.QueryService) error {
				items, err := q.ListSessions(cmd.Context(), lifecycle.SessionFilter{
					AgentID: agentID,
					Limit:   limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No sessions found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tAGENT\tSTATUS\tSTARTED_AT\tENDED_AT")
				for _, s := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
						s.ID, s.AgentID, string(s.Status), formatCLITime(s.StartedAt), formatCLIOptionalTime(s.EndedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&agentID, "agent", "", "filter by agent ID")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of sessions to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newTaskCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Inspect correlated tasks",
	}
	cmd.AddCommand(newTaskListCmd(e))
	return cmd
}

func newTaskListCmd(e *env) *cobra.Command {
	var limit int
	var agentID, sessionID, status string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List tasks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withQueryRuntime(cmd.Context(), func(q *lifecycle.QueryService) error {
				items, err := q.ListTasks(cmd.Context(), lifecycle.TaskFilter{
					AgentID:   agentID,
					SessionID: sessionID,
					Status:    taskStatus(status),
					Limit:     limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No tasks found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tSESSION\tAGENT\tSTATUS\tTITLE\tSTARTED_AT\tCOMPLETED_AT")
				for _, t := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
						t.ID, dashIfEmpty(t.SessionID), t.AgentID, string(t.Status), t.Title,
						formatCLITime(t.StartedAt), formatCLIOptionalTime(t.CompletedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&agentID, "agent", "", "filter by agent ID")
	cmd.Flags().StringVar(&sessionID, "session", "", "filter by session ID")
	cmd.Flags().StringVar(&status, "status", "", "filter by status (active, completed, failed, aborted)")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of tasks to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newEventCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "event",
		Short: "Inspect lifecycle events",
	}
	cmd.AddCommand(newEventListCmd(e))
	return cmd
}

func newEventListCmd(e *env) *cobra.Command {
	var limit int
	var agentID, sessionID, taskID, eventType, correlationID string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List lifecycle events, most recent first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withQueryRuntime(cmd.Context(), func(q *lifecycle.QueryService) error {
				items, err := q.ListEvents(cmd.Context(), lifecycle.EventFilter{
					AgentID:       agentID,
					SessionID:     sessionID,
					TaskID:        taskID,
					EventType:     eventType,
					CorrelationID: correlationID,
					Limit:         limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No events found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tTYPE\tAGENT\tSESSION\tTASK\tRELIABILITY\tOCCURRED_AT")
				for _, ev := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
						ev.ID, string(ev.EventType), ev.AgentID, dashIfEmpty(ev.SessionID), dashIfEmpty(ev.TaskID),
						string(ev.Reliability), formatCLITime(ev.OccurredAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&agentID, "agent", "", "filter by agent ID")
	cmd.Flags().StringVar(&sessionID, "session", "", "filter by session ID")
	cmd.Flags().StringVar(&taskID, "task", "", "filter by task ID")
	cmd.Flags().StringVar(&eventType, "type", "", "filter by event type")
	cmd.Flags().StringVar(&correlationID, "correlation", "", "filter by correlation ID")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of events to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}
