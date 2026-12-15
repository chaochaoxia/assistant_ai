package agent_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"assistant_ai/internal/ai/agent"
	einoModel "github.com/cloudwego/eino/components/model"
	einoTool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

type stubInvokableTool struct {
	name   string
	result string
	calls  int
}

func (t *stubInvokableTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: t.name, Desc: "stub tool"}, nil
}

func (t *stubInvokableTool) InvokableRun(_ context.Context, _ string, _ ...einoTool.Option) (string, error) {
	t.calls++
	return t.result, nil
}

type scriptedToolModel struct {
	mu          sync.Mutex
	boundTools  []*schema.ToolInfo
	genStep     int
	streamStep  int
	genReplies  []*schema.Message
	streamTurns [][]*schema.Message
}

func (m *scriptedToolModel) WithTools(tools []*schema.ToolInfo) (einoModel.ToolCallingChatModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.boundTools = append([]*schema.ToolInfo(nil), tools...)
	return m, nil
}

func (m *scriptedToolModel) Generate(_ context.Context, _ []*schema.Message, _ ...einoModel.Option) (*schema.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.genStep >= len(m.genReplies) {
		return schema.AssistantMessage("fallback", nil), nil
	}
	resp := m.genReplies[m.genStep]
	m.genStep++
	return resp, nil
}

func (m *scriptedToolModel) Stream(_ context.Context, _ []*schema.Message, _ ...einoModel.Option) (*schema.StreamReader[*schema.Message], error) {
	m.mu.Lock()
	idx := m.streamStep
	m.streamStep++
	var chunks []*schema.Message
	if idx < len(m.streamTurns) {
		chunks = m.streamTurns[idx]
	}
	m.mu.Unlock()

	sr, sw := schema.Pipe[*schema.Message](len(chunks) + 1)
	go func() {
		defer sw.Close()
		for _, ch := range chunks {
			sw.Send(ch, nil)
		}
	}()
	return sr, nil
}

func TestToolRunnerSyncAndHook(t *testing.T) {
	ctx := context.Background()
	toolStub := &stubInvokableTool{
		name:   "get_champion_build",
		result: `{"content":[{"type":"text","text":"{\"patch\":\"26.24\",\"champion_id\":\"Kaisa\",\"champion_name\":\"卡莎\"}"}]}`,
	}

	cm := &scriptedToolModel{
		genReplies: []*schema.Message{
			{
				Role: schema.Assistant,
				ToolCalls: []schema.ToolCall{
					{
						ID:       "call_1",
						Function: schema.FunctionCall{Name: "get_champion_build", Arguments: `{"champion":"卡莎"}`},
					},
				},
			},
			schema.AssistantMessage("根据 26.24 实时数据，卡莎核心推荐秘术冲拳。", nil),
		},
	}

	var hookTool, hookPayload string
	runner, err := agent.NewToolRunner(ctx, cm, []einoTool.BaseTool{toolStub}, 4, func(name, payload string) {
		hookTool = name
		hookPayload = payload
	}, zap.NewNop())
	if err != nil {
		t.Fatalf("NewToolRunner failed: %v", err)
	}

	resp, err := runner.Run(ctx, []*schema.Message{schema.UserMessage("卡莎现在版本怎么玩？")})
	if err != nil {
		t.Fatalf("runner.Run failed: %v", err)
	}
	if !strings.Contains(resp.Content, "秘术冲拳") {
		t.Fatalf("unexpected final reply: %q", resp.Content)
	}
	if toolStub.calls != 1 {
		t.Fatalf("expected 1 tool call, got %d", toolStub.calls)
	}
	if hookTool != "get_champion_build" || !strings.Contains(hookPayload, `"champion_id":"Kaisa"`) {
		t.Fatalf("expected unwrapped hook payload, got tool=%q payload=%q", hookTool, hookPayload)
	}
}

func TestToolRunnerStreamWithToolCall(t *testing.T) {
	ctx := context.Background()
	toolStub := &stubInvokableTool{
		name:   "get_champion_tier_list",
		result: `{"patch":"26.24","items":[{"champion_name":"卡莎","tier":"S"}]}`,
	}

	cm := &scriptedToolModel{
		streamTurns: [][]*schema.Message{
			// Round 1: 流式输出工具调用
			{
				{
					Role: schema.Assistant,
					ToolCalls: []schema.ToolCall{
						{
							Index:    intPtr(0),
							ID:       "call_stream_1",
							Function: schema.FunctionCall{Name: "get_champion_tier_list", Arguments: `{"tier":"S"}`},
						},
					},
				},
			},
			// Round 2: 流式输出最终正文
			{
				{Role: schema.Assistant, Content: "26.24 版本 S 级英雄"},
				{Role: schema.Assistant, Content: "首推卡莎！", ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"}},
			},
		},
	}

	runner, err := agent.NewToolRunner(ctx, cm, []einoTool.BaseTool{toolStub}, 4, nil, zap.NewNop())
	if err != nil {
		t.Fatalf("NewToolRunner failed: %v", err)
	}

	sr, err := runner.Stream(ctx, []*schema.Message{schema.UserMessage("当前版本 S 级英雄有哪些？")})
	if err != nil {
		t.Fatalf("runner.Stream failed: %v", err)
	}
	defer sr.Close()

	var sb strings.Builder
	for {
		ch, recvErr := sr.Recv()
		if errors.Is(recvErr, io.EOF) {
			break
		}
		if recvErr != nil {
			t.Fatalf("stream recv error: %v", recvErr)
		}
		sb.WriteString(ch.Content)
	}

	got := sb.String()
	if got != "26.24 版本 S 级英雄首推卡莎！" {
		t.Fatalf("unexpected streamed text: %q", got)
	}
	if toolStub.calls != 1 {
		t.Fatalf("expected 1 tool call during stream, got %d", toolStub.calls)
	}
}

func intPtr(v int) *int { return &v }
