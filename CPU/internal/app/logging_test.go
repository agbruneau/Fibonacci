package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/agbruneau/Fib/CPU/internal/config"
)

func TestParseLogLevel(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in      string
		level   slog.Level
		enabled bool
	}{
		{"debug", slog.LevelDebug, true},
		{"  INFO ", slog.LevelInfo, true},
		{"warn", slog.LevelWarn, true},
		{"warning", slog.LevelWarn, true},
		{"error", slog.LevelError, true},
		{"off", slog.LevelInfo, false},
		{"", slog.LevelInfo, false},
		{"unknown", slog.LevelInfo, false},
	}

	for _, tc := range cases {
		gotLevel, gotEnabled := parseLogLevel(tc.in)
		if gotLevel != tc.level || gotEnabled != tc.enabled {
			t.Errorf("parseLogLevel(%q) = (%v, %v), want (%v, %v)",
				tc.in, gotLevel, gotEnabled, tc.level, tc.enabled)
		}
	}
}

func TestNewDiagnosticLogger(t *testing.T) {
	t.Parallel()

	t.Run("disabled when log level is off", func(t *testing.T) {
		t.Parallel()
		a := &Application{
			Config:    config.AppConfig{LogLevel: "off"},
			ErrWriter: &bytes.Buffer{},
		}
		if l := a.newDiagnosticLogger(); l != nil {
			t.Fatalf("expected nil logger for LogLevel=off, got %v", l)
		}
	})

	t.Run("text handler writes to ErrWriter", func(t *testing.T) {
		t.Parallel()
		var errBuf bytes.Buffer
		a := &Application{
			Config:    config.AppConfig{LogLevel: "debug", MachineOutput: false},
			ErrWriter: &errBuf,
		}
		l := a.newDiagnosticLogger()
		if l == nil {
			t.Fatal("expected non-nil text logger")
		}
		l.Debug("diag event", "k", 42)
		if !strings.Contains(errBuf.String(), "diag event") || !strings.Contains(errBuf.String(), "k=42") {
			t.Errorf("unexpected text log output: %q", errBuf.String())
		}
	})

	t.Run("JSON handler under --machine omits timestamp", func(t *testing.T) {
		t.Parallel()
		var errBuf bytes.Buffer
		a := &Application{
			Config:    config.AppConfig{LogLevel: "info", MachineOutput: true},
			ErrWriter: &errBuf,
		}
		l := a.newDiagnosticLogger()
		if l == nil {
			t.Fatal("expected non-nil JSON logger")
		}
		l.Info("machine event", "n", 100)
		var rec map[string]any
		if err := json.Unmarshal(errBuf.Bytes(), &rec); err != nil {
			t.Fatalf("invalid JSON log %q: %v", errBuf.String(), err)
		}
		if _, hasTime := rec[slog.TimeKey]; hasTime {
			t.Errorf("expected timestamp omitted under --machine, got %v", rec)
		}
		if rec["msg"] != "machine event" {
			t.Errorf("msg = %v, want \"machine event\"", rec["msg"])
		}
	})
}
