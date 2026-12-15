package handler

import (
	"net/http"

	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// AssetHandler 对外提供英雄头像、海克斯图标、装备图标等静态资源字典接口。
type AssetHandler struct {
	svc *service.AssetService
	log *zap.Logger
}

// NewAssetHandler 创建 AssetHandler。
func NewAssetHandler(svc *service.AssetService, log *zap.Logger) *AssetHandler {
	if log == nil {
		log = zap.L()
	}
	return &AssetHandler{
		svc: svc,
		log: log,
	}
}

// GetCatalog GET /api/v1/assets/catalog
func (h *AssetHandler) GetCatalog(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "asset catalog service is not configured")
		return
	}
	catalog, err := h.svc.GetCatalog(c.Request.Context())
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("load asset catalog failed", zap.Error(err))
		response.Fail(c, http.StatusBadGateway, response.CodeAIError, "failed to load asset catalog: "+err.Error())
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	response.OK(c, catalog)
}
