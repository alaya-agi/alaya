package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/internal/domain/seed"
	"github.com/spf13/cobra"
)

// withCognitiveRuntime opens the existing database, runs fn with the cognitive
// service and closes the runtime deterministically.
func (e *env) withCognitiveRuntime(ctx context.Context, fn func(*cognitive.Service) error) error {
	rt, err := e.openExistingRuntime(ctx)
	if err != nil {
		return err
	}
	svc, err := rt.Cognitive()
	if err != nil {
		_ = rt.Close()
		return err
	}
	runErr := fn(svc)
	closeErr := rt.Close()
	if runErr != nil {
		return runErr
	}
	return closeErr
}

func newProposalCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "proposal",
		Short: "Inspect and review pending cognitive proposals",
	}
	cmd.AddCommand(newProposalListCmd(e), newProposalApproveCmd(e), newProposalRejectCmd(e))
	return cmd
}

func newProposalListCmd(e *env) *cobra.Command {
	var status, proposalType string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List cognitive proposals",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(q *cognitive.Service) error {
				items, err := q.ListProposals(cmd.Context(), cognitive.ProposalFilter{
					Status: governance.ProposalStatus(status),
					Type:   governance.ProposalType(proposalType),
					Limit:  limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No proposals found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tTYPE\tSTATUS\tSOURCE_TASK\tCREATED_AT\tREVIEWED_AT")
				for _, p := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
						p.ID, p.ProposalType, p.Status, dashIfEmpty(p.SourceTaskID),
						formatCLITime(p.CreatedAt), formatCLIOptionalTime(p.ReviewedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "filter by status (pending, accepted, rejected, superseded)")
	cmd.Flags().StringVar(&proposalType, "type", "", "filter by type (experience, memory, knowledge, seed, evaluation)")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of proposals to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newProposalApproveCmd(e *env) *cobra.Command {
	var actor, note string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "approve <id>",
		Short: "Approve a pending L3 or deferred proposal and apply it to cognitive state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				res, err := svc.ApproveProposal(cmd.Context(), args[0], cognitive.ReviewOptions{Actor: actor, Note: note})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), res)
				}
				_, err = fmt.Fprintf(e.out(), "Proposal accepted\n  id: %s\n  type: %s\n  entity: %s %s\n  reviewed_at: %s\n",
					res.Proposal.ID, res.Proposal.ProposalType, res.EntityType, res.EntityID, formatCLIOptionalTime(res.Proposal.ReviewedAt))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "cli", "human reviewer identity recorded in transitions and audit logs")
	cmd.Flags().StringVar(&note, "note", "", "optional review note recorded in transitions and audit logs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newProposalRejectCmd(e *env) *cobra.Command {
	var actor, note string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "reject <id>",
		Short: "Reject a pending L3 or deferred proposal without modifying cognitive state",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				res, err := svc.RejectProposal(cmd.Context(), args[0], cognitive.ReviewOptions{Actor: actor, Note: note})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), res)
				}
				_, err = fmt.Fprintf(e.out(), "Proposal rejected\n  id: %s\n  type: %s\n  reviewed_at: %s\n",
					res.Proposal.ID, res.Proposal.ProposalType, formatCLIOptionalTime(res.Proposal.ReviewedAt))
				return err
			})
		},
	}
	cmd.Flags().StringVar(&actor, "actor", "cli", "human reviewer identity recorded in transitions and audit logs")
	cmd.Flags().StringVar(&note, "note", "", "optional review note recorded in transitions and audit logs")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newSeedCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "seed",
		Short: "Inspect and review Seeds and Seed candidates",
	}
	cmd.AddCommand(newSeedListCmd(e), newSeedInspectCmd(e), newSeedAdoptCmd(e), newSeedRejectCmd(e), newSeedRetireCmd(e))
	return cmd
}

func newSeedListCmd(e *env) *cobra.Command {
	var status, origin string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Seeds",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(q *cognitive.Service) error {
				items, err := q.ListSeeds(cmd.Context(), cognitive.SeedFilter{
					Status:     seed.Status(status),
					OriginType: origin,
					Limit:      limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No seeds found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tORIGIN\tSTRENGTH\tCONFIDENCE\tMATURITY\tCREATED_AT")
				for _, s := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%.2f\t%.2f\t%.2f\t%s\n",
						s.ID, s.Name, s.Status, s.OriginType, s.Strength, s.Confidence, s.Maturity, formatCLITime(s.CreatedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&status, "status", "", "filter by status (candidate, validated, active, deprecated, retired)")
	cmd.Flags().StringVar(&origin, "origin", "", "filter by origin_type")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of seeds to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newSeedInspectCmd(e *env) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "inspect <id>",
		Short: "Inspect a Seed with provenance, transitions and audit history",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(q *cognitive.Service) error {
				detail, err := q.InspectSeed(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), detail)
				}
				s := detail.Seed
				fmt.Fprintf(e.out(), "Seed %s\n", s.ID)
				fmt.Fprintf(e.out(), "  name:                  %s\n", s.Name)
				fmt.Fprintf(e.out(), "  description:           %s\n", s.Description)
				fmt.Fprintf(e.out(), "  disposition:           %s\n", s.Disposition)
				fmt.Fprintf(e.out(), "  applicability:         %s\n", dashIfEmpty(s.Applicability))
				fmt.Fprintf(e.out(), "  expected_effect:       %s\n", dashIfEmpty(s.ExpectedEffect))
				fmt.Fprintf(e.out(), "  origin_type:           %s\n", s.OriginType)
				fmt.Fprintf(e.out(), "  status:                %s\n", s.Status)
				fmt.Fprintf(e.out(), "  strength:              %.2f\n", s.Strength)
				fmt.Fprintf(e.out(), "  confidence:            %.2f\n", s.Confidence)
				fmt.Fprintf(e.out(), "  maturity:              %.2f\n", s.Maturity)
				fmt.Fprintf(e.out(), "  source_experience_ids: %s\n", dashIfEmpty(strings.Join(s.SourceExperienceIDs, ", ")))
				fmt.Fprintf(e.out(), "  source_knowledge_ids:  %s\n", dashIfEmpty(strings.Join(s.SourceKnowledgeIDs, ", ")))
				fmt.Fprintf(e.out(), "  lineage:               %s\n", dashIfEmpty(strings.Join(s.Lineage, ", ")))
				fmt.Fprintf(e.out(), "  created_at:            %s\n", formatCLITime(s.CreatedAt))
				fmt.Fprintf(e.out(), "  updated_at:            %s\n", formatCLITime(s.UpdatedAt))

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
