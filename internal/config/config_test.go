package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadFromYAMLAndEnvOverride(t *testing.T) {
	t.Setenv("AI_LLM_API_KEY", "test-secret-key")
	t.Setenv("AI_LLM_MODEL", "qwen-plus")
	t.Setenv("DB_PASSWORD", "test-db-pass")
	t.Setenv("SERVER_PORT", "9090")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.App.Name != "assistant_ai" {
		t.Errorf("App.Name = %q, want %q", cfg.App.Name, "assistant_ai")
	}
	if cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %d, want 9090", cfg.Server.Port)
	}
	if cfg.Server.Addr() != "0.0.0.0:9090" {
		t.Errorf("Server.Addr() = %q, want %q", cfg.Server.Addr(), "0.0.0.0:9090")
	}
	if cfg.AI.LLM.APIKey != "test-secret-key" {
		t.Errorf("AI.LLM.APIKey = %q, want %q", cfg.AI.LLM.APIKey, "test-secret-key")
	}
	if cfg.AI.LLM.Model != "qwen-plus" {
		t.Errorf("AI.LLM.Model = %q, want %q", cfg.AI.LLM.Model, "qwen-plus")
	}
	if cfg.AI.LLM.Timeout != 120*time.Second {
		t.Errorf("AI.LLM.Timeout = %v, want 120s", cfg.AI.LLM.Timeout)
	}
	if cfg.Database.Password != "test-db-pass" {
		t.Errorf("Database.Password = %q, want %q", cfg.Database.Password, "test-db-pass")
	}
	if !strings.Contains(cfg.Database.DSN(), "password=test-db-pass") {
		t.Errorf("Database.DSN() = %q, expected password field", cfg.Database.DSN())
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() unexpected error: %v", err)
	}
}

func TestLoadWithLocalOverride(t *testing.T) {
	dir := t.TempDir()
	basePath := filepath.Join(dir, "config.yaml")
	localPath := filepath.Join(dir, "config.local.yaml")

	baseYAML := `
app:
  name: assistant_ai
server:
  port: 8080
ai:
  llm:
    base_url: https://example.com/v1
    model: base-model
`
	localYAML := `
server:
  port: 8181
ai:
  llm:
    model: local-override-model
`
	if err := os.WriteFile(basePath, []byte(baseYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localPath, []byte(localYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("AI_LLM_API_KEY", "")
	t.Setenv("AI_LLM_MODEL", "")
	t.Setenv("SERVER_PORT", "")

	cfg, err := Load(basePath)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	if cfg.Server.Port != 8181 {
		t.Errorf("Server.Port = %d, want 8181", cfg.Server.Port)
	}
	if cfg.AI.LLM.Model != "local-override-model" {
		t.Errorf("AI.LLM.Model = %q, want %q", cfg.AI.LLM.Model, "local-override-model")
	}
	if err := cfg.ValidateLLM(); err == nil {
		t.Error("ValidateLLM() expected error when APIKey is empty, got nil")
	}
}
