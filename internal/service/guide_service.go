package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"assistant_ai/internal/ai/callback"
	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/memory"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/ai/rewriter"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

// GuideOption 用于配置 GuideService 的可选能力（如会话记录持久化）。
type GuideOption func(*GuideService)

// WithGuidePersistence 启用可选 conversation_id 历史落库与上下文延续。
func WithGuidePersistence(convRepo repo.ConversationRepository, modelName string, maxMessages int) GuideOption {
	return func(s *GuideService) {
		s.convRepo = convRepo
		s.modelName = modelName
		if maxMessages > 0 {
			s.maxMessages = maxMessages
		}
	}
}

// WithGuidePipeline 挂载前置安全/领域拦截器与输入词优化器。
func WithGuidePipeline(inputGuard *guard.InputGuard, optimizer *rewriter.QueryOptimizer) GuideOption {
	return func(s *GuideService) {
		s.guard = inputGuard
		s.optimizer = optimizer
	}
}

// WithGuideMultimodal 挂载多模态视觉模型（JSON模式）与文件服务，支持海克斯三选一截图识别。
func WithGuideMultimodal(visionModel einoModel.BaseChatModel, files *FileService) GuideOption {
	return func(s *GuideService) {
		s.visionModel = visionModel
		s.files = files
	}
}

// WithGuideRAG 挂载 RAG 检索器，自动检索知识库并注入 reference_data。
func WithGuideRAG(retriever *rag.Retriever) GuideOption {
	return func(s *GuideService) {
		s.rag = retriever
	}
}

// WithGuideDynamicSync 挂载动态版本知识同步器（首次查某英雄自动调 MCP 获取实时攻略并异步反哺 RAG，同版本二次查询零 MCP 耗时）。
func WithGuideDynamicSync(syncer *rag.DynamicSyncer) GuideOption {
	return func(s *GuideService) {
		s.syncer = syncer
	}
}

// GuideService 负责串联前置拦截器、动态 MCP 反哺、RAG 检索、Eino Prompt 模板与 ChatModel，对外提供攻略与海克斯决策能力。
type GuideService struct {
	chatModel   einoModel.BaseChatModel
	visionModel einoModel.BaseChatModel
	files       *FileService
	rag         *rag.Retriever
	syncer      *rag.DynamicSyncer
	prompts     *prompt.Registry
	cbHandler   callbacks.Handler
	log         *zap.Logger
	convRepo    repo.ConversationRepository
	guard       *guard.InputGuard
	optimizer   *rewriter.QueryOptimizer
	modelName   string
	maxMessages int
}

