package callback

import (
	"context"
	"errors"
	"io"
	"time"

	"assistant_ai/internal/pkg/logger"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

type startTimeCtxKey struct{}

// NewZapHandler 创建面向 Eino 的全局/单次 Callback Handler，统一记录组件耗时、模型名、Token 用量与错误到 Zap。
func NewZapHandler(base *zap.Logger) callbacks.Handler {
	return callbacks.NewHandlerBuilder().
		OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
			ctx = context.WithValue(ctx, startTimeCtxKey{}, time.Now())
			log := logger.WithContextBase(base, ctx)

			fields := runInfoFields(info)
			if mi := model.ConvCallbackInput(input); mi != nil {
				fields = append(fields, zap.Int("message_count", len(mi.Messages)))
				if mi.Config != nil && mi.Config.Model != "" {
					fields = append(fields, zap.String("model", mi.Config.Model))
				}
			}

			log.Debug("eino component start", fields...)
			return ctx
		}).
		OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
			log := logger.WithContextBase(base, ctx)
			fields := append(runInfoFields(info), elapsedField(ctx))

			if mo := model.ConvCallbackOutput(output); mo != nil {
				fields = append(fields, modelOutputFields(mo)...)
			}

			log.Info("eino component end", fields...)
			return ctx
		}).
		OnEndWithStreamOutputFn(func(ctx context.Context, info *callbacks.RunInfo, output *schema.StreamReader[callbacks.CallbackOutput]) context.Context {
			if output == nil {
				return ctx
			}
			// 必须在独立 goroutine 中消费并关闭私有流副本，避免阻塞主流或发生泄露
			go func(streamCtx context.Context, runInfo *callbacks.RunInfo, sr *schema.StreamReader[callbacks.CallbackOutput]) {
				defer sr.Close()

				var (
					chunks    int
					lastModel string
					usage     *model.TokenUsage
					recvErr   error
				)

				for {
					chunk, err := sr.Recv()
					if errors.Is(err, io.EOF) {
						break
					}
					if err != nil {
						recvErr = err
						break
					}
					chunks++
					if mo := model.ConvCallbackOutput(chunk); mo != nil {
						if mo.Config != nil && mo.Config.Model != "" {
							lastModel = mo.Config.Model
						}
						if mo.TokenUsage != nil {
							usage = mo.TokenUsage
						} else if mo.Message != nil && mo.Message.ResponseMeta != nil && mo.Message.ResponseMeta.Usage != nil {
							u := mo.Message.ResponseMeta.Usage
							usage = &model.TokenUsage{
								PromptTokens:     u.PromptTokens,
								CompletionTokens: u.CompletionTokens,
								TotalTokens:      u.TotalTokens,
							}
						}
					}
				}

				log := logger.WithContextBase(base, streamCtx)
				fields := append(runInfoFields(runInfo),
					elapsedField(streamCtx),
					zap.Int("stream_chunks", chunks),
				)
				if lastModel != "" {
					fields = append(fields, zap.String("model", lastModel))
				}
				if usage != nil {
					fields = append(fields,
						zap.Int("prompt_tokens", usage.PromptTokens),
						zap.Int("completion_tokens", usage.CompletionTokens),
						zap.Int("total_tokens", usage.TotalTokens),
					)
				}
				if recvErr != nil {
					fields = append(fields, zap.Error(recvErr))
					log.Error("eino component stream error", fields...)
					return
				}
				log.Info("eino component stream end", fields...)
			}(ctx, info, output)

			return ctx
		}).
		OnErrorFn(func(ctx context.Context, info *callbacks.RunInfo, err error) context.Context {
			log := logger.WithContextBase(base, ctx)
			fields := append(runInfoFields(info),
				elapsedField(ctx),
				zap.Error(err),
			)
			log.Error("eino component error", fields...)
			return ctx
		}).
		Build()
}

func runInfoFields(info *callbacks.RunInfo) []zap.Field {
	if info == nil {
		return nil
	}
	return []zap.Field{
		zap.String("component", string(info.Component)),
		zap.String("type", info.Type),
		zap.String("name", info.Name),
	}
}

func elapsedField(ctx context.Context) zap.Field {
	if startedAt, ok := ctx.Value(startTimeCtxKey{}).(time.Time); ok {
		return zap.Duration("elapsed", time.Since(startedAt))
	}
	return zap.Duration("elapsed", 0)
}

func modelOutputFields(mo *model.CallbackOutput) []zap.Field {
	var fields []zap.Field
	if mo.Config != nil && mo.Config.Model != "" {
		fields = append(fields, zap.String("model", mo.Config.Model))
	}

	usage := mo.TokenUsage
	if usage == nil && mo.Message != nil && mo.Message.ResponseMeta != nil && mo.Message.ResponseMeta.Usage != nil {
		u := mo.Message.ResponseMeta.Usage
		usage = &model.TokenUsage{
			PromptTokens:     u.PromptTokens,
			CompletionTokens: u.CompletionTokens,
			TotalTokens:      u.TotalTokens,
		}
	}
	if usage != nil {
		fields = append(fields,
			zap.Int("prompt_tokens", usage.PromptTokens),
			zap.Int("completion_tokens", usage.CompletionTokens),
			zap.Int("total_tokens", usage.TotalTokens),
		)
	}
	return fields
}
