package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	aiTool "assistant_ai/internal/ai/tool"
	"assistant_ai/internal/pkg/logger"
	einoModel "github.com/cloudwego/eino/components/model"
	einoTool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

const defaultMaxToolSteps = 4

// ToolResultHook 在单次工具调用成功后触发（例如 get_champion_build 完成后异步反哺 RAG 知识库）。
type ToolResultHook func(toolName string, resultText string)

// ToolRunner 封装 Eino ToolCallingChatModel 与 MCP/本地工具的多步工具调用执行循环（支持同步 Run、流式 Stream 及懒绑定重连）。
type ToolRunner struct {
	baseModel    einoModel.ToolCallingChatModel
	toolProvider func() []einoTool.BaseTool
	maxSteps     int
	onResult     ToolResultHook
	log          *zap.Logger

	mu         sync.RWMutex
	boundModel einoModel.ToolCallingChatModel
	invokable  map[string]einoTool.InvokableTool
}

// NewToolRunner 绑定 Eino 工具列表并返回支持多步 Tool Calling 的执行器。
func NewToolRunner(
	ctx context.Context,
	baseModel einoModel.ToolCallingChatModel,
	tools []einoTool.BaseTool,
	maxSteps int,
	onResult ToolResultHook,
	log *zap.Logger,
) (*ToolRunner, error) {
	r := newBaseToolRunner(baseModel, nil, maxSteps, onResult, log)
	if baseModel == nil {
		return nil, fmt.Errorf("base chat model is nil")
	}
	if err := r.bindTools(ctx, tools); err != nil {
		return nil, err
	}
	return r, nil
}

// NewLazyToolRunner 创建支持懒绑定 MCP 工具的执行器：若主服务先于 MCP Server 启动，后续 MCP 就绪时会自动发现并绑定工具。
func NewLazyToolRunner(
	ctx context.Context,
	baseModel einoModel.ToolCallingChatModel,
	toolProvider func() []einoTool.BaseTool,
	maxSteps int,
	onResult ToolResultHook,
	log *zap.Logger,
) (*ToolRunner, error) {
	if baseModel == nil {
		return nil, fmt.Errorf("base chat model is nil")
	}
	r := newBaseToolRunner(baseModel, toolProvider, maxSteps, onResult, log)
	if toolProvider != nil {
		if tools := toolProvider(); len(tools) > 0 {
			_ = r.bindTools(ctx, tools)
		}
	}
	return r, nil
}

func newBaseToolRunner(
	baseModel einoModel.ToolCallingChatModel,
	toolProvider func() []einoTool.BaseTool,
	maxSteps int,
	onResult ToolResultHook,
	log *zap.Logger,
) *ToolRunner {
	if log == nil {
		log = zap.L()
	}
	if maxSteps <= 0 {
		maxSteps = defaultMaxToolSteps
	}
	return &ToolRunner{
		baseModel:    baseModel,
		boundModel:   baseModel,
		toolProvider: toolProvider,
		invokable:    make(map[string]einoTool.InvokableTool),
		maxSteps:     maxSteps,
		onResult:     onResult,
		log:          log,
	}
}

func (r *ToolRunner) bindTools(ctx context.Context, tools []einoTool.BaseTool) error {
	infos := make([]*schema.ToolInfo, 0, len(tools))
	invokable := make(map[string]einoTool.InvokableTool, len(tools))
	for _, t := range tools {
		if t == nil {
			continue
		}
		info, err := t.Info(ctx)
		if err != nil {
			return fmt.Errorf("get tool info failed: %w", err)
		}
		if info == nil || strings.TrimSpace(info.Name) == "" {
			continue
		}
		inv, ok := t.(einoTool.InvokableTool)
		if !ok {
			continue
		}
		infos = append(infos, info)
		invokable[info.Name] = inv
	}

	bound := r.baseModel
	if len(infos) > 0 {
		var err error
		bound, err = r.baseModel.WithTools(infos)
		if err != nil {
			return fmt.Errorf("bind tools to chat model failed: %w", err)
		}
	}

	r.mu.Lock()
	r.boundModel = bound
	r.invokable = invokable
	r.mu.Unlock()
	return nil
}

