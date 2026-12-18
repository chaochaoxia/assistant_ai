package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

const (
	defaultConfigPath = "configs/config.yaml"
	envConfigPathKey  = "APP_CONFIG_PATH"
)

// Config 为应用全局配置根结构。
type Config struct {
	App       AppConfig       `mapstructure:"app"`
	Server    ServerConfig    `mapstructure:"server"`
	Auth      AuthConfig      `mapstructure:"auth"`
	RateLimit RateLimitConfig `mapstructure:"rate_limit"`
	Database  DatabaseConfig  `mapstructure:"database"`
	Redis     RedisConfig     `mapstructure:"redis"`
	MCP       MCPConfig       `mapstructure:"mcp"`
	Log       LogConfig       `mapstructure:"log"`
	Storage   StorageConfig   `mapstructure:"storage"`
	AI        AIConfig        `mapstructure:"ai"`
}

type RateLimitConfig struct {
	Enabled               bool `mapstructure:"enabled"`
	RequestsPerMinute     int  `mapstructure:"requests_per_minute"`
	AIRequestsPerMinute   int  `mapstructure:"ai_requests_per_minute"`
	DailyAIQuota          int  `mapstructure:"daily_ai_quota"`
	DailyUploadQuota      int  `mapstructure:"daily_upload_quota"`
	GuestFeatureLimit     int  `mapstructure:"guest_feature_limit"`
	GuestQuotaTTLDays     int  `mapstructure:"guest_quota_ttl_days"`
	MaxUserConversations  int  `mapstructure:"max_user_conversations"`
	MaxGuestConversations int  `mapstructure:"max_guest_conversations"`
}

type RedisConfig struct {
	Addr         string        `mapstructure:"addr"`
	Password     string        `mapstructure:"password"`
	DB           int           `mapstructure:"db"`
	DialTimeout  time.Duration `mapstructure:"dial_timeout"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`
}

type MCPConfig struct {
	AramMayhem AramMayhemMCPConfig `mapstructure:"arammayhem"`
}

type AramMayhemMCPConfig struct {
	Enabled  bool          `mapstructure:"enabled"`
	Addr     string        `mapstructure:"addr"`
	Endpoint string        `mapstructure:"endpoint"`
	BaseURL  string        `mapstructure:"base_url"`
	PatchTTL time.Duration `mapstructure:"patch_ttl"`
	DataTTL  time.Duration `mapstructure:"data_ttl"`
	Timeout  time.Duration `mapstructure:"timeout"`
}

type StorageConfig struct {
	Driver              string        `mapstructure:"driver"`
	LocalDir            string        `mapstructure:"local_dir"`
	MaxFileSizeMB       int           `mapstructure:"max_file_size_mb"`
	MaxImagesPerRequest int           `mapstructure:"max_images_per_request"`
	RetentionDays       int           `mapstructure:"retention_days"`   // 原图保留天数（0 表示永久保留不清理）
	CleanupInterval     time.Duration `mapstructure:"cleanup_interval"` // 后台定时清理巡检间隔
}

// MaxFileSizeBytes 返回单文件最大字节数。
func (s StorageConfig) MaxFileSizeBytes() int64 {
	mb := s.MaxFileSizeMB
	if mb <= 0 {
		mb = 5
	}
	return int64(mb) * 1024 * 1024
}

type AuthConfig struct {
	Enabled     bool          `mapstructure:"enabled"`
	JWTSecret   string        `mapstructure:"jwt_secret"`
	TokenExpire time.Duration `mapstructure:"token_expire"`
}

type AppConfig struct {
	Name  string `mapstructure:"name"`
	Env   string `mapstructure:"env"`
	Debug bool   `mapstructure:"debug"`
}

type ServerConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	ReadTimeout     time.Duration `mapstructure:"read_timeout"`
	WriteTimeout    time.Duration `mapstructure:"write_timeout"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
}

// Addr 返回监听地址（host:port）。
func (s ServerConfig) Addr() string {
	return fmt.Sprintf("%s:%d", s.Host, s.Port)
}

type DatabaseConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	User            string        `mapstructure:"user"`
	Password        string        `mapstructure:"password"`
	DBName          string        `mapstructure:"dbname"`
	SSLMode         string        `mapstructure:"sslmode"`
	TimeZone        string        `mapstructure:"timezone"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
}

