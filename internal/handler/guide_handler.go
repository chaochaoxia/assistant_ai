package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/schema"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const sseEventResult = "result"

// GuideHandler 承接攻略生成与海克斯决策的 HTTP / SSE 接口。
type GuideHandler struct {
	svc *service.GuideService
	log *zap.Logger
}

// NewGuideHandler 创建 GuideHandler。
func NewGuideHandler(svc *service.GuideService, log *zap.Logger) *GuideHandler {
	if log == nil {
		log = zap.L()
	}
	return &GuideHandler{
		svc: svc,
		log: log,
	}
}

// ChampionGuideRequest 单英雄攻略请求参数。
type ChampionGuideRequest struct {
	ConversationID string `json:"conversation_id"`
	Champion       string `json:"champion" binding:"required"`
	Band           string `json:"band"`
	EnemyComp      string `json:"enemy_comp"`
	Stream         bool   `json:"stream"`
}

// AugmentPickRequest 局内海克斯三选一请求参数（纯文本时 champion/tier/options 必填；传入 image_ids 截图时可省略文字）。
type AugmentPickRequest struct {
	ConversationID  string   `json:"conversation_id"`
	Champion        string   `json:"champion"`
	Tier            string   `json:"tier"`
	Options         []string `json:"options"`
	ImageIDs        []string `json:"image_ids"`
	CurrentAugments []string `json:"current_augments"`
	CurrentItems    []string `json:"current_items"`
	Band            string   `json:"band"`
	EnemyComp       string   `json:"enemy_comp"`
	Stream          bool     `json:"stream"`
}

// GenerateChampionGuide POST /api/v1/guides/champion
func (h *GuideHandler) GenerateChampionGuide(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, "ai service is not configured")
		return
	}

	var req ChampionGuideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	input := prompt.ChampionGuideInput{
		Champion:  req.Champion,
		Band:      req.Band,
		EnemyComp: req.EnemyComp,
	}

	if req.Stream {
		session, err := h.svc.StreamChampionGuide(c.Request.Context(), userID, req.ConversationID, input)
		if err != nil {
			h.handleGuideError(c, "stream champion guide failed", err)
			return
		}
		h.writeStructuredStream(c, session, func(raw string) (any, error) {
			return prompt.ParseJSON[prompt.ChampionGuideOutput](raw)
		})
		return
	}

	out, err := h.svc.GenerateChampionGuide(c.Request.Context(), userID, req.ConversationID, input)
	if err != nil {
		h.handleGuideError(c, "generate champion guide failed", err)
		return
	}
	logger.WithContextBase(h.log, c.Request.Context()).Info("champion guide final result", zap.Any("final_result", out))
	response.OK(c, out)
}

// PickAugment POST /api/v1/guides/augment-pick
func (h *GuideHandler) PickAugment(c *gin.Context) {
	if h.svc == nil {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeAIError, "ai service is not configured")
		return
	}

	var req AugmentPickRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "invalid request: "+err.Error())
		return
	}
	if len(req.ImageIDs) == 0 {
		if strings.TrimSpace(req.Champion) == "" || strings.TrimSpace(req.Tier) == "" || len(req.Options) < 2 || len(req.Options) > 6 {
			response.BadRequest(c, "when image_ids is empty, champion, tier, and 2~6 options are required")
			return
		}
	}

	userID := logger.UserIDFromContext(c.Request.Context())
	input := prompt.AugmentPickInput{
		Champion:        req.Champion,
		Tier:            req.Tier,
		Options:         req.Options,
		CurrentAugments: req.CurrentAugments,
		CurrentItems:    req.CurrentItems,
		Band:            req.Band,
		EnemyComp:       req.EnemyComp,
	}

	if req.Stream {
		session, err := h.svc.StreamPickAugment(c.Request.Context(), userID, req.ConversationID, input, req.ImageIDs)
		if err != nil {
			h.handleGuideError(c, "stream augment pick failed", err)
			return
		}
		h.writeStructuredStream(c, session, func(raw string) (any, error) {
			return prompt.ParseJSON[prompt.AugmentPickOutput](raw)
		})
		return
	}

	out, err := h.svc.PickAugment(c.Request.Context(), userID, req.ConversationID, input, req.ImageIDs)
	if err != nil {
		h.handleGuideError(c, "pick augment failed", err)
		return
	}
	logger.WithContextBase(h.log, c.Request.Context()).Info("augment pick final result", zap.Any("final_result", out))
	response.OK(c, out)
}

