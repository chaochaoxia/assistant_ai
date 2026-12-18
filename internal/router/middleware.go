package router

import (
	"fmt"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/ratelimit"
	"assistant_ai/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const (
	headerRequestID     = "X-Request-ID"
	headerAuthorization = "Authorization"
	headerUserID        = "X-User-ID"
	headerUserRole      = "X-User-Role"
	bearerPrefix        = "Bearer "
)

// RequestIDMiddleware 为每个请求生成或透传 X-Request-ID，并写入 Request Context 供全链路日志复用。
func RequestIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader(headerRequestID))
		if reqID == "" {
			reqID = uuid.NewString()
		}

		c.Writer.Header().Set(headerRequestID, reqID)
		ctx := logger.WithRequestID(c.Request.Context(), reqID)
		c.Request = c.Request.WithContext(ctx)

		c.Next()
	}
}

// ZapLoggerMiddleware 接管 Gin 访问日志，统一通过 Zap 输出结构化日志。
func ZapLoggerMiddleware(base *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()
		log := logger.WithContextBase(base, c.Request.Context())

		fields := []zap.Field{
			zap.Int("status", status),
			zap.String("method", c.Request.Method),
			zap.String("path", path),
			zap.String("query", query),
			zap.String("client_ip", c.ClientIP()),
			zap.Duration("latency", latency),
			zap.Int("body_size", c.Writer.Size()),
		}
		if len(c.Errors) > 0 {
			fields = append(fields, zap.String("errors", c.Errors.ByType(gin.ErrorTypePrivate).String()))
		}

		switch {
		case status >= http.StatusInternalServerError:
			log.Error("http request", fields...)
		case status >= http.StatusBadRequest:
			log.Warn("http request", fields...)
		default:
			log.Info("http request", fields...)
		}
	}
}

// ZapRecoveryMiddleware 捕获未处理 panic，通过 Zap 记录堆栈并返回统一 JSON 500 响应。
func ZapRecoveryMiddleware(base *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				log := logger.WithContextBase(base, c.Request.Context())
				log.Error("http panic recovered",
					zap.Any("panic", r),
					zap.String("method", c.Request.Method),
					zap.String("path", c.Request.URL.Path),
					zap.ByteString("stack", debug.Stack()),
				)
				response.InternalError(c, "internal server error")
				c.Abort()
			}
		}()
		c.Next()
	}
}

// CORSMiddleware 处理跨域请求与预检（OPTIONS）。
func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Origin, Content-Type, Accept, Authorization, X-Request-ID")
		h.Set("Access-Control-Expose-Headers", "X-Request-ID, X-GuestQuota-Limit, X-GuestQuota-Remaining")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// JWTAuthMiddleware 校验 Bearer Token 并将 user_id 与 role 注入 Request Context，实现多用户隔离与 RBAC 鉴权。
