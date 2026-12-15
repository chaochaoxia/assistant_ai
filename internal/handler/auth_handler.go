package handler

import (
	"errors"
	"net/http"

	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// AuthHandler 承接用户注册、登录与个人信息接口。
type AuthHandler struct {
	svc *service.AuthService
	log *zap.Logger
}

// NewAuthHandler 创建 AuthHandler。
func NewAuthHandler(svc *service.AuthService, log *zap.Logger) *AuthHandler {
	if log == nil {
		log = zap.L()
	}
	return &AuthHandler{
		svc: svc,
		log: log,
	}
}

type RegisterRequest struct {
	Username string `json:"username" binding:"required,min=3,max=64"`
	Password string `json:"password" binding:"required,min=6,max=64"`
	Nickname string `json:"nickname" binding:"max=64"`
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// Register POST /api/v1/auth/register
func (h *AuthHandler) Register(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "auth service is not configured")
		return
	}

	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	res, err := h.svc.Register(c.Request.Context(), req.Username, req.Password, req.Nickname)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUsernameTaken):
			response.Conflict(c, "username already exists")
		default:
			logger.WithContextBase(h.log, c.Request.Context()).Error("register user failed", zap.Error(err))
			response.InternalError(c, "register failed")
		}
		return
	}

	response.OK(c, res)
}

// Login POST /api/v1/auth/login
func (h *AuthHandler) Login(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "auth service is not configured")
		return
	}

	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	res, err := h.svc.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidCredentials):
			response.Unauthorized(c, "invalid username or password")
		case errors.Is(err, service.ErrUserDisabled):
			response.Fail(c, http.StatusForbidden, response.CodeForbidden, "user account is disabled")
		default:
			logger.WithContextBase(h.log, c.Request.Context()).Error("login user failed", zap.Error(err))
			response.InternalError(c, "login failed")
		}
		return
	}

	response.OK(c, res)
}

// Me GET /api/v1/auth/me
func (h *AuthHandler) Me(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "auth service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	if userID == "" {
		response.Unauthorized(c, "unauthorized")
		return
	}

	user, err := h.svc.GetProfile(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) {
			response.NotFound(c, "user not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("get user profile failed", zap.Error(err))
		response.InternalError(c, "get profile failed")
		return
	}

	response.OK(c, user)
}
