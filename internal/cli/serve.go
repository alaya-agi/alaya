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
// messages; logs and errors go to stderr.
func newServeCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the MCP server over stdio",
		Long: "Serve ALAYA to MCP clients over stdin/stdout.\n\n" +
			"Protocol messages use stdout; structured logs go to stderr. The command " +
			"requires an initialized database and exits when the client disconnects " +
			"or the process receives an interrupt signal.",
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
				Cognitive: cog,
				Ingestion: ingestion,
				Logger:    rt.Logger,
				Version:   buildinfo.Get().Version,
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
}

// nopReadCloser / nopWriteCloser adapt injected streams to the transport's
// io.ReadCloser / io.WriteCloser without closing the process streams.
type nopReadCloser struct{ io.Reader }

func (nopReadCloser) Close() error { return nil }

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
