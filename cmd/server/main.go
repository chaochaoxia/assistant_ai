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

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/llm"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/ai/rewriter"
	"assistant_ai/internal/config"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/database"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/storage"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	einoModel "github.com/cloudwego/eino/components/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const devGuestUserID = "00000000-0000-0000-0000-000000000001"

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

	salt, err := auth.GenerateSalt()
	if err != nil {
		return "", err
	}
	guest := &model.User{
		ID:           devGuestUserID,
		Username:     "dev_guest",
		PasswordHash: auth.HashPassword("dev_guest_only", salt),
		Salt:         salt,
		Nickname:     "本地调试访客",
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
		db       *gorm.DB
		userRepo repo.UserRepository
		convRepo repo.ConversationRepository
		attRepo  repo.AttachmentRepository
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

	// 6. 初始化 Eino ChatModel（自由对话模型 + 攻略强制JSON模型 + 视觉模型 + 前置拦截器快模型）
	var (
		chatModel       einoModel.ToolCallingChatModel
		guideModel      einoModel.ToolCallingChatModel
		visionModel     einoModel.ToolCallingChatModel
		visionJSONModel einoModel.ToolCallingChatModel
		fastModel       einoModel.ToolCallingChatModel
	)
	if err := cfg.ValidateLLM(); err != nil {
		if strings.EqualFold(cfg.App.Env, "prod") {
			log.Fatal("invalid llm config", zap.Error(err))
		}
		log.Warn("llm config incomplete in non-prod env; ai endpoints will return 503", zap.Error(err))
	} else {
		chatModel, err = llm.NewChatModel(context.Background(), cfg.AI.LLM)
		if err != nil {
			log.Fatal("init eino chat model failed", zap.Error(err))
		}
		guideModel, err = llm.NewChatModel(context.Background(), cfg.AI.LLM, llm.WithJSONObjectFormat())
		if err != nil {
			log.Fatal("init eino guide json model failed", zap.Error(err))
		}
		// 若未单独配置 ai.vision_llm，直接复用主模型（如支持视觉的 qwen4-max）
		if strings.TrimSpace(cfg.AI.VisionLLM.Model) == "" {
			visionModel = chatModel
			visionJSONModel = guideModel
		} else {
			visionCfg := cfg.AI.EffectiveVisionLLM()
			visionModel, err = llm.NewChatModel(context.Background(), visionCfg)
			if err != nil {
				log.Fatal("init eino vision model failed", zap.Error(err))
			}
			visionJSONModel, err = llm.NewChatModel(context.Background(), visionCfg, llm.WithJSONObjectFormat())
			if err != nil {
				log.Fatal("init eino vision json model failed", zap.Error(err))
			}
		}
		fastCfg := cfg.AI.EffectiveFastLLM()
		fastModel, err = llm.NewChatModel(context.Background(), fastCfg, llm.WithJSONObjectFormat())
		if err != nil {
			log.Fatal("init eino fast chat model failed", zap.Error(err))
		}
		log.Info("eino chat models initialized",
			zap.String("provider", cfg.AI.LLM.Provider),
			zap.String("model", cfg.AI.LLM.Model),
			zap.String("vision_model", cfg.AI.EffectiveVisionLLM().Model),
			zap.String("fast_model", fastCfg.Model),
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

	// 7. 组装文件存储与业务服务
	var (
		authSvc  *service.AuthService
		fileSvc  *service.FileService
		chatSvc  *service.ChatService
		guideSvc *service.GuideService
	)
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
		log.Info("local file storage initialized", zap.String("dir", cfg.Storage.LocalDir))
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
			cfg.AI.LLM.Model,
			cfg.AI.Memory.MaxMessages,
			service.WithChatPipeline(inputGuard, optimizer),
			service.WithChatMultimodal(visionModel, fileSvc),
		)
	}
	if guideModel != nil {
		guideOpts := []service.GuideOption{
			service.WithGuidePipeline(inputGuard, optimizer),
			service.WithGuideMultimodal(visionJSONModel, fileSvc),
		}
		if convRepo != nil {
			guideOpts = append(guideOpts, service.WithGuidePersistence(convRepo, cfg.AI.LLM.Model, cfg.AI.Memory.MaxMessages))
		}
		guideSvc = service.NewGuideService(guideModel, promptReg, log, guideOpts...)
	}

	var defaultUserID string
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

	// 8. 初始化 Gin 路由与 HTTP 服务
	engine := router.New(router.Dependencies{
		Logger:         log,
		DB:             db,
		JWTManager:     jwtMgr,
		AuthDisabled:   !cfg.Auth.Enabled,
		DefaultUserID:  defaultUserID,
		PromptRegistry: promptReg,
		AuthHandler:    handler.NewAuthHandler(authSvc, log),
		ChatHandler:    handler.NewChatHandler(chatSvc, log),
		GuideHandler:   handler.NewGuideHandler(guideSvc, log),
		FileHandler:    handler.NewFileHandler(fileSvc, log),
		Debug:          cfg.App.Debug,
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
