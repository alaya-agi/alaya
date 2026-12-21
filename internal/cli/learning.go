package cli

import (
	"fmt"
	"strings"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/evaluation"
	"github.com/spf13/cobra"
)

func newSeedAdoptCmd(e *env) *cobra.Command {
	var actor, note string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "adopt <id>",
		Short: "Explicitly adopt a candidate Seed as a human reviewer (candidate -> validated -> active)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				detail, err := svc.AdoptSeed(cmd.Context(), args[0], cognitive.ReviewOptions{Actor: actor, Note: note})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), detail)
				}
				s := detail.Seed
				_, err = fmt.Fprintf(e.out(), "Seed adopted\n  id: %s\n  name: %s\n  status: %s\n  actor: %s\n  updated_at: %s\n",
					s.ID, s.Name, s.Status, actorOrDefaultCLI(actor), formatCLITime(s.UpdatedAt))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "cli", "human reviewer identity recorded in transitions and audit logs")
	cmd.Flags().StringVar(&note, "note", "", "optional adoption note recorded in transitions and audit logs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newSeedRejectCmd(e *env) *cobra.Command {
	var actor, note string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "reject <id>",
		Short: "Reject a candidate Seed (candidate -> deprecated) without activating it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				detail, err := svc.RejectSeed(cmd.Context(), args[0], cognitive.ReviewOptions{Actor: actor, Note: note})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), detail)
				}
				s := detail.Seed
				_, err = fmt.Fprintf(e.out(), "Seed rejected\n  id: %s\n  name: %s\n  status: %s\n  actor: %s\n  updated_at: %s\n",
					s.ID, s.Name, s.Status, actorOrDefaultCLI(actor), formatCLITime(s.UpdatedAt))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "cli", "actor identity recorded in transitions and audit logs; L3 requires a human")
	cmd.Flags().StringVar(&note, "note", "", "optional rejection note recorded in transitions and audit logs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newSeedRetireCmd(e *env) *cobra.Command {
	var actor, note string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "retire <id>",
		Short: "Retire a Seed as a human or authorized Runtime L2 actor (retired is terminal)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				detail, err := svc.RetireSeed(cmd.Context(), args[0], cognitive.ReviewOptions{Actor: actor, Note: note})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), detail)
				}
				s := detail.Seed
				_, err = fmt.Fprintf(e.out(), "Seed retired\n  id: %s\n  name: %s\n  status: %s\n  actor: %s\n  updated_at: %s\n",
					s.ID, s.Name, s.Status, actorOrDefaultCLI(actor), formatCLITime(s.UpdatedAt))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "cli", "actor identity recorded in transitions and audit logs; L3 requires a human")
	cmd.Flags().StringVar(&note, "note", "", "optional retirement note recorded in transitions and audit logs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func actorOrDefaultCLI(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "system"
	}
	return actor
}

func newEvaluationCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "evaluation",
		Short: "Inspect evaluation records",
	}
	cmd.AddCommand(newEvaluationListCmd(e), newEvaluationInspectCmd(e))
	return cmd
}

