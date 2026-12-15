package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const maxKnowledgeFileBytes = 10 * 1024 * 1024 // 10MB

// KnowledgeHandler 承接 RAG 知识库文档导入、查询、删除与检索测试接口。
type KnowledgeHandler struct {
	svc *service.KnowledgeService
	log *zap.Logger
}

// NewKnowledgeHandler 创建 KnowledgeHandler。
func NewKnowledgeHandler(svc *service.KnowledgeService, log *zap.Logger) *KnowledgeHandler {
	if log == nil {
		log = zap.L()
	}
	return &KnowledgeHandler{
		svc: svc,
		log: log,
	}
}

type IngestDocumentRequest struct {
	Title      string `json:"title" binding:"required,max=255"`
	Content    string `json:"content" binding:"required"`
	Visibility string `json:"visibility" binding:"omitempty,oneof=public private"`
	Source     string `json:"source" binding:"max=255"`
}

type SearchKnowledgeRequest struct {
	Query string `json:"query" binding:"required"`
	TopK  int    `json:"top_k"`
}

// IngestDocument POST /api/v1/knowledge/documents
// 同时支持 application/json ({title, content, visibility}) 与 multipart/form-data (file + 可选 title/visibility)。
func (h *KnowledgeHandler) IngestDocument(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "knowledge service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	var uidPtr *string
	if userID != "" {
		uidPtr = &userID
	}

	var title, content, visibility, source string
	if strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		fh, err := c.FormFile("file")
		if err != nil {
			response.BadRequest(c, "missing multipart field 'file': "+err.Error())
			return
		}
		f, err := fh.Open()
		if err != nil {
			response.BadRequest(c, "open file failed: "+err.Error())
			return
		}
		defer f.Close()

		data, err := io.ReadAll(io.LimitReader(f, maxKnowledgeFileBytes+1))
		if err != nil {
			response.InternalError(c, "read file failed")
			return
		}
		if int64(len(data)) > maxKnowledgeFileBytes {
			response.BadRequest(c, "knowledge file exceeds 10MB limit")
			return
		}

		title = strings.TrimSpace(c.PostForm("title"))
		if title == "" {
			title = fh.Filename
		}
		visibility = c.PostForm("visibility")
		source = fh.Filename
		content = string(data)
	} else {
		var req IngestDocumentRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "invalid request: "+err.Error())
			return
		}
		title = req.Title
		content = req.Content
		visibility = req.Visibility
		source = req.Source
	}

	if strings.EqualFold(strings.TrimSpace(visibility), model.VisibilityPublic) &&
		!strings.EqualFold(logger.UserRoleFromContext(c.Request.Context()), model.UserRoleAdmin) {
		response.Forbidden(c, "only admin can ingest public knowledge documents")
		return
	}

	doc, err := h.svc.IngestMarkdown(c.Request.Context(), uidPtr, visibility, title, source, content)
	if err != nil {
		if errors.Is(err, service.ErrRAGNotConfigured) {
			response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, err.Error())
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("ingest knowledge document failed", zap.Error(err))
		response.Fail(c, http.StatusBadGateway, response.CodeAIError, err.Error())
		return
	}
	response.OK(c, doc)
}

// ListDocuments GET /api/v1/knowledge/documents
func (h *KnowledgeHandler) ListDocuments(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "knowledge service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	docs, err := h.svc.ListDocuments(c.Request.Context(), userID)
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("list knowledge documents failed", zap.Error(err))
		response.InternalError(c, "list knowledge documents failed")
		return
	}
	response.OK(c, gin.H{"items": docs})
}

// DeleteDocument DELETE /api/v1/knowledge/documents/:id
func (h *KnowledgeHandler) DeleteDocument(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "knowledge service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	docID := c.Param("id")
	if err := h.svc.DeleteDocument(c.Request.Context(), userID, docID); err != nil {
		if errors.Is(err, service.ErrKnowledgeDocNotFound) {
			response.NotFound(c, "knowledge document not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("delete knowledge document failed", zap.Error(err))
		response.InternalError(c, "delete knowledge document failed")
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// Search POST /api/v1/knowledge/search
func (h *KnowledgeHandler) Search(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "knowledge service is not configured")
		return
	}

	var req SearchKnowledgeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	chunks, err := h.svc.Search(c.Request.Context(), userID, req.Query, req.TopK)
	if err != nil {
		if errors.Is(err, service.ErrRAGNotConfigured) {
			response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, err.Error())
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("search knowledge failed", zap.Error(err))
		response.Fail(c, http.StatusBadGateway, response.CodeAIError, err.Error())
		return
	}
	response.OK(c, gin.H{"items": chunks})
}

// SyncPatch POST /api/v1/knowledge/sync-patch
// 主动检查 arammayhem.com 最新游戏版本号；若版本已更新，自动将旧版本动态英雄知识标为 stale。
func (h *KnowledgeHandler) SyncPatch(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "knowledge service is not configured")
		return
	}
	res, err := h.svc.SyncPatch(c.Request.Context())
	if err != nil {
		if errors.Is(err, service.ErrMCPNotConfigured) {
			response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, err.Error())
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("sync patch version failed", zap.Error(err))
		response.Fail(c, http.StatusBadGateway, response.CodeAIError, err.Error())
		return
	}
	response.OK(c, res)
}
