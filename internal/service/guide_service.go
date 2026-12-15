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

// GuideService 负责串联前置拦截器、Eino Prompt 模板与 ChatModel，对外提供攻略与海克斯决策能力。
type GuideService struct {
	chatModel   einoModel.BaseChatModel
	visionModel einoModel.BaseChatModel
	files       *FileService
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

// StreamGuideSession 封装攻略流式输出与可选的会话落库回调。
type StreamGuideSession struct {
	Stream *schema.StreamReader[*schema.Message]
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
	return &StreamGuideSession{Stream: sr, Save: saveFn}, nil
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
	return &StreamGuideSession{Stream: sr, Save: saveFn}, nil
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

	// 若用户传了文本参数（英雄/位阶/候选海克斯等），照常做词典与纠错优化；纯截图无文字参数时跳过以降低延迟
	if strings.TrimSpace(input.Champion) != "" || len(input.Options) > 0 || strings.TrimSpace(input.Band) != "" {
		input = s.optimizer.OptimizeAugmentPick(ctx, input, contextHint)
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
