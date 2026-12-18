package router

import (
	"context"
	"strings"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/config"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/database"
	"assistant_ai/internal/pkg/logger"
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
	GuestUserID      string // AuthDisabled=false 时未登录游客对应的共享占位用户 ID（满足数据库外键约束）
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

		var activeLimiter *ratelimit.Limiter
		if deps.RateLimitConfig.Enabled && deps.RateLimiter != nil {
			activeLimiter = deps.RateLimiter
		}
		guestLimiter := deps.RateLimiter
		if guestLimiter == nil {
			guestLimiter = ratelimit.NewLimiter(nil, deps.Logger)
		}
		guestFeatureLimit := deps.RateLimitConfig.GuestFeatureLimit
		if guestFeatureLimit <= 0 {
			guestFeatureLimit = 3
		}
		guestTTL := time.Duration(deps.RateLimitConfig.GuestQuotaTTLDays) * 24 * time.Hour
		if guestTTL <= 0 {
			guestTTL = 30 * 24 * time.Hour
		}
		guestUID := strings.TrimSpace(deps.GuestUserID)
		if guestUID == "" {
			guestUID = strings.TrimSpace(deps.DefaultUserID)
		}

		globalLimitMW := RateLimitMiddleware(activeLimiter, "global", deps.RateLimitConfig.RequestsPerMinute)
		aiLimitMW := RateLimitMiddleware(activeLimiter, "ai", deps.RateLimitConfig.AIRequestsPerMinute)
		aiDailyMW := DailyQuotaMiddleware(activeLimiter, "ai", deps.RateLimitConfig.DailyAIQuota)
		uploadDailyMW := DailyQuotaMiddleware(activeLimiter, "upload", deps.RateLimitConfig.DailyUploadQuota)
		guestChatMW := GuestFeatureQuotaMiddleware(guestLimiter, "chat", guestFeatureLimit, guestTTL)
		guestGuideMW := GuestFeatureQuotaMiddleware(guestLimiter, "champion_guide", guestFeatureLimit, guestTTL)
		guestAugmentMW := GuestFeatureQuotaMiddleware(guestLimiter, "augment_pick", guestFeatureLimit, guestTTL)

		// 支持游客体验与已登录用户的核心业务接口（未登录游客各功能限用 3 次，登录自动解除限制）
		optionalAuth := v1.Group("")
		optionalAuth.Use(OptionalJWTAuthMiddleware(deps.JWTManager, !deps.AuthDisabled, deps.DefaultUserID, guestUID))
		if activeLimiter != nil {
			optionalAuth.Use(globalLimitMW)
		}
		{
			// 查询当前访问者是否处于游客态及三大核心功能剩余免费次数
			optionalAuth.GET("/guest/quota", func(c *gin.Context) {
				isGuest := strings.EqualFold(logger.UserRoleFromContext(c.Request.Context()), model.UserRoleGuest)
				if !isGuest {
					response.OK(c, gin.H{
						"is_guest": false,
						"limit":    guestFeatureLimit,
						"chat": gin.H{
							"used":      0,
							"limit":     0,
							"remaining": -1,
						},
						"champion_guide": gin.H{
							"used":      0,
							"limit":     0,
							"remaining": -1,
						},
						"augment_pick": gin.H{
							"used":      0,
							"limit":     0,
							"remaining": -1,
						},
					})
					return
				}
				subject := guestQuotaSubject(c)
				chatDec := guestLimiter.PeekGuestFeature(c.Request.Context(), "chat", subject, guestFeatureLimit)
				guideDec := guestLimiter.PeekGuestFeature(c.Request.Context(), "champion_guide", subject, guestFeatureLimit)
				augDec := guestLimiter.PeekGuestFeature(c.Request.Context(), "augment_pick", subject, guestFeatureLimit)
				response.OK(c, gin.H{
					"is_guest": true,
					"limit":    guestFeatureLimit,
					"chat": gin.H{
						"used":      chatDec.Used,
						"limit":     chatDec.Limit,
						"remaining": chatDec.Remaining,
					},
					"champion_guide": gin.H{
						"used":      guideDec.Used,
						"limit":     guideDec.Limit,
						"remaining": guideDec.Remaining,
					},
					"augment_pick": gin.H{
						"used":      augDec.Used,
						"limit":     augDec.Limit,
						"remaining": augDec.Remaining,
					},
				})
			})

			// 文件上传与预览（支持游客与登录用户上传局内截图）
			files := optionalAuth.Group("/files")
			{
				files.POST("/upload", uploadDailyMW, fileHandler.Upload)
				files.GET("/:id", fileHandler.Get)
			}

			// 攻略生成与海克斯多选一（游客各自独立限 3 次，登录不限）
			guides := optionalAuth.Group("/guides")
			{
				guides.POST("/champion", guestGuideMW, aiLimitMW, aiDailyMW, guideHandler.GenerateChampionGuide)
				guides.POST("/augment-pick", guestAugmentMW, aiLimitMW, aiDailyMW, guideHandler.PickAugment)
			}

			// 实战对话与消息收发（游客发送消息限 3 次，登录不限；游客历史会话列表返回空以保护隐私）
			conversations := optionalAuth.Group("/conversations")
			{
				conversations.POST("", chatHandler.CreateConversation)
				conversations.GET("", chatHandler.ListConversations)
				conversations.GET("/:id/messages", chatHandler.ListMessages)
				conversations.POST("/:id/messages", guestChatMW, aiLimitMW, aiDailyMW, chatHandler.SendMessage)
			}
		}

		// 严格受 JWT 保护的个人账号、会话管理与知识库/后台管理接口
		protected := v1.Group("")
		protected.Use(JWTAuthMiddleware(deps.JWTManager, !deps.AuthDisabled, deps.DefaultUserID))
		if activeLimiter != nil {
			protected.Use(globalLimitMW)
		}
		{
			protected.GET("/auth/me", authHandler.Me)

			// 历史会话重命名与删除（需登录）
			protected.PATCH("/conversations/:id", chatHandler.RenameConversation)
			protected.DELETE("/conversations/:id", chatHandler.DeleteConversation)

			// RAG 知识库文档管理、混合检索与版本同步（需登录，公共知识与版本同步仅管理员可操作）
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
		}
	}

	return engine
}