// 当 enabled=false 时关闭强制校验：依次优先使用有效 Bearer Token > X-User-ID > defaultUserID（默认赋予 admin 角色便于本地调试）。
func JWTAuthMiddleware(jwtMgr *auth.JWTManager, enabled bool, defaultUserID string) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader(headerAuthorization))

		if !enabled {
			var uid, role string
			if strings.HasPrefix(raw, bearerPrefix) && jwtMgr != nil {
				tokenStr := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
				if claims, err := jwtMgr.ParseToken(tokenStr); err == nil {
					uid = claims.UserID
					role = claims.Role
				}
			}
			if uid == "" {
				uid = strings.TrimSpace(c.GetHeader(headerUserID))
			}
			if uid == "" {
				uid = strings.TrimSpace(defaultUserID)
			}
			if role == "" {
				role = strings.TrimSpace(c.GetHeader(headerUserRole))
			}
			if role == "" {
				role = model.UserRoleAdmin
			}
			ctx := c.Request.Context()
			if uid != "" {
				ctx = logger.WithUserID(ctx, uid)
			}
			ctx = logger.WithUserRole(ctx, role)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		if jwtMgr == nil {
			response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "auth middleware is not configured")
			c.Abort()
			return
		}

		if !strings.HasPrefix(raw, bearerPrefix) {
			response.Unauthorized(c, "missing or invalid authorization header")
			c.Abort()
			return
		}

		tokenStr := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
		claims, err := jwtMgr.ParseToken(tokenStr)
		if err != nil {
			response.Unauthorized(c, "invalid or expired token")
			c.Abort()
			return
		}

		ctx := logger.WithUserID(c.Request.Context(), claims.UserID)
		ctx = logger.WithUserRole(ctx, claims.Role)
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// OptionalJWTAuthMiddleware 允许未登录游客访问核心体验接口（注入 guestUserID 与 role="guest"），
// 同时对携带 Bearer Token 的请求严格校验 JWT 身份（有效则走正式用户配额，无效/过期则返回 401）。
// 当 enabled=false 时与 JWTAuthMiddleware 保持一致（本地免鉴权调试模式）。
func OptionalJWTAuthMiddleware(jwtMgr *auth.JWTManager, enabled bool, defaultUserID, guestUserID string) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader(headerAuthorization))

		if !enabled {
			var uid, role string
			if strings.HasPrefix(raw, bearerPrefix) && jwtMgr != nil {
				tokenStr := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
				if claims, err := jwtMgr.ParseToken(tokenStr); err == nil {
					uid = claims.UserID
					role = claims.Role
				}
			}
			if uid == "" {
				uid = strings.TrimSpace(c.GetHeader(headerUserID))
			}
			if uid == "" {
				uid = strings.TrimSpace(defaultUserID)
			}
			if role == "" {
				role = strings.TrimSpace(c.GetHeader(headerUserRole))
			}
			if role == "" {
				role = model.UserRoleAdmin
			}
			ctx := c.Request.Context()
			if uid != "" {
				ctx = logger.WithUserID(ctx, uid)
			}
			ctx = logger.WithUserRole(ctx, role)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		// 若携带了 Authorization 头，则严格校验 JWT（防止过期 Token 被静默降级为游客）
		if raw != "" {
			if jwtMgr == nil {
				response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "auth middleware is not configured")
				c.Abort()
				return
			}
			if !strings.HasPrefix(raw, bearerPrefix) {
				response.Unauthorized(c, "missing or invalid authorization header")
				c.Abort()
				return
			}
			tokenStr := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
			claims, err := jwtMgr.ParseToken(tokenStr)
			if err != nil {
				response.Unauthorized(c, "invalid or expired token")
				c.Abort()
				return
			}
			ctx := logger.WithUserID(c.Request.Context(), claims.UserID)
			ctx = logger.WithUserRole(ctx, claims.Role)
			c.Request = c.Request.WithContext(ctx)
			c.Next()
			return
		}

		// 未携带 Authorization：作为游客放行，注入按真实 IP 隔离的 guest_key，并由后续中间件执行限额
		ctx := c.Request.Context()
		if gid := strings.TrimSpace(guestUserID); gid != "" {
			ctx = logger.WithUserID(ctx, gid)
		}
		ctx = logger.WithUserRole(ctx, model.UserRoleGuest)
		ctx = logger.WithGuestKey(ctx, guestQuotaSubject(c))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// GuestFeatureQuotaMiddleware 仅对未登录游客（role == "guest"）按真实客户端 IP 校验单功能免费体验次数（如实战/攻略/多选一各限 3 次）。