// DSN 返回 PostgreSQL 连接串（适用于 GORM postgres 驱动）。
func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s TimeZone=%s",
		d.Host, d.Port, d.User, d.Password, d.DBName, d.SSLMode, d.TimeZone,
	)
}

type LogConfig struct {
	Level      string `mapstructure:"level"`
	Format     string `mapstructure:"format"`
	Output     string `mapstructure:"output"`
	Filename   string `mapstructure:"filename"`
	MaxSize    int    `mapstructure:"max_size"`
	MaxBackups int    `mapstructure:"max_backups"`
	MaxAge     int    `mapstructure:"max_age"`
	Compress   bool   `mapstructure:"compress"`
}

type AIConfig struct {
	PromptsDir string                       `mapstructure:"prompts_dir"`
	Memory     MemoryConfig                 `mapstructure:"memory"`
	Pipeline   PipelineConfig               `mapstructure:"pipeline"`
	Providers  map[string]LLMProviderConfig `mapstructure:"providers"`  // 多厂商预设（如 qwen / deepseek），按 provider 一键切换
	LLM        LLMConfig                    `mapstructure:"llm"`        // 默认对话模型
	GuideLLM   LLMConfig                    `mapstructure:"guide_llm"`  // 可选：英雄攻略与海克斯三选一默认模型（如 deepseek-flash）
	FastLLM    LLMConfig                    `mapstructure:"fast_llm"`   // 可选：专门用于前置校验/优化的快模型；留空则复用 LLM
	VisionLLM  LLMConfig                    `mapstructure:"vision_llm"` // 可选：多模态视觉默认模型（如 deepseek-flash）；留空则复用 LLM
	Embedding  EmbeddingConfig              `mapstructure:"embedding"`
	RAG        RAGConfig                    `mapstructure:"rag"`
}

// ModelOption 暴露给前端模型选择下拉框的完全脱敏元信息（不对外暴露任何厂商或底层模型名称）。
type ModelOption struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	SupportsVision bool   `json:"supports_vision"`
	Description    string `json:"description"`
}

// ModelCatalog 描述当前后端已激活可用的模型列表及默认配置。
type ModelCatalog struct {
	DefaultChatModel  string        `json:"default_chat_model"`
	DefaultGuideModel string        `json:"default_guide_model"`
	VisionModel       string        `json:"vision_model"`
	Models            []ModelOption `json:"models"`
}

// LLMProviderConfig 定义单个大模型厂商的公共连接参数（base_url / api_key / default_model）。
type LLMProviderConfig struct {
	BaseURL      string `mapstructure:"base_url"`
	APIKey       string `mapstructure:"api_key"`
	DefaultModel string `mapstructure:"default_model"`
}

// NormalizeProviderName 归一化常见厂商简写（如 ds -> deepseek）。
func NormalizeProviderName(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "ds", "deepseek":
		return "deepseek"
	case "qwen", "dashscope", "aliyun":
		return "qwen"
	default:
		return strings.ToLower(strings.TrimSpace(provider))
	}
}

type RAGConfig struct {
	Enabled       bool    `mapstructure:"enabled"`
	TopK          int     `mapstructure:"top_k"`
	MinScore      float64 `mapstructure:"min_score"`
	MaxChunkChars int     `mapstructure:"max_chunk_chars"`
}

type MemoryConfig struct {
	MaxMessages int `mapstructure:"max_messages"`
}

type PipelineConfig struct {
	BlockedWordsFile   string        `mapstructure:"blocked_words_file"`
	DictionaryFile     string        `mapstructure:"dictionary_file"`
	EnableGuard        bool          `mapstructure:"enable_guard"`
	EnableLLMGuard     bool          `mapstructure:"enable_llm_guard"`
	EnableOptimizer    bool          `mapstructure:"enable_optimizer"`
	EnableLLMOptimizer bool          `mapstructure:"enable_llm_optimizer"`
	Timeout            time.Duration `mapstructure:"timeout"`
}

// EffectiveLLM 解析主对话模型配置：支持仅切换 provider（如 qwen <-> deepseek/ds）即自动匹配对应厂商的 base_url、api_key 与默认模型。
func (a AIConfig) EffectiveLLM() LLMConfig {
	return a.resolveLLMConfig(a.LLM, LLMConfig{})
}

