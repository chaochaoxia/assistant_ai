package handler

import (
	"errors"
	"net/http"
	"strings"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// SeasonHandler 提供当前激活赛季查询（公开）与管理员大版本热更新接口。
type SeasonHandler struct {
	svc *service.SeasonService
	log *zap.Logger
}

// NewSeasonHandler 创建赛季版本处理器。
func NewSeasonHandler(svc *service.SeasonService, log *zap.Logger) *SeasonHandler {
	if log == nil {
		log = zap.L()
	}
	return &SeasonHandler{svc: svc, log: log}
}

type UpsertSeasonRequest struct {
	SeasonName      string                       `json:"season_name"`
	AppTitle        string                       `json:"app_title"`
	ChatTitle       string                       `json:"chat_title"`
	MechanicLabel   string                       `json:"mechanic_label"`
	MechanicDesc    string                       `json:"mechanic_desc"`
	MechanicOptions []model.SeasonMechanicOption `json:"mechanic_options"`
	MechanicAliases map[string]string            `json:"mechanic_aliases"`
	RemovedAugments []string                     `json:"removed_augments"`
	ExtraRules      string                       `json:"extra_rules"`
	QuickPrompts    []string                     `json:"quick_prompts"`
	Activate        bool                         `json:"activate"`
}

// GetActive GET /api/v1/season/active（公开：供前端动态渲染标题、赛季机制与快捷提问）
func (h *SeasonHandler) GetActive(c *gin.Context) {
	if h.svc == nil {
		response.OK(c, model.DefaultSeasonProfile())
		return
	}
	response.OK(c, h.svc.GetActive(c.Request.Context()))
}

// List GET /api/v1/admin/seasons（管理员：查看所有已配置的大版本）
func (h *SeasonHandler) List(c *gin.Context) {
	if h.svc == nil {
		response.OK(c, gin.H{"items": []model.SeasonProfile{model.DefaultSeasonProfile()}})
		return
	}
	items, err := h.svc.List(c.Request.Context())
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("list season profiles failed", zap.Error(err))
		response.InternalError(c, "list season profiles failed")
		return
	}
	response.OK(c, gin.H{"items": items})
}

// Upsert PUT /api/v1/admin/seasons/:version（管理员：创建或更新大版本配置，可一键 activate 立即生效）
func (h *SeasonHandler) Upsert(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "season service is not configured")
		return
	}
	version := strings.TrimSpace(c.Param("version"))
	if version == "" {
		response.BadRequest(c, "version path parameter is required")
		return
	}

	var req UpsertSeasonRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	saved, err := h.svc.Upsert(c.Request.Context(), model.SeasonProfile{
		Version:         version,
		SeasonName:      req.SeasonName,
		AppTitle:        req.AppTitle,
		ChatTitle:       req.ChatTitle,
		MechanicLabel:   req.MechanicLabel,
		MechanicDesc:    req.MechanicDesc,
		MechanicOptions: req.MechanicOptions,
		MechanicAliases: req.MechanicAliases,
		RemovedAugments: req.RemovedAugments,
		ExtraRules:      req.ExtraRules,
		QuickPrompts:    req.QuickPrompts,
	}, req.Activate)
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("upsert season profile failed", zap.String("version", version), zap.Error(err))
		response.BadRequest(c, err.Error())
		return
	}
	response.OK(c, saved)
}

// Activate POST /api/v1/admin/seasons/:version/activate（管理员：热切换全站激活的大版本）
func (h *SeasonHandler) Activate(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "season service is not configured")
		return
	}
	version := strings.TrimSpace(c.Param("version"))
	if version == "" {
		response.BadRequest(c, "version path parameter is required")
		return
	}

	saved, err := h.svc.Activate(c.Request.Context(), version)
	if err != nil {
		if errors.Is(err, service.ErrSeasonNotFound) {
			response.NotFound(c, "season profile not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("activate season profile failed", zap.String("version", version), zap.Error(err))
		response.InternalError(c, "activate season profile failed")
		return
	}
	response.OK(c, saved)
}