func (h *GuideHandler) handleGuideError(c *gin.Context, msg string, err error) {
	var blockedErr *guard.BlockedError
	if errors.As(err, &blockedErr) {
		writeBlockedError(c, blockedErr)
		return
	}
	if errors.Is(err, service.ErrConversationNotFound) {
		response.NotFound(c, "conversation not found")
		return
	}
	if errors.Is(err, service.ErrAttachmentNotFound) {
		response.NotFound(c, err.Error())
		return
	}
	if errors.Is(err, service.ErrTooManyImages) {
		response.BadRequest(c, err.Error())
		return
	}
	if errors.Is(err, service.ErrFileNotConfigured) {
		response.Fail(c, http.StatusServiceUnavailable, response.CodeInternalError, err.Error())
		return
	}
	logger.WithContextBase(h.log, c.Request.Context()).Error(msg, zap.Error(err))
	response.Fail(c, http.StatusBadGateway, response.CodeAIError, err.Error())
}

func writeBlockedError(c *gin.Context, err *guard.BlockedError) {
	code := response.CodeOffTopic
	if err.Category == guard.CategoryProhibited || err.Category == guard.CategoryPromptInjection {
		code = response.CodeBlockedContent
	}
	response.Fail(c, http.StatusBadRequest, code, err.Error())
}

// writeStructuredStream 将 Eino StreamReader 逐帧推送为 SSE delta，并在结束时解析推送结构化 JSON（event: result）与 done。
func (h *GuideHandler) writeStructuredStream(
	c *gin.Context,
	session *service.StreamGuideSession,
	parseFn func(raw string) (any, error),
) {
	defer session.Stream.Close()

	sse, err := response.NewSSEWriter(c)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}

	log := logger.WithContextBase(h.log, c.Request.Context())
	var (
		fullContent  strings.Builder
		finishReason string
		usage        *schema.TokenUsage
	)

	for {
		if err := c.Request.Context().Err(); err != nil {
			log.Info("sse client disconnected", zap.Error(err))
			return
		}

		chunk, err := session.Stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			log.Error("receive model stream chunk failed", zap.Error(err))
			_ = sse.SendError(response.CodeAIError, err.Error())
			return
		}
		if chunk == nil {
			continue
		}

		if chunk.ResponseMeta != nil {
			if chunk.ResponseMeta.Usage != nil {
				usage = chunk.ResponseMeta.Usage
			}
			if chunk.ResponseMeta.FinishReason != "" {
				finishReason = chunk.ResponseMeta.FinishReason
			}
		}
		if chunk.Content != "" {
			fullContent.WriteString(chunk.Content)
			if sendErr := sse.SendDelta(chunk.Content); sendErr != nil {
				log.Info("send sse delta stopped", zap.Error(sendErr))
				return
			}
		}
	}

	raw := fullContent.String()
	parsed, err := parseFn(raw)
	if err != nil {
		log.Warn("parse streamed json output failed",
			zap.Error(err),
			zap.String("finish_reason", finishReason),
			zap.Int("content_len", len(raw)),
			zap.String("raw_preview", previewRaw(raw, 200)),
			zap.String("raw_tail", tailRaw(raw, 300)),
		)
		// 非长度截断导致的偶发模型 JSON 格式漂移：静默重试一次同步生成，尽量无感恢复
		if finishReason != "length" && session.Retry != nil && c.Request.Context().Err() == nil {
			log.Info("retrying structured json generation silently after parse failure")
			if retried, retryUsage, retryErr := session.Retry(c.Request.Context()); retryErr == nil && retried != nil {
				parsed = retried
				if retryUsage != nil {
					usage = retryUsage
				}
				err = nil
			} else if retryErr != nil {
				log.Warn("silent retry for structured json also failed", zap.Error(retryErr))
			}
		}
	}
	if err != nil {
		errMsg := "model output is not valid structured json: " + err.Error()
		if finishReason == "length" {
			errMsg = "model output truncated by max_tokens before completing json (consider increasing max_tokens or disabling enable_thinking)"
		}
		_ = sse.SendError(response.CodeAIError, errMsg)
		return
	}

	if session.Save != nil {
		saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if saveErr := session.Save(saveCtx, parsed, usage); saveErr != nil {
			log.Error("save streamed guide exchange failed", zap.Error(saveErr))
		}
	}

	log.Info("guide stream final result", zap.Any("final_result", parsed))

	if err := sse.SendEvent(sseEventResult, parsed); err != nil {
		return
	}

	doneMeta := map[string]any{"done": true}
	if usage != nil {
		doneMeta["usage"] = usage
	}
	_ = sse.SendDone(doneMeta)
}

func previewRaw(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func tailRaw(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return "..." + string(runes[len(runes)-maxRunes:])
}
