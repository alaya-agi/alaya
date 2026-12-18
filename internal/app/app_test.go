package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/config"
	"github.com/alaya-agi/alaya/internal/logging"
	"github.com/alaya-agi/alaya/internal/storage/sqlite"
)

func loadedFor(t *testing.T) *config.Loaded {
	t.Helper()
	home := t.TempDir()
	cfg := config.Default()
	cfg.Data.Directory = home
	cfg.Storage.Path = filepath.Join(home, "alaya.db")
	return &config.Loaded{Config: cfg}
}

func TestRuntimeLifecycle(t *testing.T) {
	ctx := context.Background()
	loaded := loadedFor(t)
	var buf bytes.Buffer
	logger, err := logging.New(loaded.Config.Logging, &buf)
	if err != nil {
		t.Fatalf("logging.New: %v", err)
	}
	rt := New(loaded, logger)
	if rt.DB() != nil {
		t.Fatal("DB() non-nil before OpenDatabase")
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close before open: %v", err)
	}

	if err := rt.OpenDatabase(ctx, false); !errors.Is(err, sqlite.ErrNotExist) {
		t.Fatalf("OpenDatabase(create=false) error = %v, want ErrNotExist", err)
	}
	if rt.DB() != nil {
		t.Fatal("DB() non-nil after failed open")
	}

	if err := rt.OpenDatabase(ctx, true); err != nil {
		t.Fatalf("OpenDatabase(create=true): %v", err)
	}
	if rt.DB() == nil {
		t.Fatal("DB() nil after open")
	}
	if err := rt.OpenDatabase(ctx, true); err != nil {
		t.Fatalf("second OpenDatabase should be a no-op: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if rt.DB() != nil {
		t.Fatal("DB() non-nil after Close")
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	logs := buf.String()
	if !strings.Contains(logs, "database opened") {
		t.Errorf("startup not logged: %q", logs)
	}
	if !strings.Contains(logs, "runtime stopped") {
		t.Errorf("shutdown not logged: %q", logs)
	}
}

func TestNewWithNilLogger(t *testing.T) {
	loaded := loadedFor(t)
	rt := New(loaded, nil)
	if err := rt.OpenDatabase(context.Background(), true); err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	if err := rt.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
