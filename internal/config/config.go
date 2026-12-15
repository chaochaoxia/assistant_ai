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
	Enabled             bool `mapstructure:"enabled"`
	RequestsPerMinute   int  `mapstructure:"requests_per_minute"`
	AIRequestsPerMinute int  `mapstructure:"ai_requests_per_minute"`
	DailyAIQuota        int  `mapstructure:"daily_ai_quota"`
	DailyUploadQuota    int  `mapstructure:"daily_upload_quota"`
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
	PromptsDir string          `mapstructure:"prompts_dir"`
	Memory     MemoryConfig    `mapstructure:"memory"`
	Pipeline   PipelineConfig  `mapstructure:"pipeline"`
	LLM        LLMConfig       `mapstructure:"llm"`
	FastLLM    LLMConfig       `mapstructure:"fast_llm"`   // 可选：专门用于前置校验/优化的快模型；留空则复用 LLM
	VisionLLM  LLMConfig       `mapstructure:"vision_llm"` // 可选：多模态视觉模型；留空则复用 LLM（如 qwen4-max）
	Embedding  EmbeddingConfig `mapstructure:"embedding"`
	RAG        RAGConfig       `mapstructure:"rag"`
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

// EffectiveFastLLM 返回前置拦截器使用的模型配置（优先使用 fast_llm，未单独配置时复用主 LLM 并强制关闭思考模式）。
func (a AIConfig) EffectiveFastLLM() LLMConfig {
	disableThinking := false
	cfg := a.LLM
	if strings.TrimSpace(a.FastLLM.Model) != "" {
		cfg = a.FastLLM
		if strings.TrimSpace(cfg.APIKey) == "" {
			cfg.APIKey = a.LLM.APIKey
		}
		if strings.TrimSpace(cfg.BaseURL) == "" {
			cfg.BaseURL = a.LLM.BaseURL
		}
		if strings.TrimSpace(cfg.Provider) == "" {
			cfg.Provider = a.LLM.Provider
		}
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

// EffectiveVisionLLM 返回多模态视觉模型配置（未单独配置 vision_llm 时自动复用主 LLM）。
func (a AIConfig) EffectiveVisionLLM() LLMConfig {
	cfg := a.LLM
	if strings.TrimSpace(a.VisionLLM.Model) != "" {
		cfg = a.VisionLLM
		if strings.TrimSpace(cfg.APIKey) == "" {
			cfg.APIKey = a.LLM.APIKey
		}
		if strings.TrimSpace(cfg.BaseURL) == "" {
			cfg.BaseURL = a.LLM.BaseURL
		}
		if strings.TrimSpace(cfg.Provider) == "" {
			cfg.Provider = a.LLM.Provider
		}
		if cfg.Timeout <= 0 {
			cfg.Timeout = a.LLM.Timeout
		}
		if cfg.MaxTokens <= 0 {
			cfg.MaxTokens = a.LLM.MaxTokens
		}
		if cfg.EnableThinking == nil {
			cfg.EnableThinking = a.LLM.EnableThinking
		}
	}
	return cfg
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

// ValidateLLM 校验 LLM 最小必需配置。
func (c *Config) ValidateLLM() error {
	var missing []string
	if strings.TrimSpace(c.AI.LLM.APIKey) == "" {
		missing = append(missing, "ai.llm.api_key (env: AI_LLM_API_KEY)")
	}
	if strings.TrimSpace(c.AI.LLM.BaseURL) == "" {
		missing = append(missing, "ai.llm.base_url (env: AI_LLM_BASE_URL)")
	}
	if strings.TrimSpace(c.AI.LLM.Model) == "" {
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
		"ai.llm.provider":         "AI_LLM_PROVIDER",
		"ai.llm.base_url":         "AI_LLM_BASE_URL",
		"ai.llm.api_key":          "AI_LLM_API_KEY",
		"ai.llm.model":            "AI_LLM_MODEL",
		"ai.llm.enable_thinking":  "AI_LLM_ENABLE_THINKING",
		"ai.embedding.provider":   "AI_EMBEDDING_PROVIDER",
		"ai.embedding.base_url":   "AI_EMBEDDING_BASE_URL",
		"ai.embedding.api_key":    "AI_EMBEDDING_API_KEY",
		"ai.embedding.model":      "AI_EMBEDDING_MODEL",
		"ai.embedding.dimensions": "AI_EMBEDDING_DIMENSIONS",
	}
	for key, envKey := range bindings {
		_ = v.BindEnv(key, envKey)
	}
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
