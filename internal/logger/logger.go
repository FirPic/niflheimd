package logger

import (
	"log/slog"
	"os"
)

var levelVar slog.LevelVar

// SetLevel changes the level of the logger created by InitLogger.
func SetLevel(level string) {
	parsed, _ := ParseLevel(level)
	levelVar.Set(parsed)
}

// InitLogger installs the global structured logger. It writes to stdout, which
// journald collects.
func InitLogger(levelStr string) {
	SetLevel(levelStr)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: &levelVar})))
}