// EffectiveGuideLLM 解析英雄攻略与海克斯三选一默认模型配置（优先使用 ai.guide_llm，未单独配置时复用 EffectiveLLM）。
func (a AIConfig) EffectiveGuideLLM() LLMConfig {
	base := a.EffectiveLLM()
	if strings.TrimSpace(a.GuideLLM.Provider) == "" && strings.TrimSpace(a.GuideLLM.Model) == "" {
		return base
	}
	cfg := a.resolveLLMConfig(a.GuideLLM, base)
	if cfg.Timeout <= 0 {
		cfg.Timeout = base.Timeout
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = base.MaxTokens
	}
	if cfg.EnableThinking == nil {
		cfg.EnableThinking = base.EnableThinking
	}
	if cfg.Temperature <= 0 {
		cfg.Temperature = base.Temperature
	}
	return cfg
}

// AvailableChatConfigs 返回所有已配置密钥、可供前端自由对话动态切换的厂商模型配置（保持固定展示顺序：deepseek 优先，其次 qwen，再其次其它）。
func (a AIConfig) AvailableChatConfigs() []LLMConfig {
	base := a.EffectiveLLM()
	order := []string{"deepseek", "qwen"}
	seen := make(map[string]struct{})
	var out []LLMConfig

	tryAdd := func(provider string) {
		p := NormalizeProviderName(provider)
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		raw := LLMConfig{
			Provider:       p,
			Temperature:    base.Temperature,
			MaxTokens:      base.MaxTokens,
			EnableThinking: base.EnableThinking,
			Timeout:        base.Timeout,
		}
		resolved := a.resolveLLMConfig(raw, LLMConfig{})
		if strings.TrimSpace(resolved.APIKey) == "" || strings.TrimSpace(resolved.BaseURL) == "" || strings.TrimSpace(resolved.Model) == "" {
			return
		}
		seen[p] = struct{}{}
		out = append(out, resolved)
	}

	for _, p := range order {
		tryAdd(p)
	}
	for p := range a.Providers {
		tryAdd(p)
	}
	// 确保主模型本身一定在列表里
	if strings.TrimSpace(base.APIKey) != "" && strings.TrimSpace(base.Model) != "" {
		if _, ok := seen[base.Provider]; !ok {
			out = append(out, base)
		}
	}
	return out
}

// ModelSupportsVision 判断指定厂商与模型是否原生支持多模态截图输入。
func ModelSupportsVision(provider, model string) bool {
	p := NormalizeProviderName(provider)
	m := strings.ToLower(strings.TrimSpace(model))
	switch p {
	case "deepseek":
		return strings.Contains(m, "flash") || strings.Contains(m, "vl") || strings.Contains(m, "vision")
	case "qwen":
		return true
	default:
		return strings.Contains(m, "vl") || strings.Contains(m, "vision") || strings.Contains(m, "flash")
	}
}

// PublicModelAlias 将内部厂商/模型名映射为对外抽象引擎 ID 与展示名（仅后端内部路由感知真实模型）。
func PublicModelAlias(provider, model string) (id string, label string) {
	p := NormalizeProviderName(provider)
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case p == "deepseek" || strings.Contains(m, "deepseek") || m == "ds" || m == "chase-spark":
		return "chase-spark", "Chase-Spark"
	case p == "qwen" || strings.Contains(m, "qwen") || m == "chase-nova":
		return "chase-nova", "Chase-Nova"
	default:
		if p != "" {
			return "chase-" + p, "Chase-" + strings.ToUpper(p[:1]) + p[1:]
		}
		return "chase-spark", "Chase-Spark"
	}
}

// PublicModelID 返回对外公开的抽象引擎 ID（chase-spark / chase-nova）。
func PublicModelID(provider, model string) string {
	id, _ := PublicModelAlias(provider, model)
	return id
}

