package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadFromYAMLAndEnvOverride(t *testing.T) {
	t.Setenv("AI_QWEN_API_KEY", "")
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
	t.Setenv("AI_QWEN_API_KEY", "")
	t.Setenv("AI_DEEPSEEK_API_KEY", "")
	t.Setenv("AI_LLM_PROVIDER", "")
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

func TestDeepSeekAndQwenMultiProviderSwitch(t *testing.T) {
	t.Setenv("AI_LLM_PROVIDER", "ds")
	t.Setenv("AI_LLM_MODEL", "")
	t.Setenv("AI_LLM_API_KEY", "")
	t.Setenv("AI_QWEN_API_KEY", "qwen-test-key")
	t.Setenv("AI_DEEPSEEK_API_KEY", "ds-test-key")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}

	llmCfg := cfg.AI.EffectiveLLM()
	if llmCfg.Provider != "deepseek" || llmCfg.Model != "deepseek-flash" || llmCfg.APIKey != "ds-test-key" || !strings.Contains(llmCfg.BaseURL, "api.deepseek.com") {
		t.Fatalf("unexpected DeepSeek EffectiveLLM: %+v", llmCfg)
	}

	// 英雄攻略与三选一默认使用 deepseek-flash
	guideCfg := cfg.AI.EffectiveGuideLLM()
	if guideCfg.Provider != "deepseek" || guideCfg.Model != "deepseek-flash" || guideCfg.APIKey != "ds-test-key" {
		t.Fatalf("unexpected EffectiveGuideLLM: %+v", guideCfg)
	}

	// 视觉模型默认同样使用 deepseek-flash（已实测支持多模态截图）
	visionCfg := cfg.AI.EffectiveVisionLLM()
	if visionCfg.Provider != "deepseek" || visionCfg.Model != "deepseek-flash" || visionCfg.APIKey != "ds-test-key" {
		t.Fatalf("expected VisionLLM to default to deepseek-flash, got: %+v", visionCfg)
	}

	// 可用模型目录应同时暴露「Chase-Spark」与「Chase-Nova」（不暴露任何第三方厂商或底层模型名），且两者均支持视觉
	catalog := cfg.AI.BuildModelCatalog()
	if len(catalog.Models) < 2 {
		t.Fatalf("expected at least 2 models in catalog, got: %+v", catalog)
	}
	if catalog.DefaultChatModel != "chase-spark" || catalog.DefaultGuideModel != "chase-spark" || catalog.VisionModel != "chase-spark" {
		t.Fatalf("expected opaque chase-* defaults in catalog, got: %+v", catalog)
	}
	if catalog.Models[0].ID != "chase-spark" || catalog.Models[0].Label != "Chase-Spark" ||
		catalog.Models[1].ID != "chase-nova" || catalog.Models[1].Label != "Chase-Nova" {
		t.Fatalf("expected Chase-Spark & Chase-Nova options, got: %+v", catalog.Models)
	}
	for _, m := range catalog.Models {
		if !m.SupportsVision {
			t.Errorf("expected model %q to have SupportsVision=true", m.ID)
		}
	}
}