// NewGuideService 创建攻略业务服务。
func NewGuideService(chatModel einoModel.BaseChatModel, prompts *prompt.Registry, log *zap.Logger, opts ...GuideOption) *GuideService {
	if log == nil {
		log = zap.L()
	}
	svc := &GuideService{
		chatModel:   chatModel,
		prompts:     prompts,
		cbHandler:   callback.NewZapHandler(log),
		log:         log,
		maxMessages: 20,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// StreamGuideSession 封装攻略流式输出、可选自动重试兜底与会话落库回调。
type StreamGuideSession struct {
	Stream *schema.StreamReader[*schema.Message]
	Retry  func(ctx context.Context) (any, *schema.TokenUsage, error)
	Save   func(ctx context.Context, parsed any, usage *schema.TokenUsage) error
}

// GenerateChampionGuide 同步生成单英雄结构化 JSON 攻略；若指定 conversationID 则自动记录到该用户会话。
func (s *GuideService) GenerateChampionGuide(
	ctx context.Context,
	userID, conversationID string,
	input prompt.ChampionGuideInput,
) (*prompt.ChampionGuideOutput, error) {
	conv, err := s.prepareGuideConversation(ctx, userID, conversationID, &input.History)
	if err != nil {
		return nil, err
	}

	contextHint := buildConversationHint(conv, input.History)
	if err := s.guard.Check(ctx, guard.CheckRequest{
		Scene:       model.SceneChampionGuide,
		Texts:       []string{input.Champion, input.Band, input.EnemyComp},
		ContextHint: contextHint,
	}); err != nil {
		return nil, err
	}
	input = s.optimizer.OptimizeChampionGuide(ctx, input, contextHint)
	if strings.TrimSpace(input.ReferenceData) == "" {
		input.ReferenceData = s.buildChampionReferenceData(ctx, userID, input)
	}

	msgs, err := s.prompts.FormatChampionGuide(ctx, input)
	if err != nil {
		return nil, err
	}

	callCtx := s.withModelCallbacks(ctx, s.chatModel, prompt.TemplateIDChampionGuide)
	resp, err := s.chatModel.Generate(callCtx, msgs)
	if err != nil {
		return nil, fmt.Errorf("generate champion guide failed: %w", err)
	}

	parsed, err := prompt.ParseJSON[prompt.ChampionGuideOutput](resp.Content)
	if err != nil {
		logger.WithContextBase(s.log, ctx).Warn("failed to parse champion guide json",
			zap.Error(err),
			zap.String("raw_preview", previewText(resp.Content, 300)),
		)
		return nil, err
	}

	if conv != nil {
		var usage *schema.TokenUsage
		if resp.ResponseMeta != nil {
			usage = resp.ResponseMeta.Usage
		}
		s.saveGuideExchange(ctx, conv, formatChampionGuideUserSummary(input), input.Champion, nil, parsed, usage)
	}
	return parsed, nil
}

// StreamChampionGuide 以 Eino StreamReader 流式生成单英雄攻略；若指定 conversationID 则在流结束后落库。
func (s *GuideService) StreamChampionGuide(
	ctx context.Context,
	userID, conversationID string,
	input prompt.ChampionGuideInput,
) (*StreamGuideSession, error) {
	conv, err := s.prepareGuideConversation(ctx, userID, conversationID, &input.History)
	if err != nil {
		return nil, err
	}

	contextHint := buildConversationHint(conv, input.History)
	if err := s.guard.Check(ctx, guard.CheckRequest{
		Scene:       model.SceneChampionGuide,
		Texts:       []string{input.Champion, input.Band, input.EnemyComp},
		ContextHint: contextHint,
	}); err != nil {
		return nil, err
	}
	input = s.optimizer.OptimizeChampionGuide(ctx, input, contextHint)
	if strings.TrimSpace(input.ReferenceData) == "" {
		input.ReferenceData = s.buildChampionReferenceData(ctx, userID, input)
	}

	msgs, err := s.prompts.FormatChampionGuide(ctx, input)
	if err != nil {
		return nil, err
	}

	callCtx := s.withModelCallbacks(ctx, s.chatModel, prompt.TemplateIDChampionGuide)
	sr, err := s.chatModel.Stream(callCtx, msgs)
	if err != nil {
		return nil, fmt.Errorf("stream champion guide failed: %w", err)
	}

	var saveFn func(ctx context.Context, parsed any, usage *schema.TokenUsage) error
	if conv != nil {
		userSummary := formatChampionGuideUserSummary(input)
		saveFn = func(saveCtx context.Context, parsed any, usage *schema.TokenUsage) error {
			return s.saveGuideExchange(saveCtx, conv, userSummary, input.Champion, nil, parsed, usage)
		}
	}
	retryFn := func(retryCtx context.Context) (any, *schema.TokenUsage, error) {
		retryMsgs := append(append([]*schema.Message(nil), msgs...), schema.UserMessage(
			"请严格重新输出完整的单个合法 JSON 对象（必须包含 champion_name、tier、summary、priority_augments、augment_combos、builds、uncertain_notes），不要省略外层对象也不要输出 Markdown 围栏。",
		))
		rCtx := s.withModelCallbacks(retryCtx, s.chatModel, prompt.TemplateIDChampionGuide)
		resp, rErr := s.chatModel.Generate(rCtx, retryMsgs)
		if rErr != nil {
			return nil, nil, rErr
		}
		parsed, pErr := prompt.ParseJSON[prompt.ChampionGuideOutput](resp.Content)
		if pErr != nil {
			return nil, nil, pErr
		}
		var u *schema.TokenUsage
		if resp.ResponseMeta != nil {
			u = resp.ResponseMeta.Usage
		}
		return parsed, u, nil
	}
	return &StreamGuideSession{Stream: sr, Retry: retryFn, Save: saveFn}, nil
}

// PickAugment 同步生成局内海克斯三选一极速决策结构化 JSON；支持纯文本或局内截图（imageIDs），并可落库到指定会话。
func (s *GuideService) PickAugment(
	ctx context.Context,
	userID, conversationID string,
	input prompt.AugmentPickInput,
	imageIDs []string,
) (*prompt.AugmentPickOutput, error) {
	conv, loadedImages, msgs, finalInput, err := s.prepareAugmentPick(ctx, userID, conversationID, input, imageIDs)
	if err != nil {
		return nil, err
	}

	targetModel := s.selectGuideModel(len(loadedImages) > 0)
	callCtx := s.withModelCallbacks(ctx, targetModel, prompt.TemplateIDAugmentPick)
	resp, err := targetModel.Generate(callCtx, msgs)
	if err != nil {
		return nil, fmt.Errorf("generate augment pick failed: %w", err)
	}

	parsed, err := prompt.ParseJSON[prompt.AugmentPickOutput](resp.Content)
	if err != nil {
		logger.WithContextBase(s.log, ctx).Warn("failed to parse augment pick json",
			zap.Error(err),
			zap.String("raw_preview", previewText(resp.Content, 300)),
		)
		return nil, err
	}

	if conv != nil {
		var usage *schema.TokenUsage
		if resp.ResponseMeta != nil {
			usage = resp.ResponseMeta.Usage
		}
		champ := finalInput.Champion
		if champ == "" {
			champ = parsed.ChampionName
		}
		s.saveGuideExchange(ctx, conv, formatAugmentPickUserSummary(finalInput, len(loadedImages)), champ, loadedImages, parsed, usage)
	}
	return parsed, nil
}

// StreamPickAugment 以 Eino StreamReader 流式生成海克斯三选一决策；支持纯文本或局内截图（imageIDs）。
func (s *GuideService) StreamPickAugment(
	ctx context.Context,
	userID, conversationID string,
	input prompt.AugmentPickInput,
	imageIDs []string,
) (*StreamGuideSession, error) {
	conv, loadedImages, msgs, finalInput, err := s.prepareAugmentPick(ctx, userID, conversationID, input, imageIDs)
	if err != nil {
		return nil, err
	}

	targetModel := s.selectGuideModel(len(loadedImages) > 0)
	callCtx := s.withModelCallbacks(ctx, targetModel, prompt.TemplateIDAugmentPick)
	sr, err := targetModel.Stream(callCtx, msgs)
	if err != nil {
		return nil, fmt.Errorf("stream augment pick failed: %w", err)
	}

	var saveFn func(ctx context.Context, parsed any, usage *schema.TokenUsage) error
	if conv != nil {
		userSummary := formatAugmentPickUserSummary(finalInput, len(loadedImages))
		saveFn = func(saveCtx context.Context, parsed any, usage *schema.TokenUsage) error {
			champ := finalInput.Champion
			if pick, ok := parsed.(*prompt.AugmentPickOutput); ok && champ == "" {
				champ = pick.ChampionName
			}
			return s.saveGuideExchange(saveCtx, conv, userSummary, champ, loadedImages, parsed, usage)
		}
	}
	retryFn := func(retryCtx context.Context) (any, *schema.TokenUsage, error) {
		retryMsgs := append(append([]*schema.Message(nil), msgs...), schema.UserMessage(
			"请严格重新输出完整的单个合法 JSON 对象（必须包含 champion_name、tier、best_pick、ranking、one_line_verdict、should_reroll、options_analysis、next_items），不要输出 Markdown 围栏。",
		))
		rCtx := s.withModelCallbacks(retryCtx, targetModel, prompt.TemplateIDAugmentPick)
		resp, rErr := targetModel.Generate(rCtx, retryMsgs)
		if rErr != nil {
			return nil, nil, rErr
		}
		parsed, pErr := prompt.ParseJSON[prompt.AugmentPickOutput](resp.Content)
		if pErr != nil {
			return nil, nil, pErr
		}
		var u *schema.TokenUsage
		if resp.ResponseMeta != nil {
			u = resp.ResponseMeta.Usage
		}
		return parsed, u, nil
	}
	return &StreamGuideSession{Stream: sr, Retry: retryFn, Save: saveFn}, nil
}

func (s *GuideService) prepareAugmentPick(
	ctx context.Context,
	userID, conversationID string,
	input prompt.AugmentPickInput,
	imageIDs []string,
) (*model.Conversation, []LoadedImage, []*schema.Message, prompt.AugmentPickInput, error) {
	conv, err := s.prepareGuideConversation(ctx, userID, conversationID, &input.History)
	if err != nil {
		return nil, nil, nil, input, err
	}

	var loadedImages []LoadedImage
	if len(imageIDs) > 0 {
		if s.files == nil {
			return nil, nil, nil, input, ErrFileNotConfigured
		}
		loadedImages, err = s.files.LoadUserImages(ctx, userID, imageIDs)
		if err != nil {
			return nil, nil, nil, input, err
		}
		input.HasImages = true
	}

	contextHint := buildConversationHint(conv, input.History)
	if err := s.guard.Check(ctx, guard.CheckRequest{
		Scene:       model.SceneAugmentPick,
		Texts:       collectAugmentPickTexts(input),
		ContextHint: contextHint,
		HasImages:   input.HasImages,
	}); err != nil {
		return nil, nil, nil, input, err
	}

	// 若用户传了文本参数（英雄/位阶/候选海克斯等），照常做词典与纠错优化，并联动动态 MCP + 本地 RAG；纯截图无文字参数时跳过以降低延迟
	if strings.TrimSpace(input.Champion) != "" || len(input.Options) > 0 || strings.TrimSpace(input.Band) != "" {
		input = s.optimizer.OptimizeAugmentPick(ctx, input, contextHint)
		if strings.TrimSpace(input.ReferenceData) == "" {
			input.ReferenceData = s.buildAugmentPickReferenceData(ctx, userID, input)
		}
	}

	msgs, err := s.prompts.FormatAugmentPick(ctx, input)
	if err != nil {
		return nil, nil, nil, input, err
	}

	if len(loadedImages) > 0 {
		imgInputs := make([]prompt.ImageInput, 0, len(loadedImages))
		for _, li := range loadedImages {
			imgInputs = append(imgInputs, li.ImageInput)
		}
		msgs = prompt.AttachImages(msgs, imgInputs)
	}

	return conv, loadedImages, msgs, input, nil
}

func (s *GuideService) buildChampionReferenceData(ctx context.Context, userID string, input prompt.ChampionGuideInput) string {
	var parts []string
	// 1. Cache-Aside：若当前版本该英雄尚未沉淀到本地 RAG，优先经 MCP 拉取实时攻略并异步反哺知识库
	if s.syncer != nil {
		if liveRef, fromMCP := s.syncer.EnsureChampionKnowledge(ctx, input.Champion); fromMCP && strings.TrimSpace(liveRef) != "" {
			parts = append(parts, "[实时版本攻略数据（来自 arammayhem MCP）]\n"+liveRef)
		}
	}
	// 2. 检索本地 RAG（包含静态海克斯机制词条 + 同版本已沉淀的动态英雄攻略）
	if s.rag != nil {
		query := strings.TrimSpace(strings.Join([]string{"英雄攻略", input.Champion, input.Band, input.EnemyComp}, " "))
		if ragRef := s.rag.RetrieveContext(ctx, userID, query); strings.TrimSpace(ragRef) != "" {
			parts = append(parts, ragRef)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (s *GuideService) buildAugmentPickReferenceData(ctx context.Context, userID string, input prompt.AugmentPickInput) string {
	var parts []string
	// 1. 联动动态英雄攻略与候选/已有海克斯精选组合（Cache-Aside）
	if s.syncer != nil {
		if dynamicRef := s.syncer.BuildAugmentPickReference(ctx, input.Champion, input.Options, input.CurrentAugments); strings.TrimSpace(dynamicRef) != "" {
			parts = append(parts, dynamicRef)
		}
	}
	// 2. 检索本地混合 RAG（静态海克斯词条机制 + 4.0 禁选黑名单 + 同版本已沉淀英雄动态分块）
	if s.rag != nil {
		query := strings.TrimSpace(strings.Join(collectAugmentPickTexts(input), " "))
		if ragRef := s.rag.RetrieveContext(ctx, userID, query); strings.TrimSpace(ragRef) != "" {
			parts = append(parts, ragRef)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (s *GuideService) selectGuideModel(hasImages bool) einoModel.BaseChatModel {
	if hasImages && s.visionModel != nil {
		return s.visionModel
	}
	return s.chatModel
}

func (s *GuideService) prepareGuideConversation(
	ctx context.Context,
	userID, conversationID string,
	historyOut *[]*schema.Message,
) (*model.Conversation, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return nil, nil
	}
	if s.convRepo == nil {
		return nil, fmt.Errorf("conversation persistence is not configured")
	}

	conv, err := s.convRepo.GetConversation(ctx, userID, conversationID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrConversationNotFound
		}
		return nil, err
	}

	historyRows, err := s.convRepo.ListMessages(ctx, userID, conversationID, s.maxMessages)
	if err != nil {
		return nil, err
	}
	*historyOut = memory.BuildHistory(historyRows, s.maxMessages)
	return conv, nil
}

func (s *GuideService) saveGuideExchange(
	ctx context.Context,
	conv *model.Conversation,
	userSummary, champion string,
	images []LoadedImage,
	parsed any,
	usage *schema.TokenUsage,
) error {
	rawJSON, err := json.Marshal(parsed)
	if err != nil {
		return err
	}

	userMsg := &model.Message{
		ConversationID: conv.ID,
		UserID:         conv.UserID,
		Role:           model.RoleUser,
		Content:        userSummary,
		Attachments:    marshalAttachmentRefs(images),
	}
	if err := s.convRepo.CreateMessage(ctx, userMsg); err != nil {
		logger.WithContextBase(s.log, ctx).Error("save guide user message failed", zap.Error(err))
		return err
	}

	assistantMsg := &model.Message{
		ConversationID: conv.ID,
		UserID:         conv.UserID,
		Role:           model.RoleAssistant,
		Content:        string(rawJSON),
		StructuredData: rawJSON,
		Model:          s.modelName,
	}
	if usage != nil {
		assistantMsg.PromptTokens = usage.PromptTokens
		assistantMsg.CompletionTokens = usage.CompletionTokens
		assistantMsg.TotalTokens = usage.TotalTokens
	}
	if err := s.convRepo.CreateMessage(ctx, assistantMsg); err != nil {
		logger.WithContextBase(s.log, ctx).Error("save guide assistant message failed", zap.Error(err))
		return err
	}

	updates := map[string]any{}
	if conv.Champion == "" && strings.TrimSpace(champion) != "" {
		updates["champion"] = strings.TrimSpace(champion)
	}
	if conv.Title == "" || conv.Title == model.DefaultConversationTitle {
		updates["title"] = memory.AutoTitle(userSummary, 24)
	}
	if len(updates) > 0 {
		_ = s.convRepo.UpdateConversation(ctx, conv.UserID, conv.ID, updates)
	}
	return nil
}

func formatChampionGuideUserSummary(in prompt.ChampionGuideInput) string {
	var parts []string
	if in.Band != "" {
		parts = append(parts, "乐队："+in.Band)
	}
	if in.EnemyComp != "" {
		parts = append(parts, "敌方："+in.EnemyComp)
	}
	if len(parts) == 0 {
		return fmt.Sprintf("【英雄攻略】%s", in.Champion)
	}
	return fmt.Sprintf("【英雄攻略】%s（%s）", in.Champion, strings.Join(parts, "，"))
}

func formatAugmentPickUserSummary(in prompt.AugmentPickInput, imageCount int) string {
	if len(in.Options) == 0 && imageCount > 0 {
		if strings.TrimSpace(in.Champion) != "" {
			return fmt.Sprintf("【海克斯三选一截图】%s", in.Champion)
		}
		return "【海克斯三选一截图识别】"
	}
	return fmt.Sprintf("【海克斯三选一】%s｜%s｜%s", in.Champion, in.Tier, strings.Join(in.Options, " / "))
}

func (s *GuideService) withModelCallbacks(ctx context.Context, target einoModel.BaseChatModel, name string) context.Context {
	modelType := "ChatModel"
	if typer, ok := target.(components.Typer); ok && typer.GetType() != "" {
		modelType = typer.GetType()
	}
	return callbacks.InitCallbacks(ctx, &callbacks.RunInfo{
		Name:      name,
		Type:      modelType,
		Component: components.ComponentOfChatModel,
	}, s.cbHandler)
}

func previewText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

func collectAugmentPickTexts(in prompt.AugmentPickInput) []string {
	texts := []string{in.Champion, in.Tier, in.Band, in.EnemyComp}
	texts = append(texts, in.Options...)
	texts = append(texts, in.CurrentAugments...)
	texts = append(texts, in.CurrentItems...)
	return texts
}

func buildConversationHint(conv *model.Conversation, history []*schema.Message) string {
	var parts []string
	if conv != nil {
		if conv.Champion != "" {
			parts = append(parts, "当前英雄："+conv.Champion)
		}
		if conv.Title != "" && conv.Title != model.DefaultConversationTitle {
			parts = append(parts, "会话主题："+conv.Title)
		}
	}
	if len(history) > 0 {
		last := history[len(history)-1]
		if last != nil && strings.TrimSpace(last.Content) != "" {
			parts = append(parts, "上一条回复摘要："+previewText(last.Content, 120))
		}
	}
	return strings.Join(parts, "；")
}
