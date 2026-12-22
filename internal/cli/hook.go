package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/alaya-agi/alaya/internal/domain/event"
	"github.com/alaya-agi/alaya/internal/integration/claude"
	"github.com/alaya-agi/alaya/internal/integration/codex"
	"github.com/alaya-agi/alaya/internal/integration/hooks"
	"github.com/alaya-agi/alaya/internal/logging"
	"github.com/spf13/cobra"
)

// hookMaxInputBytes bounds one hook payload read from stdin (16 MiB).
const hookMaxInputBytes = 16 << 20

// hookNormalizer converts a provider hook payload into a normalized event.
type hookNormalizer func(raw []byte, opts hooks.Options) (event.LifecycleEvent, error)

func newHookCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Ingest lifecycle hook events from stdin",
		Long: "Normalize and ingest Agent lifecycle events delivered to hooks.\n\n" +
			"Hook commands read one JSON hook payload from stdin, normalize it through the " +
			"provider adapter and store it through the shared event ingestion service. They are " +
			"fail-open by default: errors are reported on stderr and the command exits 0 without " +
			"writing to stdout, so an Agent hook never disrupts the Agent. Use --strict to return " +
			"errors with a non-zero exit status for manual testing. Use --task-id (or " +
			"ALAYA_TASK_ID, or the reserved alaya_task_id hook input field) to associate hook " +
			"events with the same explicit task ID used by MCP calls.",
	}
	cmd.AddCommand(
		newHookProviderCmd(e, "claude", "Claude Code", claude.Normalize),
		newHookProviderCmd(e, "codex", "Codex", codex.Normalize),
	)
	return cmd
}

func newHookProviderCmd(e *env, provider, label string, normalize hookNormalizer) *cobra.Command {
	var strict bool
	var taskID string
	cmd := &cobra.Command{
		Use:   provider,
		Short: "Normalize and ingest a " + label + " hook event from stdin",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return e.runHook(cmd.Context(), provider, normalize, strict, taskID)
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", false, "return a non-zero exit status when ingestion fails (default: fail open)")
	cmd.Flags().StringVar(&taskID, "task-id", "", "explicit task ID for every hook event (default: ALAYA_TASK_ID or the alaya_task_id input field)")
	return cmd
}

func (e *env) runHook(ctx context.Context, provider string, normalize hookNormalizer, strict bool, taskID string) error {
	fail := func(err error) error {
		if strict {
			return err
		}
		// Fail-open: stderr only, exit 0; stdout must stay empty for hooks.
		_, _ = fmt.Fprintf(e.errOut(), "alaya hook %s: %v\n", provider, err)
		return nil
	}

	loaded, err := e.loadConfig()
	if err != nil {
		return fail(err)
	}
	if !loaded.Config.Capture.Events {
		// Drain stdin so the hook writer does not block on a full pipe.
		_, _ = io.Copy(io.Discard, io.LimitReader(e.in(), hookMaxInputBytes))
		return nil
	}

	raw, err := readHookInput(e.in(), hookMaxInputBytes)
	if err != nil {
		return fail(err)
	}
	explicitTaskID := strings.TrimSpace(taskID)
	if explicitTaskID == "" {
		explicitTaskID = e.lookupEnv("ALAYA_TASK_ID")
	}
	evt, err := normalize(raw, hooks.Options{
		IncludeToolDetails: loaded.Config.Capture.ToolDetails,
		Now:                time.Now,
		TaskID:             explicitTaskID,
	})
	if err != nil {
		return fail(err)
	}

	// Hook runs are frequent and must stay quiet on stderr on success, so
	// runtime informational logs (database opened/runtime stopped) are
	// suppressed; warnings and errors still reach stderr.
	hookLogging := loaded.Config.Logging
	hookLogging.Level = "warn"
	logger, err := logging.New(hookLogging, e.errOut())
	if err != nil {
		return fail(err)
	}
	rt, err := e.openRuntimeFrom(ctx, loaded, logger)
	if err != nil {
		return fail(err)
	}
	ingest, err := rt.EventIngestion()
	if err != nil {
		_ = rt.Close()
		return fail(err)
	}
	_, ingestErr := ingest.Ingest(ctx, evt)
	closeErr := rt.Close()
	if ingestErr != nil {
		return fail(ingestErr)
	}
	if closeErr != nil {
		logger.Warn("runtime close failed", "error", closeErr)
	}
	return nil
}

func readHookInput(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read hook input: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("hook input exceeds %d bytes", limit)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("hook input is empty")
	}
	return data, nil
}
