package logger

import (
	"log/slog"
	"os"
	"strings"
)

var levelVar slog.LevelVar

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// SetLevel changes the level of the logger created by InitLogger.
func SetLevel(level string) {
	levelVar.Set(parseLevel(level))
}

// InitLogger initializes the global structured logger.
func InitLogger(levelStr string, logFile string) (*slog.Logger, error) {
	SetLevel(levelStr)
	opts := &slog.HandlerOptions{
		Level: &levelVar,
	}

	var handler slog.Handler
	if logFile != "" {
		file, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0640)
		if err != nil {
			return nil, err
		}
		// If a file is specified, we might prefer JSON or plain text. Let's use JSON for files.
		handler = slog.NewJSONHandler(file, opts)
	} else {
		// Default to stdout (journald will pick this up)
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	logger := slog.New(handler)
	slog.SetDefault(logger)

	return logger, nil
}