// BuildModelCatalog 构造暴露给前端 GET /api/v1/models 的抽象引擎目录（对外仅暴露 Chase-Spark / Chase-Nova，彻底隔离底层厂商与模型名）。
func (a AIConfig) BuildModelCatalog() ModelCatalog {
	chatCfg := a.EffectiveLLM()
	guideCfg := a.EffectiveGuideLLM()
	visionCfg := a.EffectiveVisionLLM()

	cfgs := a.AvailableChatConfigs()
	opts := make([]ModelOption, 0, len(cfgs))
	for _, c := range cfgs {
		id, label := PublicModelAlias(c.Provider, c.Model)
		desc := "通用实战问答引擎"
		supportsVision := ModelSupportsVision(c.Provider, c.Model)
		switch id {
		case "chase-spark":
			if supportsVision {
				desc = "极速响应，适合快速问答、攻略与截图识图"
			} else {
				desc = "极速响应，适合快速问答与攻略生成"
			}
		case "chase-nova":
			desc = "旗舰综合，擅长复杂局势分析与截图识图"
		}
		opts = append(opts, ModelOption{
			ID:             id,
			Label:          label,
			SupportsVision: supportsVision,
			Description:    desc,
		})
	}
	return ModelCatalog{
		DefaultChatModel:  PublicModelID(chatCfg.Provider, chatCfg.Model),
		DefaultGuideModel: PublicModelID(guideCfg.Provider, guideCfg.Model),
		VisionModel:       PublicModelID(visionCfg.Provider, visionCfg.Model),
		Models:            opts,
	}
}

// EffectiveFastLLM 返回前置拦截器使用的模型配置（优先使用 fast_llm，未单独配置时复用主 LLM 并强制关闭思考模式）。
func (a AIConfig) EffectiveFastLLM() LLMConfig {
	disableThinking := false
	base := a.EffectiveLLM()
	var cfg LLMConfig
	if strings.TrimSpace(a.FastLLM.Model) != "" || strings.TrimSpace(a.FastLLM.Provider) != "" {
		cfg = a.resolveLLMConfig(a.FastLLM, base)
	} else {
		cfg = base
	}
	cfg.EnableThinking = &disableThinking
	cfg.Temperature = 0.1
	if cfg.MaxTokens <= 0 || cfg.MaxTokens > 1024 {
		cfg.MaxTokens = 1024
	}
	if a.Pipeline.Timeout > 0 {
		cfg.Timeout = a.Pipeline.Timeout
	}
	return cfg
}

// EffectiveVisionLLM 返回多模态视觉默认模型配置（默认 deepseek-flash；未单独配置 vision_llm 时自动复用主 LLM）。
func (a AIConfig) EffectiveVisionLLM() LLMConfig {
	base := a.EffectiveLLM()
	if strings.TrimSpace(a.VisionLLM.Model) == "" && strings.TrimSpace(a.VisionLLM.Provider) == "" {
		return base
	}
	cfg := a.resolveLLMConfig(a.VisionLLM, base)
	if cfg.Timeout <= 0 {
		cfg.Timeout = base.Timeout
	}
	if cfg.MaxTokens <= 0 {
		cfg.MaxTokens = base.MaxTokens
	}
	if cfg.EnableThinking == nil {
		cfg.EnableThinking = base.EnableThinking
	}
	if cfg.Temperature <= 0 {
		cfg.Temperature = base.Temperature
	}
	return cfg
}

