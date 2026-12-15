package handler

import (
	"errors"
	"io"
	"net/http"

	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// FileHandler 承接多模态图片上传与隔离预览接口。
type FileHandler struct {
	svc *service.FileService
	log *zap.Logger
}

// NewFileHandler 创建 FileHandler。
func NewFileHandler(svc *service.FileService, log *zap.Logger) *FileHandler {
	if log == nil {
		log = zap.L()
	}
	return &FileHandler{
		svc: svc,
		log: log,
	}
}

// Upload POST /api/v1/files/upload (multipart/form-data, field="file")
func (h *FileHandler) Upload(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "file service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.BadRequest(c, "missing multipart form field 'file': "+err.Error())
		return
	}

	maxBytes := h.svc.MaxFileSizeBytes()
	if fileHeader.Size > maxBytes {
		response.BadRequest(c, "image exceeds max allowed size")
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		response.BadRequest(c, "open uploaded file failed: "+err.Error())
		return
	}
	defer f.Close()

	// 多读 1 字节用于准确触发超限校验
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("read uploaded file failed", zap.Error(err))
		response.InternalError(c, "read uploaded file failed")
		return
	}

	att, err := h.svc.UploadImage(c.Request.Context(), userID, fileHeader.Filename, data)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrUnsupportedImage), errors.Is(err, service.ErrImageTooLarge):
			response.BadRequest(c, err.Error())
		default:
			logger.WithContextBase(h.log, c.Request.Context()).Error("upload image failed", zap.Error(err))
			response.InternalError(c, "upload image failed")
		}
		return
	}

	response.OK(c, att)
}

// Get GET /api/v1/files/:id
func (h *FileHandler) Get(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "file service is not configured")
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	fileID := c.Param("id")

	att, data, err := h.svc.GetImageData(c.Request.Context(), userID, fileID)
	if err != nil {
		if errors.Is(err, service.ErrAttachmentNotFound) {
			response.NotFound(c, "file not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("get image failed", zap.Error(err))
		response.InternalError(c, "get file failed")
		return
	}

	c.Data(http.StatusOK, att.MimeType, data)
}
