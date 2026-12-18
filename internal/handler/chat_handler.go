package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/schema"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// ChatHandler 承接多用户隔离的会话管理与多轮对话接口。
type ChatHandler struct {
	svc *service.ChatService
	log *zap.Logger
}

// NewChatHandler 创建 ChatHandler。
func NewChatHandler(svc *service.ChatService, log *zap.Logger) *ChatHandler {
	if log == nil {
		log = zap.L()
	}
	return &ChatHandler{
		svc: svc,
		log: log,
	}
}

type CreateConversationRequest struct {
	Title     string `json:"title" binding:"max=128"`
	Scene     string `json:"scene" binding:"omitempty,oneof=chat champion_guide augment_pick"`
	Champion  string `json:"champion" binding:"max=64"`
	Band      string `json:"band" binding:"max=64"`
	EnemyComp string `json:"enemy_comp" binding:"max=128"`
}

type RenameConversationRequest struct {
	Title string `json:"title" binding:"required,max=128"`
}

type SendMessageRequest struct {
	Content  string   `json:"content"`
	ImageIDs []string `json:"image_ids"`
	Model    string   `json:"model"` // 可选：前端动态切换抽象引擎 ID（chase-spark / chase-nova）
	Stream   bool     `json:"stream"`
}

// CreateConversation POST /api/v1/conversations
func (h *ChatHandler) CreateConversation(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())

	var req CreateConversationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	conv, err := h.svc.CreateConversation(c.Request.Context(), userID, service.CreateConversationInput{
		Title:     req.Title,
		Scene:     req.Scene,
		Champion:  req.Champion,
		Band:      req.Band,
		EnemyComp: req.EnemyComp,
	})
	if err != nil {
		var limitErr *service.ConversationLimitError
		if errors.As(err, &limitErr) {
			if limitErr.IsGuest {
				response.GuestQuotaExceeded(c, limitErr.Error())
			} else {
				response.TooManyRequests(c, limitErr.Error())
			}
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("create conversation failed", zap.Error(err))
		response.InternalError(c, "create conversation failed")
		return
	}
	response.OK(c, conv)
}

// ListConversations GET /api/v1/conversations?limit=20&offset=0
func (h *ChatHandler) ListConversations(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	list, total, err := h.svc.ListConversations(c.Request.Context(), userID, limit, offset)
	if err != nil {
		logger.WithContextBase(h.log, c.Request.Context()).Error("list conversations failed", zap.Error(err))
		response.InternalError(c, "list conversations failed")
		return
	}
	response.OK(c, gin.H{
		"items":             list,
		"total":             total,
		"max_conversations": h.svc.MaxConversations(c.Request.Context()),
	})
}

// RenameConversation PATCH /api/v1/conversations/:id
func (h *ChatHandler) RenameConversation(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())
	convID := c.Param("id")

	var req RenameConversationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	if err := h.svc.RenameConversation(c.Request.Context(), userID, convID, req.Title); err != nil {
		if errors.Is(err, service.ErrConversationNotFound) {
			response.NotFound(c, "conversation not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("rename conversation failed", zap.Error(err))
		response.InternalError(c, "rename conversation failed")
		return
	}
	response.OK(c, gin.H{"id": convID, "title": req.Title})
}

// DeleteConversation DELETE /api/v1/conversations/:id
func (h *ChatHandler) DeleteConversation(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())
	convID := c.Param("id")

	if err := h.svc.DeleteConversation(c.Request.Context(), userID, convID); err != nil {
		if errors.Is(err, service.ErrConversationNotFound) {
			response.NotFound(c, "conversation not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("delete conversation failed", zap.Error(err))
		response.InternalError(c, "delete conversation failed")
		return
	}
	response.OK(c, gin.H{"deleted": true})
}

// ListMessages GET /api/v1/conversations/:id/messages
func (h *ChatHandler) ListMessages(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())
	convID := c.Param("id")

	msgs, err := h.svc.ListMessages(c.Request.Context(), userID, convID)
	if err != nil {
		if errors.Is(err, service.ErrConversationNotFound) {
			response.NotFound(c, "conversation not found")
			return
		}
		logger.WithContextBase(h.log, c.Request.Context()).Error("list messages failed", zap.Error(err))
		response.InternalError(c, "list messages failed")
		return
	}
	response.OK(c, gin.H{"items": msgs})
}

// SendMessage POST /api/v1/conversations/:id/messages
func (h *ChatHandler) SendMessage(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, "chat service is not configured")
		return
	}
	userID := logger.UserIDFromContext(c.Request.Context())
	convID := c.Param("id")

	var req SendMessageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Content) == "" && len(req.ImageIDs) == 0 {
		response.BadRequest(c, "content or image_ids is required")
		return
	}

	if req.Stream {
		session, err := h.svc.StreamMessage(c.Request.Context(), userID, convID, req.Content, req.ImageIDs, req.Model)
		if err != nil {
			h.handleChatError(c, err)
			return
		}
		h.writeChatStream(c, session)
		return
	}

	reply, err := h.svc.SendMessage(c.Request.Context(), userID, convID, req.Content, req.ImageIDs, req.Model)
	if err != nil {
		h.handleChatError(c, err)
		return
	}
	logger.WithContextBase(h.log, c.Request.Context()).Info("chat final result",
		zap.String("conversation_id", convID),
		zap.String("message_id", reply.ID),
		zap.String("final_reply", reply.Content),
	)
	response.OK(c, reply)
}

