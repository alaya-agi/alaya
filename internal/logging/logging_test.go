package logging

import (
	"bytes"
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
