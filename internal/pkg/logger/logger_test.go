package logger

import (
	"context"
	"path/filepath"
	"testing"

	"assistant_ai/internal/config"
)

func TestInitAndContextRequestID(t *testing.T) {
	logFile := filepath.Join(t.TempDir(), "sub", "app.log")
	log, err := Init(config.LogConfig{
		Level:      "debug",
		Format:     "json",
		Output:     "file",
		Filename:   logFile,
		MaxSize:    10,
		MaxBackups: 1,
		MaxAge:     1,
	})
	if err != nil {
		t.Fatalf("Init() unexpected error: %v", err)
	}
	defer Sync()

	if log == nil {
		t.Fatal("Init() returned nil logger")
	}

	ctx := WithRequestID(context.Background(), "req-12345")
	if got := RequestIDFromContext(ctx); got != "req-12345" {
		t.Errorf("RequestIDFromContext = %q, want %q", got, "req-12345")
	}

	WithContext(ctx).Info("test message with request id")
}

func TestInitInvalidLevel(t *testing.T) {
	if _, err := Init(config.LogConfig{Level: "invalid"}); err == nil {
		t.Error("Init() expected error for invalid log level, got nil")
	}
}
