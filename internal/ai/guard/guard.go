package guard

import (
	"context"
	"fmt"
	"strings"
	"time"

	"assistant_ai/internal/ai/callback"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/pkg/logger"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	einoModel "github.com/cloudwego/eino/components/model"
	"go.uber.org/zap"
)

const (
	CategoryProhibited      = "prohibited"
	CategoryPromptInjection = "prompt_injection"
	CategoryOffTopic        = "off_topic"
)

// BlockedError 表示请求被前置安全或领域相关性拦截器拒绝。
type BlockedError struct {
	Category    string
	Reason      string
	UserMessage string
}

func (e *BlockedError) Error() string {
	if e.UserMessage != "" {
		return e.UserMessage
	}
	return fmt.Sprintf("request blocked (%s): %s", e.Category, e.Reason)
}

// CheckRequest 封装待校验的用户输入与场景上下文。
type CheckRequest struct {
	Scene       string
	Texts       []string
	ContextHint string
	HasImages   bool // 是否附带图片（携图时允许文字极短或为空，由视觉模型自行判断图片是否与LOL相关）
}

// InputGuard 前置拦截器 1：DFA 违禁词过滤 -> LOL 领域词典快通 -> 轻量 LLM 相关性/安全兜底。
type InputGuard struct {
	blocked        *BlockedMatcher
	dict           *Dictionary
	fastModel      einoModel.BaseChatModel
	prompts        *prompt.Registry
	cbHandler      callbacks.Handler
	log            *zap.Logger
	enableLLMGuard bool
	timeout        time.Duration
}

// NewInputGuard 创建前置输入校验拦截器。
func NewInputGuard(
	blocked *BlockedMatcher,
	dict *Dictionary,
	fastModel einoModel.BaseChatModel,
	prompts *prompt.Registry,
	log *zap.Logger,
	enableLLMGuard bool,
	timeout time.Duration,
) *InputGuard {
	if log == nil {
		log = zap.L()
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &InputGuard{
		blocked:        blocked,
		dict:           dict,
		fastModel:      fastModel,
		prompts:        prompts,
		cbHandler:      callback.NewZapHandler(log),
		log:            log,
		enableLLMGuard: enableLLMGuard,
		timeout:        timeout,
	}
}

// Check 执行两级拦截校验；通过返回 nil，拦截返回 *BlockedError。
func (g *InputGuard) Check(ctx context.Context, req CheckRequest) error {
	if g == nil {
		return nil
	}

	combined := joinNonEmpty(req.Texts)
	if combined == "" {
		return nil
	}

	log := logger.WithContextBase(g.log, ctx)

	// L1-A: 本地 DFA 违禁词与 Prompt 注入极速拦截（<1ms）
	if matched, ok := g.blocked.Match(combined); ok {
		log.Warn("input blocked by local dfa rule",
			zap.String("scene", req.Scene),
			zap.String("matched_rule", matched),
		)
		return &BlockedError{
			Category:    CategoryProhibited,
			Reason:      "matched blocked term",
			UserMessage: "输入包含不合规或受限内容，请修改后重试。",
		}
	}

	// 若本次请求附带了游戏截图，通过违禁词检查后直接放行，避免把“选哪个？”这类短文案误判为无关问题
	if req.HasImages {
		log.Debug("input fast-passed due to attached images", zap.String("scene", req.Scene))
		return nil
	}

	// L1-B: 本地 LOL 领域白名单快通（<1ms，覆盖大多数正常请求）
	if term, ok := g.dict.ContainsLOLKeyword(combined); ok {
		log.Debug("input fast-passed lol domain whitelist",
			zap.String("scene", req.Scene),
			zap.String("matched_term", term),
		)
		return nil
	}

	// L2: 轻量 LLM 相关性与合规兜底判定（仅 L1 未命中白名单时触发）
	if !g.enableLLMGuard || g.fastModel == nil || g.prompts == nil {
		return nil
	}

	guardCtx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	msgs, err := g.prompts.FormatInputGuard(guardCtx, prompt.InputGuardInput{
		UserInput:   combined,
		Scene:       req.Scene,
		ContextHint: req.ContextHint,
	})
	if err != nil {
		log.Warn("format input_guard prompt failed; failing open", zap.Error(err))
		return nil
	}

	callCtx := g.withModelCallbacks(guardCtx)
	resp, err := g.fastModel.Generate(callCtx, msgs)
	if err != nil {
		log.Warn("llm input guard check failed; failing open", zap.Error(err))
		return nil
	}

	result, err := prompt.ParseJSON[prompt.InputGuardOutput](resp.Content)
	if err != nil {
		log.Warn("parse input_guard json failed; failing open", zap.Error(err))
		return nil
	}

	if !result.Allowed {
		cat := normalizeCategory(result.Category)
		log.Warn("input blocked by llm guard",
			zap.String("scene", req.Scene),
			zap.String("category", cat),
			zap.String("reason", result.Reason),
		)
		return &BlockedError{
			Category:    cat,
			Reason:      result.Reason,
			UserMessage: friendlyBlockedMessage(cat),
		}
	}

	return nil
}

func (g *InputGuard) withModelCallbacks(ctx context.Context) context.Context {
	modelType := "ChatModel"
	if typer, ok := g.fastModel.(components.Typer); ok && typer.GetType() != "" {
		modelType = typer.GetType()
	}
	return callbacks.InitCallbacks(ctx, &callbacks.RunInfo{
		Name:      prompt.TemplateIDInputGuard,
		Type:      modelType,
		Component: components.ComponentOfChatModel,
	}, g.cbHandler)
}

func joinNonEmpty(parts []string) string {
	var cleaned []string
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			cleaned = append(cleaned, t)
		}
	}
	return strings.Join(cleaned, " | ")
}

func normalizeCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case CategoryProhibited:
		return CategoryProhibited
	case CategoryPromptInjection:
		return CategoryPromptInjection
	default:
		return CategoryOffTopic
	}
}

func friendlyBlockedMessage(category string) string {
	switch category {
	case CategoryProhibited, CategoryPromptInjection:
		return "输入包含不合规或受限指令，请修改后重试。"
	default:
		return "我是《英雄联盟》海克斯大乱斗 4.0 专属攻略助手，暂时只能回答与 LOL 英雄、海克斯选择、出装及对局玩法相关的问题哦。"
	}
}
