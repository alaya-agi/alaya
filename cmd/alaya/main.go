// Command alaya is the local ALAYA CLI entry point.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/alaya-agi/alaya/internal/cli"
)

func main() {
	// Cancellation propagates into every database and migration operation, so
	// Ctrl+C / SIGTERM stops cleanly and releases the database.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := cli.Execute(ctx); err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "alaya: interrupted")
		} else {
			fmt.Fprintln(os.Stderr, "alaya: "+err.Error())
		}
		stop()
		os.Exit(1)
	}
}
