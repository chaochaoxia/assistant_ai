package callback

import (
	"context"
	"errors"
	"testing"
	"time"

	"assistant_ai/internal/pkg/logger"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestZapHandlerLogsEndAndError(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	log := zap.New(core)

	handler := NewZapHandler(log)
	ctx := logger.WithRequestID(context.Background(), "req-cb-001")
	info := &callbacks.RunInfo{
		Name:      "test_chat_model",
		Type:      "OpenAI",
		Component: components.ComponentOfChatModel,
	}

	ctx = handler.OnStart(ctx, info, &model.CallbackInput{
		Messages: []*schema.Message{schema.UserMessage("hello")},
		Config:   &model.Config{Model: "qwen4-max"},
	})
	_ = handler.OnEnd(ctx, info, &model.CallbackOutput{
		Config: &model.Config{Model: "qwen4-max"},
		TokenUsage: &model.TokenUsage{
			PromptTokens:     10,
			CompletionTokens: 20,
			TotalTokens:      30,
		},
	})
	_ = handler.OnError(ctx, info, errors.New("upstream timeout"))

	if logs.Len() != 3 {
		t.Fatalf("expected 3 log entries, got %d", logs.Len())
	}

	endEntry := logs.All()[1]
	fields := endEntry.ContextMap()
	if fields["request_id"] != "req-cb-001" {
		t.Errorf("request_id = %v, want req-cb-001", fields["request_id"])
	}
	if fields["total_tokens"] != int64(30) {
		t.Errorf("total_tokens = %v, want 30", fields["total_tokens"])
	}
}

func TestZapHandlerLogsStreamOutput(t *testing.T) {
	core, logs := observer.New(zapcore.DebugLevel)
	log := zap.New(core)

	handler := NewZapHandler(log)
	ctx := logger.WithRequestID(context.Background(), "req-stream-001")
	info := &callbacks.RunInfo{
		Name:      "stream_chat_model",
		Type:      "OpenAI",
		Component: components.ComponentOfChatModel,
	}

	ctx = handler.OnStart(ctx, info, &model.CallbackInput{
		Messages: []*schema.Message{schema.UserMessage("stream")},
	})

	sr, sw := schema.Pipe[callbacks.CallbackOutput](2)
	sw.Send(&model.CallbackOutput{
		Config:  &model.Config{Model: "qwen4-max"},
		Message: schema.AssistantMessage("chunk1", nil),
	}, nil)
	sw.Send(&model.CallbackOutput{
		Config: &model.Config{Model: "qwen4-max"},
		TokenUsage: &model.TokenUsage{
			PromptTokens:     5,
			CompletionTokens: 15,
			TotalTokens:      20,
		},
	}, nil)
	sw.Close()

	_ = handler.OnEndWithStreamOutput(ctx, info, sr)

	// 等待异步流消费日志完成
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if logs.FilterMessage("eino component stream end").Len() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	matched := logs.FilterMessage("eino component stream end")
	if matched.Len() != 1 {
		t.Fatalf("expected 1 stream end log, got %d", matched.Len())
	}
	fields := matched.All()[0].ContextMap()
	if fields["stream_chunks"] != int64(2) || fields["total_tokens"] != int64(20) {
		t.Errorf("unexpected stream fields: %+v", fields)
	}
}