func (a AIConfig) resolveLLMConfig(raw, fallback LLMConfig) LLMConfig {
	cfg := raw
	cfg.Provider = NormalizeProviderName(cfg.Provider)
	if cfg.Provider == "" {
		cfg.Provider = NormalizeProviderName(fallback.Provider)
	}

	if prof, ok := a.lookupProvider(cfg.Provider); ok {
		if strings.TrimSpace(cfg.BaseURL) == "" {
			cfg.BaseURL = strings.TrimSpace(prof.BaseURL)
		}
		if strings.TrimSpace(cfg.Model) == "" {
			cfg.Model = strings.TrimSpace(prof.DefaultModel)
		}
		// 若当前 key 为空，或与其它厂商预设 key 冲突（如旧环境变量 AI_LLM_API_KEY 存着 qwen 密钥但切到了 deepseek），优先使用当前厂商密钥
		useProviderKey := strings.TrimSpace(cfg.APIKey) == "" || a.belongsToOtherProvider(cfg.Provider, cfg.APIKey)
		if useProviderKey &&
			strings.TrimSpace(prof.APIKey) != "" &&
			(strings.TrimSpace(prof.BaseURL) == "" || strings.EqualFold(strings.TrimSpace(cfg.BaseURL), strings.TrimSpace(prof.BaseURL))) {
			cfg.APIKey = strings.TrimSpace(prof.APIKey)
		}
	}

	// 同厂商回退继承 fallback（如 vision_llm / fast_llm 复用主 LLM 密钥与地址）
	if fallback.Provider != "" && (cfg.Provider == "" || cfg.Provider == NormalizeProviderName(fallback.Provider)) {
		if strings.TrimSpace(cfg.APIKey) == "" {
			cfg.APIKey = fallback.APIKey
		}
		if strings.TrimSpace(cfg.BaseURL) == "" {
			cfg.BaseURL = fallback.BaseURL
		}
		if strings.TrimSpace(cfg.Model) == "" {
			cfg.Model = fallback.Model
		}
	}

	// 兼容旧版单密钥环境变量 AI_LLM_API_KEY（仅当目标是主配置同厂商时生效）
	if strings.TrimSpace(cfg.APIKey) == "" && cfg.Provider == NormalizeProviderName(a.LLM.Provider) {
		cfg.APIKey = strings.TrimSpace(a.LLM.APIKey)
	}
	// DeepSeek 兜底默认地址与模型（防止只配了 AI_LLM_PROVIDER=deepseek 和 AI_DEEPSEEK_API_KEY）
	if cfg.Provider == "deepseek" {
		if strings.TrimSpace(cfg.BaseURL) == "" {
			cfg.BaseURL = "https://api.deepseek.com/v1"
		}
		if strings.TrimSpace(cfg.Model) == "" {
			cfg.Model = "deepseek-flash"
		}
	}
	return cfg
}

func (a AIConfig) lookupProvider(name string) (LLMProviderConfig, bool) {
	if len(a.Providers) == 0 || name == "" {
		return LLMProviderConfig{}, false
	}
	if prof, ok := a.Providers[name]; ok {
		return prof, true
	}
	for k, prof := range a.Providers {
		if NormalizeProviderName(k) == name {
			return prof, true
		}
	}
	return LLMProviderConfig{}, false
}

func (a AIConfig) belongsToOtherProvider(targetProvider, apiKey string) bool {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return false
	}
	for k, prof := range a.Providers {
		if NormalizeProviderName(k) != targetProvider && strings.TrimSpace(prof.APIKey) == apiKey {
			return true
		}
	}
	return false
}

type LLMConfig struct {
	Provider       string        `mapstructure:"provider"`
	BaseURL        string        `mapstructure:"base_url"`
	APIKey         string        `mapstructure:"api_key"`
	Model          string        `mapstructure:"model"`
	Temperature    float32       `mapstructure:"temperature"`
	MaxTokens      int           `mapstructure:"max_tokens"`
	EnableThinking *bool         `mapstructure:"enable_thinking"`
	Timeout        time.Duration `mapstructure:"timeout"`
}

type EmbeddingConfig struct {
	Provider   string        `mapstructure:"provider"`
	BaseURL    string        `mapstructure:"base_url"`
	APIKey     string        `mapstructure:"api_key"`
	Model      string        `mapstructure:"model"`
	Dimensions int           `mapstructure:"dimensions"`
	Timeout    time.Duration `mapstructure:"timeout"`
}

// Load 加载配置，优先级从低到高：
// 1. 内置默认值
// 2. configs/config.yaml（或传入路径 / APP_CONFIG_PATH）
// 3. configs/config.local.yaml（如存在，本地覆盖）
// 4. .env 文件（如存在，仅填充尚未设置的环境变量）
// 5. 系统环境变量（最高优先级）
func Load(configPath ...string) (*Config, error) {
	// 加载项目根目录的 .env（不存在时忽略，不覆盖系统已设置的环境变量）
	loadDotEnv()

	v := viper.New()
	setDefaults(v)

	cfgPath := resolveConfigPath(configPath...)
	v.SetConfigFile(cfgPath)
	v.SetConfigType("yaml")

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config file %q failed: %w", cfgPath, err)
	}

	// 若同级目录存在 config.local.yaml，则合并覆盖
	localPath := localOverridePath(cfgPath)
	if _, err := os.Stat(localPath); err == nil {
		v.SetConfigFile(localPath)
		if err := v.MergeInConfig(); err != nil {
			return nil, fmt.Errorf("merge local config file %q failed: %w", localPath, err)
		}
	}

	bindEnvVars(v)

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config failed: %w", err)
	}

	return &cfg, nil
}

