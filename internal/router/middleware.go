package router

import (
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

const (
	headerRequestID     = "X-Request-ID"
	headerAuthorization = "Authorization"
	headerUserID        = "X-User-ID"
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
		h.Set("Access-Control-Expose-Headers", "X-Request-ID")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// JWTAuthMiddleware 校验 Bearer Token 并将 user_id 注入 Request Context，实现多用户隔离。
// 当 enabled=false 时关闭强制校验：依次优先使用有效 Bearer Token > X-User-ID > defaultUserID，免传任何鉴权头。
func JWTAuthMiddleware(jwtMgr *auth.JWTManager, enabled bool, defaultUserID string) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := strings.TrimSpace(c.GetHeader(headerAuthorization))

		if !enabled {
			var uid string
			if strings.HasPrefix(raw, bearerPrefix) && jwtMgr != nil {
				tokenStr := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
				if claims, err := jwtMgr.ParseToken(tokenStr); err == nil {
					uid = claims.UserID
				}
			}
			if uid == "" {
				uid = strings.TrimSpace(c.GetHeader(headerUserID))
			}
			if uid == "" {
				uid = strings.TrimSpace(defaultUserID)
			}
			if uid != "" {
				c.Request = c.Request.WithContext(logger.WithUserID(c.Request.Context(), uid))
			}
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
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
