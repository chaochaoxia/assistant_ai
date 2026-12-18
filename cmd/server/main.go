package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"assistant_ai/internal/ai/agent"
	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/llm"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/ai/rewriter"
	aiTool "assistant_ai/internal/ai/tool"
	"assistant_ai/internal/config"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/mcpserver/arammayhem"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/cache"
	"assistant_ai/internal/pkg/database"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/ratelimit"
	"assistant_ai/internal/pkg/storage"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/components/embedding"
	einoModel "github.com/cloudwego/eino/components/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	devGuestUserID     = "00000000-0000-0000-0000-000000000001"
	guestAccountUserID = "00000000-0000-0000-0000-000000000002"
)

func ensurePublicGuestUser(ctx context.Context, userRepo repo.UserRepository) (string, error) {
	if userRepo == nil {
		return guestAccountUserID, nil
	}
	if existing, err := userRepo.FindByID(ctx, guestAccountUserID); err == nil {
		return existing.ID, nil
	} else if !errors.Is(err, repo.ErrNotFound) {
		return "", err
	}
	if existing, err := userRepo.FindByUsername(ctx, "__guest__"); err == nil {
		return existing.ID, nil
	} else if !errors.Is(err, repo.ErrNotFound) {
		return "", err
	}

	guest := &model.User{
		ID:           guestAccountUserID,
		Username:     "__guest__",
		PasswordHash: "!guest_login_disabled!",
		Salt:         "",
		Nickname:     "体验游客",
		Role:         model.UserRoleGuest,
		Status:       model.UserStatusDisabled,
	}
	if err := userRepo.Create(ctx, guest); err != nil {
		return "", err
	}
	return guest.ID, nil
}

func ensureDevGuestUser(ctx context.Context, userRepo repo.UserRepository) (string, error) {
	if userRepo == nil {
		return devGuestUserID, nil
	}
	if existing, err := userRepo.FindByID(ctx, devGuestUserID); err == nil {
		return existing.ID, nil
	} else if !errors.Is(err, repo.ErrNotFound) {
		return "", err
	}

	// 兼容 dev_guest 用户名已存在的情况
	if existing, err := userRepo.FindByUsername(ctx, "dev_guest"); err == nil {
		return existing.ID, nil
	} else if !errors.Is(err, repo.ErrNotFound) {
		return "", err
	}

	guest := &model.User{
		ID:           devGuestUserID,
		Username:     "dev_guest",
		PasswordHash: auth.HashPassword("dev_guest_only"),
		Salt:         "",
		Nickname:     "本地调试访客",
		Role:         model.UserRoleAdmin,
		Status:       model.UserStatusActive,
	}
	if err := userRepo.Create(ctx, guest); err != nil {
		return "", err
	}
	return guest.ID, nil
}

