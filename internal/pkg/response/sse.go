package response

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// 常用 SSE 事件类型。
const (
	SSEEventDelta     = "delta"
	SSEEventReasoning = "reasoning"
	SSEEventMeta      = "meta"
	SSEEventError     = "error"
	SSEEventDone      = "done"
)

// SSEWriter 封装 Gin 的 Server-Sent Events 流式推送能力，供后续 AI 流式对话复用。
type SSEWriter struct {
	c       *gin.Context
	flusher http.Flusher
}

// NewSSEWriter 设置标准 SSE 响应头并返回流式写入器。
func NewSSEWriter(c *gin.Context) (*SSEWriter, error) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("streaming unsupported by response writer")
	}

	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // 禁用 Nginx 代理缓冲，确保实时推流

	c.Status(http.StatusOK)
	flusher.Flush()

	return &SSEWriter{
		c:       c,
		flusher: flusher,
	}, nil
}

// SendEvent 发送指定事件名的 SSE 消息并立即 Flush。
func (w *SSEWriter) SendEvent(event string, data any) error {
	if err := w.c.Request.Context().Err(); err != nil {
		return err
	}

	var payload string
	switch v := data.(type) {
	case string:
		payload = v
	case []byte:
		payload = string(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("marshal sse payload failed: %w", err)
		}
		payload = string(b)
	}

	var sb strings.Builder
	if event != "" {
		sb.WriteString("event: ")
		sb.WriteString(event)
		sb.WriteByte('\n')
	}
	// 按 SSE 规范，多行 data 需逐行加 "data: " 前缀
	for _, line := range strings.Split(payload, "\n") {
		sb.WriteString("data: ")
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	sb.WriteByte('\n')

	if _, err := w.c.Writer.WriteString(sb.String()); err != nil {
		return err
	}
	w.flusher.Flush()
	return nil
}

// SendDelta 推送模型增量文本片段。
func (w *SSEWriter) SendDelta(content string) error {
	return w.SendEvent(SSEEventDelta, map[string]string{"content": content})
}

// SendReasoning 推送思考模型的增量推理片段。
func (w *SSEWriter) SendReasoning(content string) error {
	return w.SendEvent(SSEEventReasoning, map[string]string{"content": content})
}

// SendError 在流式过程中推送业务错误事件。
func (w *SSEWriter) SendError(code int, msg string) error {
	return w.SendEvent(SSEEventError, map[string]any{
		"code":    code,
		"message": msg,
	})
}

// SendDone 推送流结束事件（可附带 Token 用量、会话 ID 等元信息）。
func (w *SSEWriter) SendDone(meta any) error {
	if meta == nil {
		meta = map[string]bool{"done": true}
	}
	return w.SendEvent(SSEEventDone, meta)
}