// ValidateLLM 校验 LLM 最小必需配置（基于解析后的 EffectiveLLM）。
func (c *Config) ValidateLLM() error {
	llmCfg := c.AI.EffectiveLLM()
	var missing []string
	if strings.TrimSpace(llmCfg.APIKey) == "" {
		missing = append(missing, "ai.llm.api_key (env: AI_LLM_API_KEY / AI_QWEN_API_KEY / AI_DEEPSEEK_API_KEY)")
	}
	if strings.TrimSpace(llmCfg.BaseURL) == "" {
		missing = append(missing, "ai.llm.base_url (env: AI_LLM_BASE_URL)")
	}
	if strings.TrimSpace(llmCfg.Model) == "" {
		missing = append(missing, "ai.llm.model (env: AI_LLM_MODEL)")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required llm config: %s", strings.Join(missing, ", "))
	}
	return nil
}

// ValidateDatabase 校验 PostgreSQL 最小必需配置。
func (c *Config) ValidateDatabase() error {
	var missing []string
	if strings.TrimSpace(c.Database.Host) == "" {
		missing = append(missing, "database.host (env: DB_HOST)")
	}
	if c.Database.Port <= 0 {
		missing = append(missing, "database.port (env: DB_PORT)")
	}
	if strings.TrimSpace(c.Database.User) == "" {
		missing = append(missing, "database.user (env: DB_USER)")
	}
	if strings.TrimSpace(c.Database.DBName) == "" {
		missing = append(missing, "database.dbname (env: DB_NAME)")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required database config: %s", strings.Join(missing, ", "))
	}
	return nil
}

// Validate 执行完整启动配置校验。
func (c *Config) Validate() error {
	return errors.Join(c.ValidateLLM(), c.ValidateDatabase())
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("app.name", "assistant_ai")
	v.SetDefault("app.env", "dev")
	v.SetDefault("app.debug", true)

	v.SetDefault("server.host", "0.0.0.0")
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.read_timeout", "30s")
	v.SetDefault("server.write_timeout", "0s")
	v.SetDefault("server.shutdown_timeout", "10s")

	v.SetDefault("auth.enabled", true)
	v.SetDefault("auth.token_expire", "168h")

	v.SetDefault("rate_limit.enabled", true)
	v.SetDefault("rate_limit.requests_per_minute", 60)
	v.SetDefault("rate_limit.ai_requests_per_minute", 20)
	v.SetDefault("rate_limit.daily_ai_quota", 200)
	v.SetDefault("rate_limit.daily_upload_quota", 50)
	v.SetDefault("rate_limit.guest_feature_limit", 3)
	v.SetDefault("rate_limit.guest_quota_ttl_days", 30)
	v.SetDefault("rate_limit.max_user_conversations", 30)
	v.SetDefault("rate_limit.max_guest_conversations", 3)

	v.SetDefault("database.host", "127.0.0.1")
	v.SetDefault("database.port", 5432)
	v.SetDefault("database.user", "postgres")
	v.SetDefault("database.dbname", "assistant_ai")
	v.SetDefault("database.sslmode", "disable")
	v.SetDefault("database.timezone", "Asia/Shanghai")
	v.SetDefault("database.max_idle_conns", 10)
	v.SetDefault("database.max_open_conns", 50)
	v.SetDefault("database.conn_max_lifetime", "1h")

	v.SetDefault("redis.addr", "127.0.0.1:6379")
	v.SetDefault("redis.db", 0)
	v.SetDefault("redis.dial_timeout", "5s")
	v.SetDefault("redis.read_timeout", "3s")
	v.SetDefault("redis.write_timeout", "3s")

	v.SetDefault("mcp.arammayhem.enabled", true)
	v.SetDefault("mcp.arammayhem.addr", "127.0.0.1:8081")
	v.SetDefault("mcp.arammayhem.endpoint", "http://127.0.0.1:8081/mcp")
	v.SetDefault("mcp.arammayhem.base_url", "https://arammayhem.com")
	v.SetDefault("mcp.arammayhem.patch_ttl", "30m")
	v.SetDefault("mcp.arammayhem.data_ttl", "12h")
	v.SetDefault("mcp.arammayhem.timeout", "20s")

	v.SetDefault("log.level", "info")
	v.SetDefault("log.format", "console")
	v.SetDefault("log.output", "stdout")
	v.SetDefault("log.filename", "logs/app.log")
	v.SetDefault("log.max_size", 100)
	v.SetDefault("log.max_backups", 7)
	v.SetDefault("log.max_age", 30)
	v.SetDefault("log.compress", true)

	v.SetDefault("storage.driver", "local")
	v.SetDefault("storage.local_dir", "uploads")
	v.SetDefault("storage.max_file_size_mb", 5)
	v.SetDefault("storage.max_images_per_request", 3)
	v.SetDefault("storage.retention_days", 7)
	v.SetDefault("storage.cleanup_interval", "6h")

	v.SetDefault("ai.prompts_dir", "prompts")
	v.SetDefault("ai.memory.max_messages", 20)
	v.SetDefault("ai.pipeline.blocked_words_file", "configs/blocked_words.txt")
	v.SetDefault("ai.pipeline.dictionary_file", "configs/lol_dictionary.yaml")
	v.SetDefault("ai.pipeline.enable_guard", true)
	v.SetDefault("ai.pipeline.enable_llm_guard", true)
	v.SetDefault("ai.pipeline.enable_optimizer", true)
	v.SetDefault("ai.pipeline.enable_llm_optimizer", true)
	v.SetDefault("ai.pipeline.timeout", "15s")
	v.SetDefault("ai.llm.provider", "qwen")
	v.SetDefault("ai.llm.temperature", 0.7)
	v.SetDefault("ai.llm.max_tokens", 8192)
	v.SetDefault("ai.llm.enable_thinking", false)
	v.SetDefault("ai.llm.timeout", "120s")
	v.SetDefault("ai.embedding.dimensions", 2048)
	v.SetDefault("ai.embedding.timeout", "30s")
	v.SetDefault("ai.rag.enabled", true)
	v.SetDefault("ai.rag.top_k", 4)
	v.SetDefault("ai.rag.min_score", 0.35)
	v.SetDefault("ai.rag.max_chunk_chars", 800)
}

