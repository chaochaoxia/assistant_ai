package rewriter

import (
	"context"
	"strings"
	"time"

	"assistant_ai/internal/ai/callback"
	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/pkg/logger"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	einoModel "github.com/cloudwego/eino/components/model"
	"go.uber.org/zap"
)

// QueryOptimizer 前置拦截器 2：L1 领域词典确定性归一化 + L2 轻量 LLM 纠错/语义改写/槽位抽取。
// L2 发生超时或解析失败时自动降级回退至 L1 归一化结果，确保不阻塞主业务链路。
type QueryOptimizer struct {
	dict      *guard.Dictionary
	fastModel einoModel.BaseChatModel
	prompts   *prompt.Registry
	cbHandler callbacks.Handler
	log       *zap.Logger
	enableLLM bool
	timeout   time.Duration
}

// NewQueryOptimizer 创建输入词优化与参数归一化拦截器。
func NewQueryOptimizer(
	dict *guard.Dictionary,
	fastModel einoModel.BaseChatModel,
	prompts *prompt.Registry,
	log *zap.Logger,
	enableLLM bool,
	timeout time.Duration,
) *QueryOptimizer {
	if log == nil {
		log = zap.L()
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &QueryOptimizer{
		dict:      dict,
		fastModel: fastModel,
		prompts:   prompts,
		cbHandler: callback.NewZapHandler(log),
		log:       log,
		enableLLM: enableLLM,
		timeout:   timeout,
	}
}

// OptimizeChampionGuide 优化单英雄攻略输入参数（英雄名归一化、乐队标准化、敌方阵容表述规整）。
func (o *QueryOptimizer) OptimizeChampionGuide(ctx context.Context, in prompt.ChampionGuideInput, contextHint string) prompt.ChampionGuideInput {
	if o == nil {
		return in
	}

	// L1: 本地确定性词典归一化（0ms）
	res := in
	res.Champion = o.dict.NormalizeChampion(res.Champion)
	res.Band = o.dict.NormalizeBand(res.Band)
	res.EnemyComp = strings.TrimSpace(res.EnemyComp)

	// L2: 轻量 LLM 纠错与阵容表述优化
	out := o.runLLMOptimize(ctx, prompt.QueryOptimizerInput{
		Scene:       "champion_guide",
		Champion:    res.Champion,
		Band:        res.Band,
		EnemyComp:   res.EnemyComp,
		ContextHint: contextHint,
	})
	if out == nil {
		return res
	}

	if v := strings.TrimSpace(out.Champion); v != "" {
		res.Champion = o.dict.NormalizeChampion(v)
	}
	if v := strings.TrimSpace(out.Band); v != "" {
		res.Band = o.dict.NormalizeBand(v)
	}
	if v := strings.TrimSpace(out.EnemyComp); v != "" {
		res.EnemyComp = v
	}
	return res
}

// OptimizeAugmentPick 优化局内海克斯三选一输入（位阶/英雄/装备简称归一化 + 候选海克斯错别字纠错）。
func (o *QueryOptimizer) OptimizeAugmentPick(ctx context.Context, in prompt.AugmentPickInput, contextHint string) prompt.AugmentPickInput {
	if o == nil {
		return in
	}

	// L1: 本地确定性词典归一化（0ms）
	res := in
	res.Champion = o.dict.NormalizeChampion(res.Champion)
	res.Tier = o.dict.NormalizeTier(res.Tier)
	res.Band = o.dict.NormalizeBand(res.Band)
	res.EnemyComp = strings.TrimSpace(res.EnemyComp)
	res.Options = trimSlice(res.Options)
	res.CurrentAugments = trimSlice(res.CurrentAugments)
	res.CurrentItems = o.normalizeItems(res.CurrentItems)

	// L2: 轻量 LLM 错别字纠错（如“装甲冲级”->“装甲冲击”、“老练居神”->“老练狙神”）
	out := o.runLLMOptimize(ctx, prompt.QueryOptimizerInput{
		Scene:           "augment_pick",
		Champion:        res.Champion,
		Tier:            res.Tier,
		Options:         res.Options,
		CurrentAugments: res.CurrentAugments,
		CurrentItems:    res.CurrentItems,
		Band:            res.Band,
		EnemyComp:       res.EnemyComp,
		ContextHint:     contextHint,
	})
	if out == nil {
		return res
	}

	if v := strings.TrimSpace(out.Champion); v != "" {
		res.Champion = o.dict.NormalizeChampion(v)
	}
	if v := strings.TrimSpace(out.Tier); v != "" {
		res.Tier = o.dict.NormalizeTier(v)
	}
	if v := strings.TrimSpace(out.Band); v != "" {
		res.Band = o.dict.NormalizeBand(v)
	}
	if v := strings.TrimSpace(out.EnemyComp); v != "" {
		res.EnemyComp = v
	}
	// 严格保护候选项数量不变，避免模型增删选项
	if cleanedOpts := trimSlice(out.Options); len(cleanedOpts) == len(res.Options) {
		res.Options = cleanedOpts
	}
	if cleanedAugs := trimSlice(out.CurrentAugments); len(cleanedAugs) > 0 && len(res.CurrentAugments) > 0 {
		res.CurrentAugments = cleanedAugs
	}
	if cleanedItems := o.normalizeItems(out.CurrentItems); len(cleanedItems) > 0 && len(res.CurrentItems) > 0 {
		res.CurrentItems = cleanedItems
	}
	return res
}

// OptimizeChat 优化多轮自由对话输入（隐式槽位抽取 + 结合历史指代消解改写查询）。
func (o *QueryOptimizer) OptimizeChat(ctx context.Context, in prompt.AramChatInput, contextHint string) prompt.AramChatInput {
	if o == nil {
		return in
	}

	// L1: 词典槽位抽取与归一化
	res := in
	res.Message = strings.TrimSpace(res.Message)
	if res.Champion == "" {
		res.Champion = o.dict.ExtractChampionFromText(res.Message)
	} else {
		res.Champion = o.dict.NormalizeChampion(res.Champion)
	}
	if res.Band == "" {
		res.Band = o.dict.ExtractBandFromText(res.Message)
	} else {
		res.Band = o.dict.NormalizeBand(res.Band)
	}
	res.EnemyComp = strings.TrimSpace(res.EnemyComp)

	// L2: 轻量 LLM 改写与隐式槽位补全
	out := o.runLLMOptimize(ctx, prompt.QueryOptimizerInput{
		Scene:       "chat",
		RawQuery:    res.Message,
		Champion:    res.Champion,
		Band:        res.Band,
		EnemyComp:   res.EnemyComp,
		ContextHint: contextHint,
	})
	if out == nil {
		return res
	}

	if v := strings.TrimSpace(out.OptimizedQuery); v != "" {
		res.Message = v
	}
	if v := strings.TrimSpace(out.Champion); v != "" {
		res.Champion = o.dict.NormalizeChampion(v)
	}
	if v := strings.TrimSpace(out.Band); v != "" {
		res.Band = o.dict.NormalizeBand(v)
	}
	if v := strings.TrimSpace(out.EnemyComp); v != "" {
		res.EnemyComp = v
	}
	return res
}

func (o *QueryOptimizer) runLLMOptimize(ctx context.Context, in prompt.QueryOptimizerInput) *prompt.QueryOptimizerOutput {
	if !o.enableLLM || o.fastModel == nil || o.prompts == nil {
		return nil
	}

	log := logger.WithContextBase(o.log, ctx)
	optCtx, cancel := context.WithTimeout(ctx, o.timeout)
	defer cancel()

	msgs, err := o.prompts.FormatQueryOptimizer(optCtx, in)
	if err != nil {
		log.Warn("format query_optimizer prompt failed; falling back to L1 normalization", zap.Error(err))
		return nil
	}

	callCtx := o.withModelCallbacks(optCtx)
	resp, err := o.fastModel.Generate(callCtx, msgs)
	if err != nil {
		log.Warn("llm query optimizer failed; falling back to L1 normalization", zap.Error(err))
		return nil
	}

	out, err := prompt.ParseJSON[prompt.QueryOptimizerOutput](resp.Content)
	if err != nil {
		log.Warn("parse query_optimizer json failed; falling back to L1 normalization", zap.Error(err))
		return nil
	}

	log.Debug("query optimized",
		zap.String("scene", in.Scene),
		zap.String("champion", out.Champion),
		zap.String("band", out.Band),
	)
	return out
}

func (o *QueryOptimizer) normalizeItems(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		if norm := o.dict.NormalizeItem(it); norm != "" {
			out = append(out, norm)
		}
	}
	return out
}

func (o *QueryOptimizer) withModelCallbacks(ctx context.Context) context.Context {
	modelType := "ChatModel"
	if typer, ok := o.fastModel.(components.Typer); ok && typer.GetType() != "" {
		modelType = typer.GetType()
	}
	return callbacks.InitCallbacks(ctx, &callbacks.RunInfo{
		Name:      prompt.TemplateIDQueryOptimizer,
		Type:      modelType,
		Component: components.ComponentOfChatModel,
	}, o.cbHandler)
}

func trimSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