// 达到上限时返回业务码 42901，前端自动弹出登录/注册框提示解除限制。
func GuestFeatureQuotaMiddleware(limiter *ratelimit.Limiter, feature string, limit int, ttl time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limit <= 0 {
			c.Next()
			return
		}
		if !strings.EqualFold(logger.UserRoleFromContext(c.Request.Context()), model.UserRoleGuest) {
			c.Next()
			return
		}
		subject := guestQuotaSubject(c)
		dec := limiter.AllowGuestFeature(c.Request.Context(), feature, subject, limit, ttl)
		c.Writer.Header().Set("X-GuestQuota-Limit", strconv.Itoa(dec.Limit))
		c.Writer.Header().Set("X-GuestQuota-Remaining", strconv.Itoa(dec.Remaining))
		if !dec.Allowed {
			response.GuestQuotaExceeded(c, fmt.Sprintf("游客「%s」免费体验次数已达上限（限 %d 次），请登录或注册账号解除使用限制", guestFeatureLabel(feature), dec.Limit))
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireAdminMiddleware 校验当前请求必须具备管理员角色（role == "admin"），否则返回 403 Forbidden。
func RequireAdminMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.EqualFold(logger.UserRoleFromContext(c.Request.Context()), model.UserRoleAdmin) {
			response.Forbidden(c, "admin role required")
			c.Abort()
			return
		}
		c.Next()
	}
}

// RateLimitMiddleware 基于 Redis 按 user_id（无登录态时退化为客户端 IP）执行分钟级限流。
func RateLimitMiddleware(limiter *ratelimit.Limiter, scope string, limit int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limit <= 0 {
			c.Next()
			return
		}
		subject := rateLimitSubject(c)
		dec := limiter.AllowPerMinute(c.Request.Context(), scope, subject, limit)
		c.Writer.Header().Set("X-RateLimit-Limit", strconv.Itoa(dec.Limit))
		c.Writer.Header().Set("X-RateLimit-Remaining", strconv.Itoa(dec.Remaining))
		if !dec.Allowed {
			c.Writer.Header().Set("Retry-After", strconv.Itoa(int(dec.RetryAfter.Seconds())))
			response.TooManyRequests(c, fmt.Sprintf("请求过于频繁（每分钟上限 %d 次），请稍后再试", dec.Limit))
			c.Abort()
			return
		}
		c.Next()
	}
}

// DailyQuotaMiddleware 基于 Redis 按 user_id（无登录态时退化为客户端 IP）执行单日配额控制。
func DailyQuotaMiddleware(limiter *ratelimit.Limiter, scope string, limit int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || limit <= 0 {
			c.Next()
			return
		}
		subject := rateLimitSubject(c)
		dec := limiter.AllowDaily(c.Request.Context(), scope, subject, limit)
		c.Writer.Header().Set("X-DailyQuota-Limit", strconv.Itoa(dec.Limit))
		c.Writer.Header().Set("X-DailyQuota-Remaining", strconv.Itoa(dec.Remaining))
		if !dec.Allowed {
			response.TooManyRequests(c, fmt.Sprintf("今日额度已达上限（每日 %d 次），请明天再试", dec.Limit))
			c.Abort()
			return
		}
		c.Next()
	}
}

func rateLimitSubject(c *gin.Context) string {
	ctx := c.Request.Context()
	if strings.EqualFold(logger.UserRoleFromContext(ctx), model.UserRoleGuest) {
		return "guest_ip:" + realClientIP(c)
	}
	if uid := strings.TrimSpace(logger.UserIDFromContext(ctx)); uid != "" {
		return "u:" + uid
	}
	return "ip:" + realClientIP(c)
}

func guestQuotaSubject(c *gin.Context) string {
	return "ip:" + realClientIP(c)
}

// realClientIP 优先解析 Cloudflare / 反向代理透传的真实客户端 IP，避免 Cloudflare Tunnel + Nginx 场景下所有游客共享 127.0.0.1。
func realClientIP(c *gin.Context) string {
	if cfIP := strings.TrimSpace(c.GetHeader("CF-Connecting-IP")); cfIP != "" {
		return cfIP
	}
	if xff := strings.TrimSpace(c.GetHeader("X-Forwarded-For")); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	if xri := strings.TrimSpace(c.GetHeader("X-Real-IP")); xri != "" {
		return xri
	}
	return strings.TrimSpace(c.ClientIP())
}

func guestFeatureLabel(feature string) string {
	switch feature {
	case "chat":
		return "实战对话"
	case "champion_guide":
		return "英雄攻略"
	case "augment_pick":
		return "海克斯多选一"
	default:
		return "AI 体验"
	}
}