func main() {
	// 1. 加载配置
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}

	// 2. 初始化 Zap 日志
	log, err := logger.Init(cfg.Log)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init logger failed: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	log.Info("configuration and logger initialized",
		zap.String("app", cfg.App.Name),
		zap.String("env", cfg.App.Env),
		zap.Bool("debug", cfg.App.Debug),
	)

	// 3. 初始化 JWT 管理器
	jwtSecret := strings.TrimSpace(cfg.Auth.JWTSecret)
	if jwtSecret == "" {
		if strings.EqualFold(cfg.App.Env, "prod") {
			log.Fatal("auth.jwt_secret (env: AUTH_JWT_SECRET) is required in prod")
		}
		jwtSecret = "dev-fallback-jwt-secret"
		log.Warn("AUTH_JWT_SECRET is empty; using development fallback secret")
	}
	jwtMgr, err := auth.NewJWTManager(jwtSecret, cfg.Auth.TokenExpire)
	if err != nil {
		log.Fatal("init jwt manager failed", zap.Error(err))
	}

	// 4. 初始化 PostgreSQL（dev 环境未配置 DB_PASSWORD 时允许跳过）
	var (
		db            *gorm.DB
		userRepo      repo.UserRepository
		convRepo      repo.ConversationRepository
		attRepo       repo.AttachmentRepository
		knowledgeRepo repo.KnowledgeRepository
		seasonRepo    repo.SeasonRepository
	)
	if strings.EqualFold(cfg.App.Env, "prod") || strings.TrimSpace(cfg.Database.Password) != "" {
		if err := cfg.ValidateDatabase(); err != nil {
			log.Fatal("invalid database config", zap.Error(err))
		}
		db, err = database.NewPostgres(cfg.Database, log, cfg.App.Debug)
		if err != nil {
			log.Fatal("init postgres failed", zap.Error(err))
		}
		defer func() {
			if closeErr := database.Close(db); closeErr != nil {
				log.Error("close postgres failed", zap.Error(closeErr))
			}
		}()

		if !strings.EqualFold(cfg.App.Env, "prod") {
			if err := database.AutoMigrate(db); err != nil {
				log.Fatal("auto migrate postgres tables failed", zap.Error(err))
			}
		}

		userRepo = repo.NewUserRepository(db)
		convRepo = repo.NewConversationRepository(db)
		attRepo = repo.NewAttachmentRepository(db)
		knowledgeRepo = repo.NewKnowledgeRepository(db)
		seasonRepo = repo.NewSeasonRepository(db)
		log.Info("postgres connected and repositories initialized",
			zap.String("host", cfg.Database.Host),
			zap.Int("port", cfg.Database.Port),
			zap.String("dbname", cfg.Database.DBName),
		)
	} else {
		log.Warn("database password is empty in non-prod env; auth and conversation endpoints will return 503")
	}

	// 5. 加载 Eino 提示词模板注册表
	promptReg, err := prompt.LoadFromDir(cfg.AI.PromptsDir)
	if err != nil {
		log.Fatal("load prompt templates failed", zap.Error(err))
	}
	log.Info("prompt templates loaded", zap.Int("count", len(promptReg.List())))

	// 6. 初始化 Eino ChatModel（多模型自由对话池 + 攻略默认 deepseek-flash JSON模型 + 视觉模型 + 前置拦截器快模型）
	var (
		chatModel       einoModel.ToolCallingChatModel
		guideModel      einoModel.ToolCallingChatModel
		visionModel     einoModel.ToolCallingChatModel
		visionJSONModel einoModel.ToolCallingChatModel
		fastModel       einoModel.ToolCallingChatModel
		activeModelName string
		guideModelName  string
		visionModelName string
		poolConfigs     []config.LLMConfig
		poolModels      = make(map[string]einoModel.ToolCallingChatModel)
	)
	if err := cfg.ValidateLLM(); err != nil {
		if strings.EqualFold(cfg.App.Env, "prod") {
			log.Fatal("invalid llm config", zap.Error(err))
		}
		log.Warn("llm config incomplete in non-prod env; ai endpoints will return 503", zap.Error(err))
	} else {
		llmCfg := cfg.AI.EffectiveLLM()
		guideCfg := cfg.AI.EffectiveGuideLLM()
		visionCfg := cfg.AI.EffectiveVisionLLM()
		fastCfg := cfg.AI.EffectiveFastLLM()

		activeModelName = config.PublicModelID(llmCfg.Provider, llmCfg.Model)
		guideModelName = config.PublicModelID(guideCfg.Provider, guideCfg.Model)
		visionModelName = config.PublicModelID(visionCfg.Provider, visionCfg.Model)

		chatModel, err = llm.NewChatModel(context.Background(), llmCfg)
		if err != nil {
			log.Fatal("init eino chat model failed", zap.Error(err))
		}
		poolModels[strings.ToLower(llmCfg.Model)] = chatModel

		// 初始化前端可动态切换的多模型对话池（如 deepseek-flash + qwen4-max）
		poolConfigs = cfg.AI.AvailableChatConfigs()
		for _, mc := range poolConfigs {
			key := strings.ToLower(mc.Model)
			if _, exists := poolModels[key]; exists {
				continue
			}
			cm, cmErr := llm.NewChatModel(context.Background(), mc)
			if cmErr != nil {
				log.Warn("init extra chat model in pool failed; skipping",
					zap.String("provider", mc.Provider),
					zap.String("model", mc.Model),
					zap.Error(cmErr),
				)
				continue
			}
			poolModels[key] = cm
		}

		// 英雄攻略与海克斯三选一默认使用 ai.guide_llm（deepseek-flash，强制 JSON 模式 + 低温 0.35）
		guideLLMCfg := guideCfg
		if guideLLMCfg.Temperature > 0.35 || guideLLMCfg.Temperature == 0 {
			guideLLMCfg.Temperature = 0.35
		}
		guideModel, err = llm.NewChatModel(context.Background(), guideLLMCfg, llm.WithJSONObjectFormat())
		if err != nil {
			log.Fatal("init eino guide json model failed", zap.Error(err))
		}

		// 多模态视觉默认模型走 vision_llm（deepseek-flash）；若与已初始化模型一致则直接复用
		if visionCfg.Provider == llmCfg.Provider && visionCfg.Model == llmCfg.Model && visionCfg.BaseURL == llmCfg.BaseURL {
			visionModel = chatModel
		} else if existing, ok := poolModels[strings.ToLower(visionCfg.Model)]; ok {
			visionModel = existing
		} else if strings.TrimSpace(visionCfg.APIKey) != "" {
			visionModel, err = llm.NewChatModel(context.Background(), visionCfg)
			if err != nil {
				log.Fatal("init eino vision model failed", zap.Error(err))
			}
		} else {
			log.Warn("vision llm api_key is empty; falling back to primary chat model",
				zap.String("vision_provider", visionCfg.Provider),
				zap.String("vision_model", visionCfg.Model),
			)
			visionModel = chatModel
			visionModelName = activeModelName
		}

		if visionCfg.Provider == guideCfg.Provider && visionCfg.Model == guideCfg.Model && visionCfg.BaseURL == guideCfg.BaseURL {
			visionJSONModel = guideModel
		} else if strings.TrimSpace(visionCfg.APIKey) != "" {
			visionJSONCfg := visionCfg
			if visionJSONCfg.Temperature > 0.35 || visionJSONCfg.Temperature == 0 {
				visionJSONCfg.Temperature = 0.35
			}
			visionJSONModel, err = llm.NewChatModel(context.Background(), visionJSONCfg, llm.WithJSONObjectFormat())
			if err != nil {
				log.Fatal("init eino vision json model failed", zap.Error(err))
			}
		} else {
			visionJSONModel = guideModel
		}

		fastModel, err = llm.NewChatModel(context.Background(), fastCfg, llm.WithJSONObjectFormat())
		if err != nil {
			log.Fatal("init eino fast chat model failed", zap.Error(err))
		}
		log.Info("eino chat models initialized",
			zap.String("chat_provider", llmCfg.Provider),
			zap.String("chat_model", llmCfg.Model),
			zap.String("guide_provider", guideCfg.Provider),
			zap.String("guide_model", guideCfg.Model),
			zap.String("vision_provider", visionCfg.Provider),
			zap.String("vision_model", visionCfg.Model),
			zap.String("fast_provider", fastCfg.Provider),
			zap.String("fast_model", fastCfg.Model),
			zap.Int("chat_pool_size", len(poolModels)),
			zap.Bool("guide_json_mode", true),
		)
	}

	// 6.5 初始化两个前置拦截器（违禁词/相关性拦截 + 输入词优化与参数归一化）
	var (
		inputGuard *guard.InputGuard
		optimizer  *rewriter.QueryOptimizer
	)
	dict, err := guard.LoadDictionary(cfg.AI.Pipeline.DictionaryFile)
	if err != nil {
		log.Fatal("load lol dictionary failed", zap.Error(err))
	}
	if cfg.AI.Pipeline.EnableGuard {
		blockedMatcher, err := guard.LoadBlockedMatcher(cfg.AI.Pipeline.BlockedWordsFile)
		if err != nil {
			log.Fatal("load blocked words failed", zap.Error(err))
		}
		inputGuard = guard.NewInputGuard(
			blockedMatcher,
			dict,
			fastModel,
			promptReg,
			log,
			cfg.AI.Pipeline.EnableLLMGuard,
			cfg.AI.Pipeline.Timeout,
		)
	}
	if cfg.AI.Pipeline.EnableOptimizer {
		optimizer = rewriter.NewQueryOptimizer(
			dict,
			fastModel,
			promptReg,
			log,
			cfg.AI.Pipeline.EnableLLMOptimizer,
			cfg.AI.Pipeline.Timeout,
		)
	}
	log.Info("ai pre-processing interceptors initialized",
		zap.Bool("guard_enabled", inputGuard != nil),
		zap.Bool("optimizer_enabled", optimizer != nil),
	)

	// 6.8 初始化 Redis、RAG Embedder 与检索器（火山方舟 doubao-embedding-vision + pgvector）
	var (
		redisCache   *cache.RedisCache
		embedder     embedding.Embedder
		ragRetriever *rag.Retriever
		knowledgeSvc *service.KnowledgeService
	)
	if strings.TrimSpace(cfg.Redis.Addr) != "" {
		rc, rcErr := cache.NewRedis(cfg.Redis)
		if rcErr != nil {
			log.Warn("connect redis failed; continuing without redis cache",
				zap.String("addr", cfg.Redis.Addr),
				zap.Error(rcErr),
			)
		} else {
			redisCache = rc
			defer func() { _ = redisCache.Close() }()
			log.Info("redis connected", zap.String("addr", cfg.Redis.Addr), zap.Int("db", cfg.Redis.DB))
		}
	}

	if knowledgeRepo != nil && strings.TrimSpace(cfg.AI.Embedding.APIKey) != "" {
		emb, err := rag.NewArkEmbedder(cfg.AI.Embedding)
		if err != nil {
			log.Warn("init ark embedder failed; rag disabled", zap.Error(err))
		} else {
			embedder = emb
			ragRetriever = rag.NewRetriever(embedder, knowledgeRepo, cfg.AI.RAG.TopK, cfg.AI.RAG.MinScore, log)
			ragRetriever.SetDictionary(dict)
			knowledgeSvc = service.NewKnowledgeService(knowledgeRepo, embedder, ragRetriever, log, cfg.AI.RAG.MaxChunkChars)
			if !cfg.AI.RAG.Enabled {
				ragRetriever = nil
			}
			log.Info("rag embedding and hybrid retriever initialized",
				zap.String("embedding_model", cfg.AI.Embedding.Model),
				zap.Bool("rag_auto_inject", ragRetriever != nil),
			)
		}
	}

	// 6.9 初始化 Eino MCP Client（支持懒连接与断线重连）、版本监听器与动态 RAG 反哺器
	var (
		mcpClient     *aiTool.AramMayhemMCPClient
		mcpCaller     aiTool.MCPCaller
		dynamicSyncer *rag.DynamicSyncer
		chatAgent     *agent.ToolRunner
	)
	watcherCtx, watcherCancel := context.WithCancel(context.Background())
	defer watcherCancel()

	if cfg.MCP.AramMayhem.Enabled && strings.TrimSpace(cfg.MCP.AramMayhem.Endpoint) != "" {
		cli, mcpErr := aiTool.NewLazyAramMayhemMCPClient(
			context.Background(),
			cfg.MCP.AramMayhem.Endpoint,
			cfg.MCP.AramMayhem.Timeout,
			log,
		)
		if mcpErr != nil {
			log.Warn("init arammayhem mcp client failed",
				zap.String("endpoint", cfg.MCP.AramMayhem.Endpoint),
				zap.Error(mcpErr),
			)
		} else {
			mcpClient = cli
			mcpCaller = cli
			defer func() { _ = cli.Close() }()
		}
	}

	if mcpCaller != nil || redisCache != nil {
		dynamicSyncer = rag.NewDynamicSyncer(
			knowledgeRepo,
			embedder,
			redisCache,
			mcpCaller,
			dict,
			cfg.AI.RAG.MaxChunkChars,
			cfg.MCP.AramMayhem.PatchTTL,
			log,
		)
		if ragRetriever != nil {
			ragRetriever.SetPatchProvider(dynamicSyncer.GetLatestPatch)
		}
		if knowledgeSvc != nil {
			knowledgeSvc.SetDynamicSyncer(dynamicSyncer)
		}
		if mcpCaller != nil {
			dynamicSyncer.StartPatchWatcher(watcherCtx, cfg.MCP.AramMayhem.PatchTTL)
		}
	}

	var (
		onToolResult agent.ToolResultHook
		chatEntries  []service.ChatModelEntry
	)
	if dynamicSyncer != nil {
		onToolResult = func(toolName, resultText string) {
			if toolName == "get_champion_build" {
				dynamicSyncer.SyncChampionBuildJSONAsync(resultText)
			}
		}
	}
	if chatModel != nil && mcpCaller != nil {
		runner, runnerErr := agent.NewLazyToolRunner(context.Background(), chatModel, mcpCaller.Tools, 4, onToolResult, log)
		if runnerErr != nil {
			log.Warn("init eino tool runner failed; chat will run without mcp tool calling", zap.Error(runnerErr))
		} else {
			chatAgent = runner
			log.Info("eino mcp tool runner initialized for chat agent (lazy reconnect enabled)",
				zap.Int("initial_tool_count", len(mcpCaller.Tools())),
			)
		}
	}
	for _, mc := range poolConfigs {
		cm, ok := poolModels[strings.ToLower(mc.Model)]
		if !ok || cm == nil {
			continue
		}
		var runner *agent.ToolRunner
		if cm == chatModel && chatAgent != nil {
			runner = chatAgent
		} else if mcpCaller != nil {
			if r, rErr := agent.NewLazyToolRunner(context.Background(), cm, mcpCaller.Tools, 4, onToolResult, log); rErr == nil {
				runner = r
			}
		}
		chatEntries = append(chatEntries, service.ChatModelEntry{
			ID:             config.PublicModelID(mc.Provider, mc.Model),
			Provider:       mc.Provider,
			ModelName:      mc.Model,
			SupportsVision: config.ModelSupportsVision(mc.Provider, mc.Model),
			ChatModel:      cm,
			Agent:          runner,
		})
	}

	// 7. 组装文件存储、游戏图标字典与业务服务
	var (
		authSvc  *service.AuthService
		fileSvc  *service.FileService
		chatSvc  *service.ChatService
		guideSvc *service.GuideService
	)
	aramAssetClient := arammayhem.NewClient(
		cfg.MCP.AramMayhem.BaseURL,
		redisCache,
		dict,
		cfg.MCP.AramMayhem.PatchTTL,
		cfg.MCP.AramMayhem.DataTTL,
		cfg.MCP.AramMayhem.Timeout,
		log,
	)
	assetSvc := service.NewAssetService(aramAssetClient, cfg.MCP.AramMayhem.BaseURL, dict)
	seasonSvc := service.NewSeasonService(seasonRepo, promptReg, dict, assetSvc, log)
	_ = seasonSvc.Init(context.Background())
	// 启动时异步预热全量 173 位英雄图标字典，同步扩充 InputGuard 与 QueryOptimizer 的英雄白名单
	go func() {
		warmCtx, warmCancel := context.WithTimeout(watcherCtx, 10*time.Second)
		defer warmCancel()
		if cat, warmErr := assetSvc.GetCatalog(warmCtx); warmErr == nil && cat != nil {
			log.Info("asset catalog warmed and champion whitelist synced",
				zap.String("patch", cat.Patch),
				zap.Int("champions", len(cat.Champions)),
			)
		}
	}()
	if attRepo != nil {
		localStore, err := storage.NewLocalStorage(cfg.Storage.LocalDir)
		if err != nil {
			log.Fatal("init local file storage failed", zap.Error(err))
		}
		fileSvc = service.NewFileService(
			attRepo,
			localStore,
			cfg.Storage.MaxFileSizeBytes(),
			cfg.Storage.MaxImagesPerRequest,
		)
		fileSvc.StartCleanupWorker(watcherCtx, cfg.Storage.RetentionDays, cfg.Storage.CleanupInterval, log)
		log.Info("local file storage initialized",
			zap.String("dir", cfg.Storage.LocalDir),
			zap.Int("retention_days", cfg.Storage.RetentionDays),
		)
	}
	if userRepo != nil {
		authSvc = service.NewAuthService(userRepo, jwtMgr)
	}
	if convRepo != nil {
		chatSvc = service.NewChatService(
			convRepo,
			chatModel,
			promptReg,
			log,
			activeModelName,
			cfg.AI.Memory.MaxMessages,
			service.WithChatPipeline(inputGuard, optimizer),
			service.WithChatMultimodal(visionModel, fileSvc),
			service.WithChatRAG(ragRetriever),
			service.WithChatAgent(chatAgent),
			service.WithChatModels(chatEntries, visionModelName),
			service.WithChatConversationLimits(cfg.RateLimit.MaxUserConversations, cfg.RateLimit.MaxGuestConversations),
		)
	}
	if guideModel != nil {
		guideOpts := []service.GuideOption{
			service.WithGuidePipeline(inputGuard, optimizer),
			service.WithGuideMultimodal(visionJSONModel, fileSvc),
			service.WithGuideRAG(ragRetriever),
			service.WithGuideDynamicSync(dynamicSyncer),
		}
		if convRepo != nil {
			guideOpts = append(guideOpts, service.WithGuidePersistence(convRepo, guideModelName, cfg.AI.Memory.MaxMessages))
		}
		guideSvc = service.NewGuideService(guideModel, promptReg, log, guideOpts...)
	}

	var (
		defaultUserID string
		guestUserID   string
	)
	if !cfg.Auth.Enabled {
		uid, err := ensureDevGuestUser(context.Background(), userRepo)
		if err != nil {
			log.Fatal("ensure dev guest user failed", zap.Error(err))
		}
		defaultUserID = uid
		log.Warn("user authentication is DISABLED via config (auth.enabled=false); requests without token default to dev guest user",
			zap.String("default_user_id", defaultUserID),
		)
	}
	gid, err := ensurePublicGuestUser(context.Background(), userRepo)
	if err != nil {
		log.Warn("ensure public guest user failed; guest chat persistence may fail", zap.Error(err))
		guestUserID = guestAccountUserID
	} else {
		guestUserID = gid
	}

	// 8. 初始化限流器、Gin 路由与 HTTP 服务
	var (
		rateLimiter *ratelimit.Limiter
		redisPinger func(context.Context) error
		mcpPinger   func(context.Context) error
	)
	if redisCache != nil {
		redisPinger = redisCache.Ping
		if cfg.RateLimit.Enabled {
			rateLimiter = ratelimit.NewLimiter(redisCache, log)
			log.Info("redis rate limiter and daily quota initialized",
				zap.Int("rpm", cfg.RateLimit.RequestsPerMinute),
				zap.Int("ai_rpm", cfg.RateLimit.AIRequestsPerMinute),
				zap.Int("daily_ai_quota", cfg.RateLimit.DailyAIQuota),
				zap.Int("daily_upload_quota", cfg.RateLimit.DailyUploadQuota),
			)
		}
	}
	if mcpClient != nil {
		mcpPinger = mcpClient.Ping
	}

	engine := router.New(router.Dependencies{
		Logger:           log,
		DB:               db,
		RedisPinger:      redisPinger,
		MCPPinger:        mcpPinger,
		RateLimiter:      rateLimiter,
		RateLimitConfig:  cfg.RateLimit,
		JWTManager:       jwtMgr,
		AuthDisabled:     !cfg.Auth.Enabled,
		DefaultUserID:    defaultUserID,
		GuestUserID:      guestUserID,
		PromptRegistry:   promptReg,
		ModelCatalog:     cfg.AI.BuildModelCatalog(),
		AuthHandler:      handler.NewAuthHandler(authSvc, log),
		ChatHandler:      handler.NewChatHandler(chatSvc, log),
		GuideHandler:     handler.NewGuideHandler(guideSvc, log),
		FileHandler:      handler.NewFileHandler(fileSvc, log),
		KnowledgeHandler: handler.NewKnowledgeHandler(knowledgeSvc, log),
		AssetHandler:     handler.NewAssetHandler(assetSvc, log),
		SeasonHandler:    handler.NewSeasonHandler(seasonSvc, log),
		Debug:            cfg.App.Debug,
	})

	srv := &http.Server{
		Addr:         cfg.Server.Addr(),
		Handler:      engine,
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server starting", zap.String("addr", cfg.Server.Addr()))
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
	}()

	// 9. 监听系统退出信号并优雅停机
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case serveErr := <-errCh:
		log.Fatal("http server exited unexpectedly", zap.Error(serveErr))
	case sig := <-quit:
		log.Info("shutdown signal received", zap.String("signal", sig.String()))
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("http server graceful shutdown failed", zap.Error(err))
		os.Exit(1)
	}
	log.Info("http server stopped gracefully")
}