func (r *ToolRunner) ensureTools(ctx context.Context) (einoModel.ToolCallingChatModel, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	has := len(r.invokable) > 0
	bm := r.boundModel
	r.mu.RUnlock()
	if has {
		return bm, true
	}
	if r.toolProvider != nil {
		if tools := r.toolProvider(); len(tools) > 0 {
			if err := r.bindTools(ctx, tools); err == nil {
				r.mu.RLock()
				bm = r.boundModel
				has = len(r.invokable) > 0
				r.mu.RUnlock()
				return bm, has
			}
		}
	}
	return r.baseModel, false
}

// HasTools 返回是否已挂载（或可懒发现）可用工具。
func (r *ToolRunner) HasTools() bool {
	if r == nil {
		return false
	}
	_, has := r.ensureTools(context.Background())
	return has
}

// Run 同步执行多步工具调用循环，直到模型输出最终文本回复或达到最大步数。
func (r *ToolRunner) Run(ctx context.Context, msgs []*schema.Message) (*schema.Message, error) {
	if r == nil || r.baseModel == nil {
		return nil, fmt.Errorf("tool runner is not initialized")
	}
	boundModel, hasTools := r.ensureTools(ctx)
	if !hasTools {
		return r.baseModel.Generate(ctx, msgs)
	}

	history := append([]*schema.Message(nil), msgs...)
	for step := 0; step < r.maxSteps; step++ {
		resp, err := boundModel.Generate(ctx, history)
		if err != nil {
			return nil, err
		}
		if len(resp.ToolCalls) == 0 {
			return resp, nil
		}

		history = append(history, resp)
		toolMsgs := r.executeToolCalls(ctx, resp.ToolCalls)
		history = append(history, toolMsgs...)
	}

	// 达到最大工具步数后，使用不绑定工具的 baseModel 强制收敛输出最终回答
	return r.baseModel.Generate(ctx, history)
}

// Stream 以流式方式执行：
// - 若首轮模型不触发工具调用，所有文本 chunk 实时透传给下游；
// - 若触发工具调用，先执行对应 MCP/本地工具并将 ToolMessage 回传，再流式输出最终回复。
func (r *ToolRunner) Stream(ctx context.Context, msgs []*schema.Message) (*schema.StreamReader[*schema.Message], error) {
	if r == nil || r.baseModel == nil {
		return nil, fmt.Errorf("tool runner is not initialized")
	}
	boundModel, hasTools := r.ensureTools(ctx)
	if !hasTools {
		return r.baseModel.Stream(ctx, msgs)
	}

	sr, sw := schema.Pipe[*schema.Message](16)
	history := append([]*schema.Message(nil), msgs...)

	go func() {
		defer sw.Close()

		for step := 0; step < r.maxSteps; step++ {
			stream, err := boundModel.Stream(ctx, history)
			if err != nil {
				sw.Send(nil, err)
				return
			}

			var (
				roundChunks []*schema.Message
				sawToolCall bool
				streamErr   error
			)

			for {
				chunk, recvErr := stream.Recv()
				if errors.Is(recvErr, io.EOF) {
					break
				}
				if recvErr != nil {
					streamErr = recvErr
					break
				}
				if chunk == nil {
					continue
				}
				roundChunks = append(roundChunks, chunk)
				if len(chunk.ToolCalls) > 0 {
					sawToolCall = true
				}
				// 未进入工具调用分支时，正文文本实时透传（不透传思考流）
				if !sawToolCall && chunk.Content != "" {
					if closed := sw.Send(&schema.Message{
						Role:    schema.Assistant,
						Content: chunk.Content,
					}, nil); closed {
						stream.Close()
						return
					}
				}
			}
			stream.Close()

			if streamErr != nil {
				sw.Send(nil, streamErr)
				return
			}

			var merged *schema.Message
			if len(roundChunks) > 0 {
				merged, err = schema.ConcatMessages(roundChunks)
				if err != nil {
					// 降级：手动拼装
					merged = fallbackConcatChunks(roundChunks)
				}
			}

			if merged != nil && len(merged.ToolCalls) > 0 {
				history = append(history, merged)
				toolMsgs := r.executeToolCalls(ctx, merged.ToolCalls)
				history = append(history, toolMsgs...)
				continue
			}

			// 最终轮：透传汇总后的 ResponseMeta（TokenUsage / FinishReason）后结束流
			if merged != nil && merged.ResponseMeta != nil {
				sw.Send(&schema.Message{
					Role:         schema.Assistant,
					ResponseMeta: merged.ResponseMeta,
				}, nil)
			}
			return
		}

		// 达到最大工具轮次，切换 baseModel 流式输出最终总结
		finalStream, err := r.baseModel.Stream(ctx, history)
		if err != nil {
			sw.Send(nil, err)
			return
		}
		defer finalStream.Close()
		for {
			chunk, recvErr := finalStream.Recv()
			if errors.Is(recvErr, io.EOF) {
				return
			}
			if recvErr != nil {
				sw.Send(nil, recvErr)
				return
			}
			if chunk == nil {
				continue
			}
			if closed := sw.Send(chunk, nil); closed {
				return
			}
		}
	}()

	return sr, nil
}