func newEvaluationListCmd(e *env) *cobra.Command {
	var taskID, experienceID, seedID, activationID, kind string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List evaluation records (newest first)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				items, err := svc.ListEvaluations(cmd.Context(), cognitive.EvaluationFilter{
					TaskID:           taskID,
					ExperienceID:     experienceID,
					SeedID:           seedID,
					SeedActivationID: activationID,
					Kind:             evaluation.Kind(kind),
					Limit:            limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No evaluations found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tKIND\tTASK\tEXPERIENCE\tSEED\tACTIVATION\tCOMPARISON\tCONCLUSION\tCREATED_AT")
				for _, r := range items {
					comparison := "no"
					if r.HasComparison {
						comparison = "yes"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
						r.ID, r.Kind, r.TaskID, dashIfEmpty(r.ExperienceID), dashIfEmpty(r.SeedID),
						dashIfEmpty(r.SeedActivationID), comparison, r.Conclusion, formatCLITime(r.CreatedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&taskID, "task", "", "filter by task ID")
	cmd.Flags().StringVar(&experienceID, "experience", "", "filter by Experience ID")
	cmd.Flags().StringVar(&seedID, "seed", "", "filter by Seed ID")
	cmd.Flags().StringVar(&activationID, "activation", "", "filter by Seed activation ID")
	cmd.Flags().StringVar(&kind, "kind", "", "filter by kind (experience, seed_contribution)")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of evaluations to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newEvaluationInspectCmd(e *env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "inspect <id>",
		Short: "Inspect an evaluation record with its transitions and audit history",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				detail, err := svc.InspectEvaluation(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), detail)
				}
				r := detail.Evaluation
				fmt.Fprintf(e.out(), "Evaluation %s\n", r.ID)
				fmt.Fprintf(e.out(), "  kind:                    %s\n", r.Kind)
				fmt.Fprintf(e.out(), "  task_id:                 %s\n", r.TaskID)
				fmt.Fprintf(e.out(), "  task_description:        %s\n", dashIfEmpty(r.TaskDescription))
				fmt.Fprintf(e.out(), "  context:                 %s\n", dashIfEmpty(r.Context))
				fmt.Fprintf(e.out(), "  experience_id:           %s\n", dashIfEmpty(r.ExperienceID))
				fmt.Fprintf(e.out(), "  seed_id:                 %s\n", dashIfEmpty(r.SeedID))
				fmt.Fprintf(e.out(), "  seed_activation_id:      %s\n", dashIfEmpty(r.SeedActivationID))
				fmt.Fprintf(e.out(), "  observed_behavior:       %s\n", dashIfEmpty(r.ObservedBehavior))
				fmt.Fprintf(e.out(), "  task_outcome:            %s\n", r.TaskOutcome)
				fmt.Fprintf(e.out(), "  evidence_refs:           %s\n", dashIfEmpty(strings.Join(r.EvidenceRefs, ", ")))
				fmt.Fprintf(e.out(), "  has_comparison:          %t\n", r.HasComparison)
				fmt.Fprintf(e.out(), "  comparison:              %s\n", dashIfEmpty(r.Comparison))
				fmt.Fprintf(e.out(), "  comparison_task_id:      %s\n", dashIfEmpty(r.ComparisonTaskID))
				fmt.Fprintf(e.out(), "  conclusion:              %s\n", r.Conclusion)
				fmt.Fprintf(e.out(), "  causal_status:           %s\n", r.CausalStatus)
				fmt.Fprintf(e.out(), "  created_at:              %s\n", formatCLITime(r.CreatedAt))

				fmt.Fprintln(e.out(), "Transitions:")
				if len(detail.Transitions) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				} else {
					tw := newTabWriter(e.out())
					fmt.Fprintln(tw, "  FROM\tTO\tTRIGGER\tACTOR\tREASON\tCREATED_AT")
					for _, tr := range detail.Transitions {
						fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\n",
							dashIfEmpty(tr.FromStatus), tr.ToStatus, dashIfEmpty(tr.Trigger), dashIfEmpty(tr.Actor),
							dashIfEmpty(tr.Reason), formatCLITime(tr.CreatedAt))
					}
					if err := tw.Flush(); err != nil {
						return err
					}
				}

				fmt.Fprintln(e.out(), "Audit log:")
				if len(detail.AuditLogs) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				} else {
					tw := newTabWriter(e.out())
					fmt.Fprintln(tw, "  ACTION\tACTOR\tDETAILS\tCREATED_AT")
					for _, a := range detail.AuditLogs {
						fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n",
							a.Action, dashIfEmpty(a.Actor), dashIfEmpty(a.Details), formatCLITime(a.CreatedAt))
					}
					if err := tw.Flush(); err != nil {
						return err
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}
