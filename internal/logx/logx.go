// Package logx configures structured slog logging with a TRACE level below DEBUG.
package logx

import (
	"log/slog"
	"os"
	"strings"
)

const (
	// LevelTrace is a structured log level below slog.LevelDebug for verbose SQL and
	// wire-level traces.
	LevelTrace = slog.LevelDebug - 4
	// LevelNotice is a structured log level between slog.LevelInfo and slog.LevelWarn
	// for notable but non-error operational events.
	LevelNotice = slog.LevelInfo + 2
)

// ParseLevel converts a level name into a slog.Level, defaulting to slog.LevelInfo.
func ParseLevel(level string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "trace":
		return LevelTrace
	case "debug":
		return slog.LevelDebug
	case "notice":
		return LevelNotice
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// New constructs a structured slog.Logger writing to stderr in text or JSON format
// and installs it as the process-wide default logger.
func New(level, format string) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: ParseLevel(level),
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				if lvl, ok := a.Value.Any().(slog.Level); ok {
					switch {
					case lvl < slog.LevelDebug:
						return slog.String(slog.LevelKey, "TRACE")
					case lvl == LevelNotice:
						return slog.String(slog.LevelKey, "NOTICE")
					}
				}
			}
			return a
		},
	}

	var handler slog.Handler
	if strings.ToLower(strings.TrimSpace(format)) == "text" {
		handler = slog.NewTextHandler(os.Stderr, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}

	logger := slog.New(handler)
	slog.SetDefault(logger)
	return logger
}
