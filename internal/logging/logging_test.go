package logging

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alaya-agi/alaya/internal/config"
)

func TestNewTextAndJSON(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(config.LoggingConfig{Level: "info", Format: config.FormatText}, &buf)
	if err != nil {
		t.Fatalf("New text: %v", err)
	}
	logger.Debug("hidden")
	logger.Info("hello", "n", 1)
	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Errorf("debug log emitted at info level: %q", out)
	}
	if !strings.Contains(out, "msg=hello") || !strings.Contains(out, "n=1") {
		t.Errorf("unexpected text log: %q", out)
	}

	buf.Reset()
	logger, err = New(config.LoggingConfig{Level: "debug", Format: config.FormatJSON}, &buf)
	if err != nil {
		t.Fatalf("New json: %v", err)
	}
	logger.Debug("detail")
	if out := buf.String(); !strings.Contains(out, "\"msg\":\"detail\"") {
		t.Errorf("unexpected json log: %q", out)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	if _, err := New(config.LoggingConfig{Level: "loud", Format: "text"}, nil); err == nil {
		t.Error("expected error for invalid level")
	}
	if _, err := New(config.LoggingConfig{Level: "info", Format: "xml"}, nil); err == nil {
		t.Error("expected error for invalid format")
	}
	var buf bytes.Buffer
	logger, err := New(config.LoggingConfig{Level: "error", Format: "text"}, &buf)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	logger.Warn("filtered")
	if buf.Len() != 0 {
		t.Errorf("warn emitted at error level: %q", buf.String())
	}
}

func TestNewFileAppendsAcrossLoggers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alaya.log")
	cfg := config.LoggingConfig{Level: "info", Format: config.FormatText}

	first, err := NewFile(cfg, path)
	if err != nil {
		t.Fatalf("NewFile first: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("log file should be created lazily on first write, stat err = %v", err)
	}
	first.Info("first entry", "n", 1)

	second, err := NewFile(cfg, path)
	if err != nil {
		t.Fatalf("NewFile second: %v", err)
	}
	second.Info("second entry", "n", 2)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	out := string(data)
	for _, want := range []string{`msg="first entry"`, `msg="second entry"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log file missing %q: %q", want, out)
		}
	}
}

func TestNewFileJSONAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alaya.log")
	logger, err := NewFile(config.LoggingConfig{Level: "debug", Format: config.FormatJSON}, path)
	if err != nil {
		t.Fatalf("NewFile json: %v", err)
	}
	logger.Debug("detail", "n", 1)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	if out := string(data); !strings.Contains(out, `"msg":"detail"`) {
		t.Errorf("unexpected json log: %q", out)
	}

	emptyPath := filepath.Join(t.TempDir(), "empty.log")
	if _, err := NewFile(config.LoggingConfig{Level: "info", Format: "xml"}, emptyPath); err == nil {
		t.Error("expected error for invalid format")
	}
	if _, err := NewFile(config.LoggingConfig{Level: "info", Format: "text"}, ""); err == nil {
		t.Error("expected error for empty path")
	}
	if _, err := os.Stat(emptyPath); !os.IsNotExist(err) {
		t.Errorf("invalid config must not create a log file, stat err = %v", err)
	}
}
