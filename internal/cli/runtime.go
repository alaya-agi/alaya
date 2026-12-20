package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/alaya-agi/alaya/internal/app"
	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
)

// loadAndLog loads configuration and builds the structured logger shared by
// commands that operate on the local database.
func (e *env) loadAndLog() (*config.Loaded, *slog.Logger, error) {
	loaded, err := e.loadConfig()
	if err != nil {
		return nil, nil, err
	}
	logger, err := e.newLogger(loaded)
	if err != nil {
		return nil, nil, err
	}
	return loaded, logger, nil
}

// openExistingRuntime opens the configured database without creating it and
// refuses to run when pending migrations would make the schema stale.
func (e *env) openExistingRuntime(ctx context.Context) (*app.Runtime, error) {
	loaded, logger, err := e.loadAndLog()
	if err != nil {
		return nil, err
	}
	return e.openRuntimeFrom(ctx, loaded, logger)
}

// openRuntimeFrom opens an existing database using already loaded config and
// logger, applying the same uninitialized and pending-migration guards as
// openExistingRuntime.
func (e *env) openRuntimeFrom(ctx context.Context, loaded *config.Loaded, logger *slog.Logger) (*app.Runtime, error) {
	rt := app.New(loaded, logger)
	if err := rt.OpenDatabase(ctx, false); err != nil {
		if errors.Is(err, sqlite.ErrNotExist) {
			return nil, fmt.Errorf("ALAYA is not initialized at %s; run \"alaya init\" first", loaded.Config.Storage.Path)
		}
		return nil, err
	}
	status, err := sqlite.Status(ctx, rt.DB(), e.migrationsFS())
	if err != nil {
		_ = rt.Close()
		return nil, err
	}
	if len(status.Pending) > 0 {
		_ = rt.Close()
		return nil, fmt.Errorf("database schema is at version %d with %d pending migration(s); run \"alaya init\" to upgrade",
			status.CurrentVersion, len(status.Pending))
	}
	return rt, nil
}