func (r *ToolRunner) executeToolCalls(ctx context.Context, calls []schema.ToolCall) []*schema.Message {
	log := logger.WithContextBase(r.log, ctx)
	results := make([]*schema.Message, 0, len(calls))

	for _, tc := range calls {
		toolName := strings.TrimSpace(tc.Function.Name)
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}

		start := time.Now()
		r.mu.RLock()
		inv, ok := r.invokable[toolName]
		r.mu.RUnlock()
		if !ok {
			errText := fmt.Sprintf(`{"error":"tool %q is not registered"}`, toolName)
			log.Warn("agent requested unknown tool", zap.String("tool", toolName))
			results = append(results, schema.ToolMessage(errText, tc.ID, schema.WithToolName(toolName)))
			continue
		}

		rawOut, err := inv.InvokableRun(ctx, args)
		latency := time.Since(start)
		if err != nil {
			log.Warn("agent tool execution failed",
				zap.String("tool", toolName),
				zap.Duration("latency", latency),
				zap.Error(err),
			)
			errText := fmt.Sprintf(`{"error":%q}`, err.Error())
			results = append(results, schema.ToolMessage(errText, tc.ID, schema.WithToolName(toolName)))
			continue
		}

		cleanOut := aiTool.ExtractTextPayload(rawOut)
		log.Info("agent tool executed",
			zap.String("tool", toolName),
			zap.Duration("latency", latency),
			zap.Int("result_bytes", len(cleanOut)),
		)

		if r.onResult != nil {
			r.onResult(toolName, cleanOut)
		}

		results = append(results, schema.ToolMessage(cleanOut, tc.ID, schema.WithToolName(toolName)))
	}
	return results
}

func fallbackConcatChunks(chunks []*schema.Message) *schema.Message {
	out := &schema.Message{Role: schema.Assistant}
	var sb strings.Builder
	for _, ch := range chunks {
		if ch == nil {
			continue
		}
		sb.WriteString(ch.Content)
		if len(ch.ToolCalls) > 0 {
			out.ToolCalls = append(out.ToolCalls, ch.ToolCalls...)
		}
		if ch.ResponseMeta != nil {
			out.ResponseMeta = ch.ResponseMeta
		}
	}
	out.Content = sb.String()
	return out
}
