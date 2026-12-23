package cli

import (
	"context"
	"errors"
	"io"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/alaya-agi/alaya/internal/buildinfo"
	"github.com/alaya-agi/alaya/internal/integration/mcp"
)

// newServeCmd runs the MCP server over stdio. stdout carries only MCP protocol
// messages; structured logs go to the ALAYA log file.
func newServeCmd(e *env) *cobra.Command {
	var sourceProvider string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the MCP server over stdio",
		Long: "Serve ALAYA to MCP clients over stdin/stdout.\n\n" +
			"Protocol messages use stdout; structured logs go to <data dir>/logs/alaya.log. The command " +
			"requires an initialized database and exits when the client disconnects " +
			"or the process receives an interrupt signal.\n\n" +
			"--provider sets the source provider for events submitted through " +
			"alaya_submit_event. It defaults to \"mcp\"; use \"claude-code\" or " +
			"\"codex\" when the MCP server is paired with that provider's hooks so " +
			"MCP and hook events can share the same agent identity.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rt, err := e.openExistingRuntime(cmd.Context())
			if err != nil {
				return err
			}
			cog, err := rt.Cognitive()
			if err != nil {
				_ = rt.Close()
				return err
			}
			ingestion, err := rt.EventIngestion()
			if err != nil {
				_ = rt.Close()
				return err
			}
			server, err := mcp.NewServer(mcp.Deps{
				Cognitive:      cog,
				Ingestion:      ingestion,
				Logger:         rt.Logger,
				Version:        buildinfo.Get().Version,
				SourceProvider: sourceProvider,
			})
			if err != nil {
				_ = rt.Close()
				return err
			}
			transport := &sdk.IOTransport{
				Reader: nopReadCloser{Reader: e.in()},
				Writer: nopWriteCloser{Writer: e.out()},
			}
			rt.Logger.Info("mcp server starting", "transport", "stdio", "version", buildinfo.Get().Version)
			runErr := server.Run(cmd.Context(), transport)
			closeErr := rt.Close()
			if runErr != nil && !(errors.Is(runErr, context.Canceled) && cmd.Context().Err() != nil) {
				return runErr
			}
			return closeErr
		},
	}
	cmd.Flags().StringVar(&sourceProvider, "provider", "", "source provider for MCP-submitted events (default \"mcp\"; use \"claude-code\" or \"codex\" to align with hooks)")
	return cmd
}

// nopReadCloser / nopWriteCloser adapt injected streams to the transport's
// io.ReadCloser / io.WriteCloser without closing the process streams.
type nopReadCloser struct{ io.Reader }

func (nopReadCloser) Close() error { return nil }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