func bindEnvVars(v *viper.Viper) {
	v.SetEnvPrefix("ASSISTANT")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	// 常用简短环境变量别名
	bindings := map[string]string{
		"app.env":                 "APP_ENV",
		"app.debug":               "APP_DEBUG",
		"server.host":             "SERVER_HOST",
		"server.port":             "SERVER_PORT",
		"auth.enabled":                      "AUTH_ENABLED",
		"auth.jwt_secret":                   "AUTH_JWT_SECRET",
		"auth.token_expire":                 "AUTH_TOKEN_EXPIRE",
		"rate_limit.enabled":                "RATE_LIMIT_ENABLED",
		"rate_limit.requests_per_minute":    "RATE_LIMIT_RPM",
		"rate_limit.ai_requests_per_minute": "RATE_LIMIT_AI_RPM",
		"rate_limit.daily_ai_quota":         "RATE_LIMIT_DAILY_AI",
		"rate_limit.daily_upload_quota":     "RATE_LIMIT_DAILY_UPLOAD",
		"rate_limit.guest_feature_limit":     "RATE_LIMIT_GUEST_FEATURE_LIMIT",
		"rate_limit.guest_quota_ttl_days":    "RATE_LIMIT_GUEST_QUOTA_TTL_DAYS",
		"rate_limit.max_user_conversations":  "RATE_LIMIT_MAX_USER_CONVERSATIONS",
		"rate_limit.max_guest_conversations": "RATE_LIMIT_MAX_GUEST_CONVERSATIONS",
		"database.host":           "DB_HOST",
		"database.port":           "DB_PORT",
		"database.user":           "DB_USER",
		"database.password":       "DB_PASSWORD",
		"database.dbname":         "DB_NAME",
		"database.sslmode":        "DB_SSLMODE",
		"database.timezone":       "DB_TIMEZONE",
		"redis.addr":              "REDIS_ADDR",
		"redis.password":          "REDIS_PASSWORD",
		"redis.db":                "REDIS_DB",
		"mcp.arammayhem.addr":       "MCP_ARAMMAYHEM_ADDR",
		"mcp.arammayhem.endpoint":   "MCP_ARAMMAYHEM_ENDPOINT",
		"storage.retention_days":    "STORAGE_RETENTION_DAYS",
		"storage.cleanup_interval":  "STORAGE_CLEANUP_INTERVAL",
		"log.level":               "LOG_LEVEL",
		"log.format":              "LOG_FORMAT",
		"log.output":              "LOG_OUTPUT",
		"ai.prompts_dir":          "AI_PROMPTS_DIR",
		"ai.llm.provider":                     "AI_LLM_PROVIDER",
		"ai.llm.base_url":                     "AI_LLM_BASE_URL",
		"ai.llm.api_key":                      "AI_LLM_API_KEY",
		"ai.llm.model":                        "AI_LLM_MODEL",
		"ai.llm.enable_thinking":              "AI_LLM_ENABLE_THINKING",
		"ai.guide_llm.provider":               "AI_GUIDE_LLM_PROVIDER",
		"ai.guide_llm.model":                  "AI_GUIDE_LLM_MODEL",
		"ai.guide_llm.api_key":                "AI_GUIDE_LLM_API_KEY",
		"ai.providers.qwen.base_url":          "AI_QWEN_BASE_URL",
		"ai.providers.qwen.api_key":           "AI_QWEN_API_KEY",
		"ai.providers.qwen.default_model":     "AI_QWEN_MODEL",
		"ai.providers.deepseek.base_url":      "AI_DEEPSEEK_BASE_URL",
		"ai.providers.deepseek.api_key":       "AI_DEEPSEEK_API_KEY",
		"ai.providers.deepseek.default_model": "AI_DEEPSEEK_MODEL",
		"ai.fast_llm.provider":                "AI_FAST_LLM_PROVIDER",
		"ai.fast_llm.base_url":                "AI_FAST_LLM_BASE_URL",
		"ai.fast_llm.api_key":                 "AI_FAST_LLM_API_KEY",
		"ai.fast_llm.model":                   "AI_FAST_LLM_MODEL",
		"ai.vision_llm.provider":              "AI_VISION_LLM_PROVIDER",
		"ai.vision_llm.base_url":              "AI_VISION_LLM_BASE_URL",
		"ai.vision_llm.api_key":               "AI_VISION_LLM_API_KEY",
		"ai.vision_llm.model":                 "AI_VISION_LLM_MODEL",
		"ai.embedding.provider":   "AI_EMBEDDING_PROVIDER",
		"ai.embedding.base_url":   "AI_EMBEDDING_BASE_URL",
		"ai.embedding.api_key":    "AI_EMBEDDING_API_KEY",
		"ai.embedding.model":      "AI_EMBEDDING_MODEL",
		"ai.embedding.dimensions": "AI_EMBEDDING_DIMENSIONS",
	}
	for key, envKey := range bindings {
		_ = v.BindEnv(key, envKey)
	}
	// 同时兼容通用 DEEPSEEK_API_KEY 环境变量名
	_ = v.BindEnv("ai.providers.deepseek.api_key", "AI_DEEPSEEK_API_KEY", "DEEPSEEK_API_KEY")
}

func resolveConfigPath(configPath ...string) string {
	if len(configPath) > 0 && strings.TrimSpace(configPath[0]) != "" {
		return configPath[0]
	}
	if envPath := strings.TrimSpace(os.Getenv(envConfigPathKey)); envPath != "" {
		return envPath
	}
	if _, err := os.Stat(defaultConfigPath); err == nil {
		return defaultConfigPath
	}
	if root := findProjectRoot(); root != "" {
		candidate := filepath.Join(root, defaultConfigPath)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return defaultConfigPath
}

func localOverridePath(cfgPath string) string {
	ext := filepath.Ext(cfgPath)
	base := strings.TrimSuffix(cfgPath, ext)
	if ext == "" {
		return cfgPath + ".local.yaml"
	}
	return base + ".local" + ext
}

func loadDotEnv() {
	if _, err := os.Stat(".env"); err == nil {
		_ = godotenv.Load(".env")
		return
	}
	if root := findProjectRoot(); root != "" {
		envPath := filepath.Join(root, ".env")
		if _, err := os.Stat(envPath); err == nil {
			_ = godotenv.Load(envPath)
		}
	}
}

func findProjectRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
