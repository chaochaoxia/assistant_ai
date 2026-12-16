package llm

import (
	"context"
	"fmt"
	"strings"

	"assistant_ai/internal/config"
	einoOpenAI "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
)

// Option 用于定制 ChatModel 构建行为。
type Option func(*buildOptions)

type buildOptions struct {
	jsonObjectFormat bool
}

// WithJSONObjectFormat 开启 OpenAI 兼容接口的 response_format=json_object 约束。
func WithJSONObjectFormat() Option {
	return func(o *buildOptions) {
		o.jsonObjectFormat = true
	}
}

// NewChatModel 根据配置初始化 Eino ToolCallingChatModel。
// 当前基于 OpenAI 兼容协议接入（支持阿里云 Qwen compatible-mode、OpenAI、DeepSeek 等），
// 后续如需接入 Claude / Gemini / Ark 原生 SDK，可在此按 cfg.Provider 分支扩展而不影响业务层。
func NewChatModel(ctx context.Context, cfg config.LLMConfig, opts ...Option) (model.ToolCallingChatModel, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("llm api_key is required")
	}
	if strings.TrimSpace(cfg.BaseURL) == "" {
		return nil, fmt.Errorf("llm base_url is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, fmt.Errorf("llm model is required")
	}

	var opt buildOptions
	for _, fn := range opts {
		if fn != nil {
			fn(&opt)
		}
	}

	provider := config.NormalizeProviderName(cfg.Provider)
	switch provider {
	case "", "qwen", "openai", "deepseek", "openai-compatible":
		modelCfg := &einoOpenAI.ChatModelConfig{
			APIKey:  cfg.APIKey,
			BaseURL: cfg.BaseURL,
			Model:   cfg.Model,
			Timeout: cfg.Timeout,
		}
		if cfg.Temperature > 0 {
			temp := cfg.Temperature
			modelCfg.Temperature = &temp
		}
		if cfg.MaxTokens > 0 {
			maxTokens := cfg.MaxTokens
			// DeepSeek deepseek-chat 单次最大输出上限为 8192
			if provider == "deepseek" && maxTokens > 8192 {
				maxTokens = 8192
			}
			modelCfg.MaxTokens = &maxTokens
		}
		if opt.jsonObjectFormat {
			modelCfg.ResponseFormat = &einoOpenAI.ChatCompletionResponseFormat{
				Type: einoOpenAI.ChatCompletionResponseFormatTypeJSONObject,
			}
		}
		// 厂商专属思考模式开关：
		// - 阿里云 Qwen 使用 enable_thinking: true/false
		// - DeepSeek（如 deepseek-flash）使用 thinking: {"type": "disabled"|"enabled"}
		if cfg.EnableThinking != nil {
			if supportsQwenEnableThinking(provider, cfg.BaseURL) {
				modelCfg.ExtraFields = map[string]any{
					"enable_thinking": *cfg.EnableThinking,
				}
			} else if provider == "deepseek" {
				thinkType := "disabled"
				if *cfg.EnableThinking {
					thinkType = "enabled"
				}
				modelCfg.ExtraFields = map[string]any{
					"thinking": map[string]any{"type": thinkType},
				}
			}
		}

		cm, err := einoOpenAI.NewChatModel(ctx, modelCfg)
		if err != nil {
			return nil, fmt.Errorf("create eino openai chat model failed: %w", err)
		}
		return cm, nil
	default:
		return nil, fmt.Errorf("unsupported llm provider %q", cfg.Provider)
	}
}

func supportsQwenEnableThinking(provider, baseURL string) bool {
	if provider == "qwen" {
		return true
	}
	lb := strings.ToLower(baseURL)
	return strings.Contains(lb, "aliyuncs.com") || strings.Contains(lb, "dashscope")
}