func (h *ChatHandler) handleChatError(c *gin.Context, err error) {
	var blockedErr *guard.BlockedError
	if errors.As(err, &blockedErr) {
		writeBlockedError(c, blockedErr)
		return
	}
	switch {
	case errors.Is(err, service.ErrConversationNotFound):
		response.NotFound(c, "conversation not found")
	case errors.Is(err, service.ErrAttachmentNotFound):
		response.NotFound(c, err.Error())
	case errors.Is(err, service.ErrTooManyImages):
		response.BadRequest(c, err.Error())
	case errors.Is(err, service.ErrLLMNotConfigured), errors.Is(err, service.ErrFileNotConfigured):
		response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, err.Error())
	default:
		logger.WithContextBase(h.log, c.Request.Context()).Error("chat request failed", zap.Error(err))
		response.Fail(c, http.StatusBadGateway, response.CodeAIError, err.Error())
	}
}

func (h *ChatHandler) writeChatStream(c *gin.Context, session *service.StreamChatSession) {
	defer session.Stream.Close()

	sse, err := response.NewSSEWriter(c)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}

	log := logger.WithContextBase(h.log, c.Request.Context())
	var (
		fullContent strings.Builder
		usage       *schema.TokenUsage
	)

	for {
		if err := c.Request.Context().Err(); err != nil {
			log.Info("chat sse client disconnected", zap.Error(err))
			break
		}

		chunk, err := session.Stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Error("receive chat stream chunk failed", zap.Error(err))
			_ = sse.SendError(response.CodeAIError, err.Error())
			return
		}
		if chunk == nil {
			continue
		}

		if chunk.ResponseMeta != nil && chunk.ResponseMeta.Usage != nil {
			usage = chunk.ResponseMeta.Usage
		}
		if chunk.Content != "" {
			fullContent.WriteString(chunk.Content)
			if sendErr := sse.SendDelta(chunk.Content); sendErr != nil {
				break
			}
		}
	}

	replyText := fullContent.String()
	var savedID string
	if strings.TrimSpace(replyText) != "" {
		// 即使客户端提前断开也用独立超时 context 将已生成的回复落库
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		saved, saveErr := session.Save(saveCtx, replyText, usage)
		if saveErr != nil {
			log.Error("save streamed assistant message failed", zap.Error(saveErr))
		} else if saved != nil {
			savedID = saved.ID
		}
		log.Info("chat stream final result",
			zap.String("message_id", savedID),
			zap.String("final_reply", replyText),
		)
	}

	doneMeta := map[string]any{
		"done":       true,
		"message_id": savedID,
		"model":      session.Model,
	}
	if usage != nil {
		doneMeta["usage"] = usage
	}
	_ = sse.SendDone(doneMeta)
}
