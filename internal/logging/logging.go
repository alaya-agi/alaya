// Package logging builds ALAYA's structured slog logger from configuration.
package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"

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

// fileWriter appends each record to path, opening the file per write so no
// handle is held between records (safe for Windows file cleanup and deletion).
type fileWriter struct {
	mu   sync.Mutex
	path string
}

func (w *fileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	n, writeErr := f.Write(p)
	closeErr := f.Close()
	if writeErr != nil {
		return n, writeErr
	}
	return n, closeErr
}

// NewFile returns a structured logger that appends records to path. The
// parent directory must already exist; the file is created on the first write.
func NewFile(cfg config.LoggingConfig, path string) (*slog.Logger, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("logging: log file path is empty")
	}
	return New(cfg, &fileWriter{path: path})
}
