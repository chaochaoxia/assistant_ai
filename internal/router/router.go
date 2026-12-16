package router

import (
	"context"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/config"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/database"
	"assistant_ai/internal/pkg/ratelimit"
	"assistant_ai/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// Dependencies 路由层所需的基础设施与处理器依赖。
type Dependencies struct {
	Logger           *zap.Logger
	DB               *gorm.DB
	RedisPinger      func(context.Context) error
	MCPPinger        func(context.Context) error
	RateLimiter      *ratelimit.Limiter
	RateLimitConfig  config.RateLimitConfig
	JWTManager       *auth.JWTManager
	AuthDisabled     bool   // 默认 false（开启鉴权）；对应配置 auth.enabled=false
	DefaultUserID    string // AuthDisabled=true 且未传 Token/X-User-ID 时的默认调试用户 ID
	PromptRegistry   *prompt.Registry
	ModelCatalog     config.ModelCatalog
	AuthHandler      *handler.AuthHandler
	ChatHandler      *handler.ChatHandler
	GuideHandler     *handler.GuideHandler
	FileHandler      *handler.FileHandler
	KnowledgeHandler *handler.KnowledgeHandler
	AssetHandler     *handler.AssetHandler
	SeasonHandler    *handler.SeasonHandler
	Debug            bool
}

// New 创建并配置 Gin 引擎（不使用 gin.Default，统一使用 Zap 中间件）。
func New(deps Dependencies) *gin.Engine {
	if !deps.Debug {
		gin.SetMode(gin.ReleaseMode)
	}

	engine := gin.New()
	engine.Use(
		RequestIDMiddleware(),
		ZapLoggerMiddleware(deps.Logger),
		ZapRecoveryMiddleware(deps.Logger),
		CORSMiddleware(),
	)

	// 基础健康检查（公开）：检测 PostgreSQL / Redis / MCP Server 实时状态
	engine.GET("/healthz", func(c *gin.Context) {
		dbStatus := "not_configured"
		if deps.DB != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := database.Ping(ctx, deps.DB); err != nil {
				dbStatus = "unhealthy"
			} else {
				dbStatus = "ok"
			}
		}

		redisStatus := "not_configured"
		if deps.RedisPinger != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := deps.RedisPinger(ctx); err != nil {
				redisStatus = "unhealthy"
			} else {
				redisStatus = "ok"
			}
		}

		mcpStatus := "not_configured"
		if deps.MCPPinger != nil {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()
			if err := deps.MCPPinger(ctx); err != nil {
				mcpStatus = "unhealthy"
			} else {
				mcpStatus = "ok"
			}
		}

		promptCount := 0
		if deps.PromptRegistry != nil {
			promptCount = len(deps.PromptRegistry.List())
		}

		response.OK(c, gin.H{
			"status":       "ok",
			"database":     dbStatus,
			"redis":        redisStatus,
			"mcp":          mcpStatus,
			"auth_enabled": !deps.AuthDisabled,
			"prompt_count": promptCount,
		})
	})

	authHandler := deps.AuthHandler
	if authHandler == nil {
		authHandler = handler.NewAuthHandler(nil, deps.Logger)
	}
	chatHandler := deps.ChatHandler
	if chatHandler == nil {
		chatHandler = handler.NewChatHandler(nil, deps.Logger)
	}
	guideHandler := deps.GuideHandler
	if guideHandler == nil {
		guideHandler = handler.NewGuideHandler(nil, deps.Logger)
	}
	fileHandler := deps.FileHandler
	if fileHandler == nil {
		fileHandler = handler.NewFileHandler(nil, deps.Logger)
	}
	knowledgeHandler := deps.KnowledgeHandler
	if knowledgeHandler == nil {
		knowledgeHandler = handler.NewKnowledgeHandler(nil, deps.Logger)
	}
	assetHandler := deps.AssetHandler
	if assetHandler == nil {
		assetHandler = handler.NewAssetHandler(nil, deps.Logger)
	}
	seasonHandler := deps.SeasonHandler
	if seasonHandler == nil {
		seasonHandler = handler.NewSeasonHandler(nil, deps.Logger)
	}

	v1 := engine.Group("/api/v1")
	{
		// 公开接口：提示词元信息、游戏图标资源字典、用户注册与登录
		v1.GET("/prompts", func(c *gin.Context) {
			if deps.PromptRegistry == nil {
				response.OK(c, []prompt.TemplateMeta{})
				return
			}
			response.OK(c, deps.PromptRegistry.List())
		})
		v1.GET("/assets/catalog", assetHandler.GetCatalog)
		v1.GET("/season/active", seasonHandler.GetActive)
		v1.GET("/models", func(c *gin.Context) {
			response.OK(c, deps.ModelCatalog)
		})

		authGroup := v1.Group("/auth")
		{
			authGroup.POST("/register", authHandler.Register)
			authGroup.POST("/login", authHandler.Login)
		}

		// 受 JWT 保护的多用户隔离接口（可通过 auth.enabled 开关控制），附加基于 Redis 的限流与配额保护
		protected := v1.Group("")
		protected.Use(JWTAuthMiddleware(deps.JWTManager, !deps.AuthDisabled, deps.DefaultUserID))

		var activeLimiter *ratelimit.Limiter
		if deps.RateLimitConfig.Enabled && deps.RateLimiter != nil {
			activeLimiter = deps.RateLimiter
			protected.Use(RateLimitMiddleware(activeLimiter, "global", deps.RateLimitConfig.RequestsPerMinute))
		}
		aiLimitMW := RateLimitMiddleware(activeLimiter, "ai", deps.RateLimitConfig.AIRequestsPerMinute)
		aiDailyMW := DailyQuotaMiddleware(activeLimiter, "ai", deps.RateLimitConfig.DailyAIQuota)
		uploadDailyMW := DailyQuotaMiddleware(activeLimiter, "upload", deps.RateLimitConfig.DailyUploadQuota)

		{
			protected.GET("/auth/me", authHandler.Me)

			// 文件上传与多用户隔离预览（支持局内截图上传）
			files := protected.Group("/files")
			{
				files.POST("/upload", uploadDailyMW, fileHandler.Upload)
				files.GET("/:id", fileHandler.Get)
			}

			// RAG 知识库文档管理、混合检索与版本同步（公共知识导入与版本同步仅管理员可操作）
			knowledge := protected.Group("/knowledge")
			{
				knowledge.POST("/documents", knowledgeHandler.IngestDocument)
				knowledge.GET("/documents", knowledgeHandler.ListDocuments)
				knowledge.DELETE("/documents/:id", knowledgeHandler.DeleteDocument)
				knowledge.POST("/search", knowledgeHandler.Search)
				knowledge.POST("/sync-patch", RequireAdminMiddleware(), knowledgeHandler.SyncPatch)
			}

			// 管理员大赛季版本配置与热切换（4.0 -> 5.0 零改代码生效）
			adminSeasons := protected.Group("/admin/seasons")
			adminSeasons.Use(RequireAdminMiddleware())
			{
				adminSeasons.GET("", seasonHandler.List)
				adminSeasons.PUT("/:version", seasonHandler.Upsert)
				adminSeasons.POST("/:version/activate", seasonHandler.Activate)
			}

			// 攻略生成与海克斯决策（支持可选 conversation_id 落库、截图识别及动态 MCP 联动）
			guides := protected.Group("/guides")
			{
				guides.POST("/champion", aiLimitMW, aiDailyMW, guideHandler.GenerateChampionGuide)
				guides.POST("/augment-pick", aiLimitMW, aiDailyMW, guideHandler.PickAugment)
			}

			// 多轮对话与会话管理（按 user_id 强隔离）
			conversations := protected.Group("/conversations")
			{
				conversations.POST("", chatHandler.CreateConversation)
				conversations.GET("", chatHandler.ListConversations)
				conversations.PATCH("/:id", chatHandler.RenameConversation)
				conversations.DELETE("/:id", chatHandler.DeleteConversation)
				conversations.GET("/:id/messages", chatHandler.ListMessages)
				conversations.POST("/:id/messages", aiLimitMW, aiDailyMW, chatHandler.SendMessage)
			}
		}
	}

	return engine
}
