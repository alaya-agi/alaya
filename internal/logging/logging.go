// Package logging builds ALAYA's structured slog logger from configuration.
package logging

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/alaya-agi/alaya/internal/config"
)

// New returns a structured logger writing to w. Invalid levels or formats
// return an explicit error (configuration validation should catch them first).
func New(cfg config.LoggingConfig, w io.Writer) (*slog.Logger, error) {
	if w == nil {
		w = io.Discard
	}
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		return nil, fmt.Errorf("logging.level: unsupported level %q (supported: debug, info, warn, error)", cfg.Level)
	}
	opts := &slog.HandlerOptions{Level: level}
	switch cfg.Format {
	case config.FormatText:
		return slog.New(slog.NewTextHandler(w, opts)), nil
	case config.FormatJSON:
		return slog.New(slog.NewJSONHandler(w, opts)), nil
	default:
		return nil, fmt.Errorf("logging.format: unsupported format %q (supported: text, json)", cfg.Format)
	}
}
