package cli

import (
	"fmt"
	"strings"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/knowledge"
	"github.com/alaya-agi/alaya/internal/domain/memory"
	"github.com/spf13/cobra"
)

func newMemoryCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Search cognitive Memories",
	}
	cmd.AddCommand(newMemorySearchCmd(e))
	return cmd
}

func newMemorySearchCmd(e *env) *cobra.Command {
	var query string
	var ids, tags, statuses, metaFlags []string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Search Memories by text, exact ID, tag, metadata or status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			parsedStatuses := make([]memory.Status, 0, len(statuses))
			for _, s := range statuses {
				parsedStatuses = append(parsedStatuses, memory.Status(s))
			}
			meta, err := parseMetadataFlags(metaFlags)
			if err != nil {
				return err
			}
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				hits, err := svc.SearchMemories(cmd.Context(), cognitive.MemorySearchFilter{
					Query:    query,
					IDs:      ids,
					Tags:     tags,
					Statuses: parsedStatuses,
					Metadata: meta,
					Limit:    limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), hits)
				}
				if len(hits) == 0 {
					_, err := fmt.Fprintln(e.out(), "No memories found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "RELEVANCE\tID\tTYPE\tSTATUS\tSUMMARY\tTAGS\tSOURCE_EXPERIENCES\tSOURCE_EVENTS")
				for _, hit := range hits {
					m := hit.Memory
					text := m.Summary
					if text == "" {
						text = m.Content
					}
					fmt.Fprintf(tw, "%.4f\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
						hit.Relevance, m.ID, m.Type, m.Status, text,
						dashIfEmpty(strings.Join(m.Tags, ", ")),
						dashIfEmpty(strings.Join(m.SourceExperienceIDs, ", ")),
						dashIfEmpty(strings.Join(m.SourceEventIDs, ", ")))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&query, "query", "", "full-text query (all terms must match)")
	cmd.Flags().StringArrayVar(&ids, "id", nil, "exact memory ID (repeatable)")
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "exact tag that must be present (repeatable)")
	cmd.Flags().StringArrayVar(&statuses, "status", nil, "status filter: active, superseded, archived (repeatable; default active)")
	cmd.Flags().StringArrayVar(&metaFlags, "meta", nil, "metadata filter key=value (repeatable, all must match)")
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum number of memories to show (max 100)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newKnowledgeCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "knowledge",
		Short: "Search cognitive Knowledge",
	}
	cmd.AddCommand(newKnowledgeSearchCmd(e))
	return cmd
}

