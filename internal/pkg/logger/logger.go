package logger

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"assistant_ai/internal/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

type ctxKey string

const (
	requestIDCtxKey ctxKey = "request_id"
	userIDCtxKey    ctxKey = "user_id"
	userRoleCtxKey  ctxKey = "user_role"
	guestKeyCtxKey  ctxKey = "guest_key"
)

// Init 根据配置初始化全局 Zap Logger。
func Init(cfg config.LogConfig) (*zap.Logger, error) {
	level, err := parseLevel(cfg.Level)
	if err != nil {
		return nil, err
	}

	encoder := buildEncoder(cfg.Format)
	writeSyncer, err := buildWriteSyncer(cfg)
	if err != nil {
		return nil, err
	}

	core := zapcore.NewCore(encoder, writeSyncer, level)
	log := zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
	zap.ReplaceGlobals(log)
	return log, nil
}

// L 返回全局 Zap Logger。
func L() *zap.Logger {
	return zap.L()
}

// Sync 刷新日志缓冲区，程序退出前调用。
func Sync() {
	_ = zap.L().Sync()
}

// WithRequestID 将 request_id 写入 context，便于全链路透传（Gin -> Service -> Eino -> GORM）。
func WithRequestID(ctx context.Context, requestID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDCtxKey, requestID)
}

// RequestIDFromContext 从 context 提取 request_id。
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(requestIDCtxKey).(string); ok {
		return v
	}
	return ""
}

// WithUserID 将当前登录用户的 user_id 写入 context，便于多用户隔离与日志追踪。
func WithUserID(ctx context.Context, userID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, userIDCtxKey, userID)
}

// UserIDFromContext 从 context 提取当前登录用户的 user_id。
func UserIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(userIDCtxKey).(string); ok {
		return v
	}
	return ""
}

// WithUserRole 将当前登录用户的 RBAC 角色（user / admin）写入 context。
func WithUserRole(ctx context.Context, role string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, userRoleCtxKey, role)
}

// UserRoleFromContext 从 context 提取当前登录用户的 RBAC 角色。
func UserRoleFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(userRoleCtxKey).(string); ok {
		return v
	}
	return ""
}

// WithGuestKey 将未登录游客的隔离标识（如 ip:x.x.x.x）写入 context，用于游客会话与删除强隔离。
func WithGuestKey(ctx context.Context, guestKey string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, guestKeyCtxKey, guestKey)
}

// GuestKeyFromContext 从 context 提取未登录游客的隔离标识（正式登录用户为空字符串）。
func GuestKeyFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(guestKeyCtxKey).(string); ok {
		return v
	}
	return ""
}

// WithContext 返回绑定了 request_id / user_id 的 Logger（若 ctx 中存在）。
func WithContext(ctx context.Context) *zap.Logger {
	return WithContextBase(zap.L(), ctx)
}

// WithContextBase 基于指定 base Logger 绑定 ctx 中的 request_id 与 user_id。
func WithContextBase(base *zap.Logger, ctx context.Context) *zap.Logger {
	if base == nil {
		base = zap.L()
	}
	var fields []zap.Field
	if reqID := RequestIDFromContext(ctx); reqID != "" {
		fields = append(fields, zap.String("request_id", reqID))
	}
	if userID := UserIDFromContext(ctx); userID != "" {
		fields = append(fields, zap.String("user_id", userID))
	}
	if len(fields) > 0 {
		return base.With(fields...)
	}
	return base
}

func parseLevel(raw string) (zapcore.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return zapcore.InfoLevel, nil
	case "debug":
		return zapcore.DebugLevel, nil
	case "warn", "warning":
		return zapcore.WarnLevel, nil
	case "error":
		return zapcore.ErrorLevel, nil
	default:
		return zapcore.InfoLevel, fmt.Errorf("unsupported log level %q", raw)
	}
}

func buildEncoder(format string) zapcore.Encoder {
	encCfg := zap.NewProductionEncoderConfig()
	encCfg.TimeKey = "ts"
	encCfg.EncodeTime = zapcore.ISO8601TimeEncoder
	encCfg.EncodeDuration = zapcore.MillisDurationEncoder

	if strings.ToLower(strings.TrimSpace(format)) == "json" {
		encCfg.EncodeLevel = zapcore.LowercaseLevelEncoder
		return zapcore.NewJSONEncoder(encCfg)
	}

	encCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	return zapcore.NewConsoleEncoder(encCfg)
}

func buildWriteSyncer(cfg config.LogConfig) (zapcore.WriteSyncer, error) {
	output := strings.ToLower(strings.TrimSpace(cfg.Output))
	if output == "" {
		output = "stdout"
	}

	var syncers []zapcore.WriteSyncer
	if output == "stdout" || output == "both" {
		syncers = append(syncers, zapcore.AddSync(os.Stdout))
	}
	if output == "file" || output == "both" {
		filename := strings.TrimSpace(cfg.Filename)
		if filename == "" {
			filename = "logs/app.log"
		}
		if dir := filepath.Dir(filename); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create log dir %q failed: %w", dir, err)
			}
		}
		lj := &lumberjack.Logger{
			Filename:   filename,
			MaxSize:    cfg.MaxSize,
			MaxBackups: cfg.MaxBackups,
			MaxAge:     cfg.MaxAge,
			Compress:   cfg.Compress,
		}
		syncers = append(syncers, zapcore.AddSync(lj))
	}
	if len(syncers) == 0 {
		return nil, fmt.Errorf("unsupported log output %q (expect stdout|file|both)", cfg.Output)
	}
	return zapcore.NewMultiWriteSyncer(syncers...), nil
}
