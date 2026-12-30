package cli

import (
	"io"
	"log/slog"
	"strings"
)

func parseLogLevel(v string) (slog.Level, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "debug":
		return slog.LevelDebug, true
	case "info":
		return slog.LevelInfo, true
	case "warn", "warning":
		return slog.LevelWarn, true
	case "error":
		return slog.LevelError, true
	default:
		return slog.LevelInfo, false
	}
}

func newDiagnosticLogger(level string, machine bool, errW io.Writer) *slog.Logger {
	lvl, enabled := parseLogLevel(level)
	if !enabled {
		return nil
	}
	if errW == nil {
		errW = io.Discard
	}

	opts := &slog.HandlerOptions{Level: lvl}
	if !machine {
		return slog.New(slog.NewTextHandler(errW, opts))
	}

	opts.ReplaceAttr = func(_ []string, attr slog.Attr) slog.Attr {
		if attr.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return attr
	}
	return slog.New(slog.NewJSONHandler(errW, opts))
}
