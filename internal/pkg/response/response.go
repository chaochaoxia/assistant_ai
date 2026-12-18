package response

import (
	"net/http"

	"assistant_ai/internal/pkg/logger"
	"github.com/gin-gonic/gin"
)

// 业务状态码定义。
const (
	CodeOK             = 0
	CodeBadRequest     = 40000
	CodeBlockedContent = 40001 // 命中违禁词或 Prompt 注入
	CodeOffTopic       = 40002 // 与 LOL 游戏无关的问题
	CodeUnauthorized   = 40100
	CodeForbidden       = 40300
	CodeNotFound        = 40400
	CodeConflict           = 40900
	CodeTooManyRequests    = 42900
	CodeGuestQuotaExceeded = 42901 // 游客免费体验次数已达上限，需登录解除限制
	CodeInternalError      = 50000
	CodeAIError            = 50200
)

// Body 统一 HTTP JSON 响应结构。
type Body struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

// OK 返回成功响应。
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Body{
		Code:      CodeOK,
		Message:   "ok",
		Data:      data,
		RequestID: logger.RequestIDFromContext(c.Request.Context()),
	})
}

// Fail 返回自定义错误响应。
func Fail(c *gin.Context, httpStatus int, code int, msg string) {
	c.JSON(httpStatus, Body{
		Code:      code,
		Message:   msg,
		RequestID: logger.RequestIDFromContext(c.Request.Context()),
	})
}

// BadRequest 返回 400 参数错误。
func BadRequest(c *gin.Context, msg string) {
	Fail(c, http.StatusBadRequest, CodeBadRequest, msg)
}

// NotFound 返回 404 资源不存在。
func NotFound(c *gin.Context, msg string) {
	Fail(c, http.StatusNotFound, CodeNotFound, msg)
}

// Unauthorized 返回 401 未认证错误。
func Unauthorized(c *gin.Context, msg string) {
	Fail(c, http.StatusUnauthorized, CodeUnauthorized, msg)
}

// Forbidden 返回 403 权限不足错误。
func Forbidden(c *gin.Context, msg string) {
	Fail(c, http.StatusForbidden, CodeForbidden, msg)
}

// TooManyRequests 返回 429 触发限流或每日配额超限错误。
func TooManyRequests(c *gin.Context, msg string) {
	Fail(c, http.StatusTooManyRequests, CodeTooManyRequests, msg)
}

// GuestQuotaExceeded 返回 429 游客单功能免费次数已达上限错误（业务码 42901，前端据此自动弹出登录框）。
func GuestQuotaExceeded(c *gin.Context, msg string) {
	Fail(c, http.StatusTooManyRequests, CodeGuestQuotaExceeded, msg)
}

// Conflict 返回 409 资源冲突错误（如用户名已存在）。
func Conflict(c *gin.Context, msg string) {
	Fail(c, http.StatusConflict, CodeConflict, msg)
}

// InternalError 返回 500 服务内部错误。
func InternalError(c *gin.Context, msg string) {
	Fail(c, http.StatusInternalServerError, CodeInternalError, msg)
}
