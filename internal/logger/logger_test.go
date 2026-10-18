package logger

import (
	"context"
	"log/slog"
	"testing"
)

func TestSetLevel(t *testing.T) {
	if _, err := InitLogger("info", ""); err != nil {
		t.Fatalf("InitLogger: %v", err)
	}
	ctx := context.Background()
	if slog.Default().Enabled(ctx, slog.LevelDebug) {
		t.Fatal("debug should be disabled at info level")
	}

	SetLevel("debug")
	if !slog.Default().Enabled(ctx, slog.LevelDebug) {
		t.Error("debug should be enabled after SetLevel(debug)")
	}

	SetLevel("nonsense")
	if slog.Default().Enabled(ctx, slog.LevelDebug) {
		t.Error("an unknown level should fall back to info")
	}
}