func newKnowledgeSearchCmd(e *env) *cobra.Command {
	var query string
	var ids, statuses, metaFlags []string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Search Knowledge by text, exact ID, metadata or status",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			parsedStatuses := make([]knowledge.Status, 0, len(statuses))
			for _, s := range statuses {
				parsedStatuses = append(parsedStatuses, knowledge.Status(s))
			}
			meta, err := parseMetadataFlags(metaFlags)
			if err != nil {
				return err
			}
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				hits, err := svc.SearchKnowledge(cmd.Context(), cognitive.KnowledgeSearchFilter{
					Query:    query,
					IDs:      ids,
					Statuses: parsedStatuses,
					Metadata: meta,
					Limit:    limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), hits)
				}
				if len(hits) == 0 {
					_, err := fmt.Fprintln(e.out(), "No knowledge found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "RELEVANCE\tID\tSTATUS\tTITLE\tCLAIM\tCONFIDENCE\tEVIDENCE\tSOURCE_MEMORIES")
				for _, hit := range hits {
					k := hit.Knowledge
					fmt.Fprintf(tw, "%.4f\t%s\t%s\t%s\t%s\t%.2f\t%s\t%s\n",
						hit.Relevance, k.ID, k.Status, k.Title, k.Claim, k.Confidence,
						dashIfEmpty(strings.Join(k.EvidenceRefs, ", ")),
						dashIfEmpty(strings.Join(k.SourceMemoryIDs, ", ")))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&query, "query", "", "full-text query (all terms must match)")
	cmd.Flags().StringArrayVar(&ids, "id", nil, "exact knowledge ID (repeatable)")
	cmd.Flags().StringArrayVar(&statuses, "status", nil, "status filter: candidate, supported, validated, rejected, deprecated (repeatable; default supported and validated, or validated only when governance.require_knowledge_review is enabled)")
	cmd.Flags().StringArrayVar(&metaFlags, "meta", nil, "metadata filter key=value (repeatable, all must match)")
	cmd.Flags().IntVar(&limit, "limit", 10, "maximum number of knowledge items to show (max 100)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newContextCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "context",
		Short: "Build a cognitive context projection",
	}
	cmd.AddCommand(newContextBuildCmd(e))
	return cmd
}

func newContextBuildCmd(e *env) *cobra.Command {
	var req cognitive.ContextRequest
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "build",
		Short: "Build relevant context for a task and record Seed activations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				out, err := svc.BuildContext(cmd.Context(), req)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), out)
				}
				fmt.Fprintf(e.out(), "Context for task %s\n", out.TaskID)
				if out.AgentID != "" {
					fmt.Fprintf(e.out(), "  agent:        %s\n", out.AgentID)
				}
				if out.SessionID != "" {
					fmt.Fprintf(e.out(), "  session:      %s\n", out.SessionID)
				}
				fmt.Fprintf(e.out(), "  generated_at: %s\n", formatCLITime(out.GeneratedAt))

				fmt.Fprintf(e.out(), "Memories (%d):\n", len(out.Memories))
				for _, m := range out.Memories {
					text := m.Summary
					if text == "" {
						text = m.Content
					}
					fmt.Fprintf(e.out(), "  [relevance %.4f] %s (%s): %s\n", m.Relevance, m.MemoryID, m.MemoryType, text)
					fmt.Fprintf(e.out(), "    provenance: experiences=%s events=%s\n",
						dashIfEmpty(strings.Join(m.SourceExperienceIDs, ", ")),
						dashIfEmpty(strings.Join(m.SourceEventIDs, ", ")))
				}
				if len(out.Memories) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				}

				fmt.Fprintf(e.out(), "Knowledge (%d):\n", len(out.Knowledge))
				for _, k := range out.Knowledge {
					fmt.Fprintf(e.out(), "  [relevance %.4f] %s (%s, confidence %.2f): %s — %s\n",
						k.Relevance, k.KnowledgeID, k.Status, k.Confidence, k.Title, k.Claim)
					fmt.Fprintf(e.out(), "    provenance: evidence=%s memories=%s\n",
						dashIfEmpty(strings.Join(k.EvidenceRefs, ", ")),
						dashIfEmpty(strings.Join(k.SourceMemoryIDs, ", ")))
				}
				if len(out.Knowledge) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				}

				fmt.Fprintf(e.out(), "Seeds activated (%d):\n", len(out.Seeds))
				for _, s := range out.Seeds {
					fmt.Fprintf(e.out(), "  [activation %.4f, relevance %.4f] %s %s\n", s.Activation, s.Relevance, s.SeedID, s.Name)
					fmt.Fprintf(e.out(), "    disposition: %s\n", dashIfEmpty(s.Disposition))
					fmt.Fprintf(e.out(), "    rationale:   %s\n", dashIfEmpty(s.Rationale))
					fmt.Fprintf(e.out(), "    activation_id: %s\n", dashIfEmpty(s.ActivationID))
					fmt.Fprintf(e.out(), "    provenance: experiences=%s knowledge=%s\n",
						dashIfEmpty(strings.Join(s.SourceExperienceIDs, ", ")),
						dashIfEmpty(strings.Join(s.SourceKnowledgeIDs, ", ")))
				}
				if len(out.Seeds) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				}

				fmt.Fprintf(e.out(), "Constraints (%d):\n", len(out.Constraints))
				if len(out.Constraints) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				} else {
					for _, c := range out.Constraints {
						fmt.Fprintf(e.out(), "  - %s\n", c)
					}
				}
				fmt.Fprintf(e.out(), "Uncertainties (%d):\n", len(out.Uncertainties))
				if len(out.Uncertainties) == 0 {
					fmt.Fprintln(e.out(), "  (none)")
				} else {
					for _, u := range out.Uncertainties {
						fmt.Fprintf(e.out(), "  - %s\n", u)
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&req.TaskID, "task", "", "task ID (optional; omit to generate a UUIDv4; reuse the returned ID for the same task)")
	cmd.Flags().StringVar(&req.TaskDescription, "description", "", "task description used for retrieval and applicability (required)")
	cmd.Flags().StringVar(&req.WorkingContext, "context", "", "optional current working context")
	cmd.Flags().StringVar(&req.AgentID, "agent", "", "optional agent ID")
	cmd.Flags().StringVar(&req.SessionID, "session", "", "optional session ID")
	cmd.Flags().IntVar(&req.MemoryLimit, "memory-limit", 0, "maximum Memories to project (max 50; 0 uses default 5)")
	cmd.Flags().IntVar(&req.KnowledgeLimit, "knowledge-limit", 0, "maximum Knowledge items to project (max 50; 0 uses default 5)")
	cmd.Flags().IntVar(&req.SeedLimit, "seed-limit", 0, "maximum Seeds to activate and record (max 50; 0 uses default 3)")
	cmd.Flags().IntVar(&req.MaxChars, "max-chars", 0, "projected text budget in runes (0 uses runtime.max_context_tokens; max 100000)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newActivationCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "activation",
		Short: "Inspect recorded Seed activations",
	}
	cmd.AddCommand(newActivationListCmd(e))
	return cmd
}

func newActivationListCmd(e *env) *cobra.Command {
	var seedID, taskID string
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List recorded Seed activations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.withCognitiveRuntime(cmd.Context(), func(svc *cognitive.Service) error {
				items, err := svc.ListActivations(cmd.Context(), cognitive.ActivationFilter{
					SeedID: seedID,
					TaskID: taskID,
					Limit:  limit,
				})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(e.out(), items)
				}
				if len(items) == 0 {
					_, err := fmt.Fprintln(e.out(), "No seed activations found.")
					return err
				}
				tw := newTabWriter(e.out())
				fmt.Fprintln(tw, "ID\tSEED\tTASK\tRELEVANCE\tACTIVATION\tCREATED_AT")
				for _, a := range items {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%.4f\t%.4f\t%s\n",
						a.ID, a.SeedID, a.TaskID, a.Relevance, a.Activation, formatCLITime(a.CreatedAt))
				}
				return tw.Flush()
			})
		},
	}
	cmd.Flags().StringVar(&seedID, "seed", "", "filter by Seed ID")
	cmd.Flags().StringVar(&taskID, "task", "", "filter by task ID")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of activations to show")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func parseMetadataFlags(values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(values))
	for _, v := range values {
		idx := strings.Index(v, "=")
		if idx <= 0 {
			return nil, fmt.Errorf("invalid --meta %q: expected key=value", v)
		}
		key := strings.TrimSpace(v[:idx])
		if key == "" {
			return nil, fmt.Errorf("invalid --meta %q: key must not be empty", v)
		}
		out[key] = v[idx+1:]
	}
	return out, nil
}
