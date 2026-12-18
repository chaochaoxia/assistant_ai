package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"assistant_ai/internal/ai/agent"
	"assistant_ai/internal/ai/callback"
	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/memory"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/ai/rewriter"
	"assistant_ai/internal/config"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	einoModel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.uber.org/zap"
)

var (
	ErrConversationNotFound = errors.New("conversation not found")
	ErrLLMNotConfigured     = errors.New("ai chat model is not configured")
	ErrFileNotConfigured    = errors.New("file upload service is not configured")
)

const (
	defaultMaxUserConversations  = 30
	defaultMaxGuestConversations = 3
)

// ConversationLimitError 表示当前用户或游客的实战会话数量已达上限。
type ConversationLimitError struct {
	IsGuest bool
	Limit   int
	Current int
}

func (e *ConversationLimitError) Error() string {
	if e.IsGuest {
		return fmt.Sprintf("游客最多支持创建 %d 个实战会话，请登录账号解锁至 %d 个会话，或删除旧会话后重试", e.Limit, defaultMaxUserConversations)
	}
	return fmt.Sprintf("实战会话数量已达上限（最多 %d 个），请先删除不需要的历史会话后再新建", e.Limit)
}

// ConversationMetadata 保存在 conversations.metadata JSONB 中的业务上下文。
type ConversationMetadata struct {
	Band      string `json:"band,omitempty"`
	EnemyComp string `json:"enemy_comp,omitempty"`
	GuestKey  string `json:"guest_key,omitempty"`
}

// CreateConversationInput 新建会话参数。
type CreateConversationInput struct {
	Title     string
	Scene     string
	Champion  string
	Band      string
	EnemyComp string
}

// ChatOption 用于配置 ChatService 的可选能力（前置拦截器、多模态视觉模型与文件服务）。
type ChatOption func(*ChatService)

// WithChatPipeline 挂载前置安全/领域拦截器与输入词优化器。
func WithChatPipeline(inputGuard *guard.InputGuard, optimizer *rewriter.QueryOptimizer) ChatOption {
	return func(s *ChatService) {
		s.guard = inputGuard
		s.optimizer = optimizer
	}
}

// WithChatMultimodal 挂载多模态视觉模型与图片文件服务。
func WithChatMultimodal(visionModel einoModel.BaseChatModel, files *FileService) ChatOption {
	return func(s *ChatService) {
		s.visionModel = visionModel
		s.files = files
	}
}

// WithChatRAG 挂载 RAG 检索器，自动为多轮对话注入知识库 reference_data。
func WithChatRAG(retriever *rag.Retriever) ChatOption {
	return func(s *ChatService) {
		s.rag = retriever
	}
}

// WithChatAgent 挂载支持 MCP 工具调用的 Eino ToolRunner（纯文本多轮对话时自主按需调用外部实时工具）。
func WithChatAgent(runner *agent.ToolRunner) ChatOption {
	return func(s *ChatService) {
		s.agent = runner
	}
}

// ChatModelEntry 表示多模型池中的一个可切换对话模型及其绑定的 MCP ToolRunner。
type ChatModelEntry struct {
	ID             string
	Provider       string
	ModelName      string
	SupportsVision bool
	ChatModel      einoModel.BaseChatModel
	Agent          *agent.ToolRunner
}

// WithChatModels 挂载可按前端单轮请求动态切换的多模型池（如 deepseek-flash 与 qwen4-max）及视觉模型名称。
func WithChatModels(entries []ChatModelEntry, visionModelName string) ChatOption {
	return func(s *ChatService) {
		if len(entries) > 0 {
			s.modelPool = make(map[string]ChatModelEntry, len(entries)*2)
			for _, e := range entries {
				if e.ChatModel == nil {
					continue
				}
				if idKey := strings.ToLower(strings.TrimSpace(e.ID)); idKey != "" {
					s.modelPool[idKey] = e
				}
				if modelKey := strings.ToLower(strings.TrimSpace(e.ModelName)); modelKey != "" {
					s.modelPool[modelKey] = e
				}
				if provKey := strings.ToLower(strings.TrimSpace(e.Provider)); provKey != "" {
					s.modelPool[provKey] = e
					if provKey == "deepseek" {
						s.modelPool["ds"] = e
					}
				}
			}
		}
		if strings.TrimSpace(visionModelName) != "" {
			s.visionModelName = strings.TrimSpace(visionModelName)
		}
	}
}

// WithChatConversationLimits 配置正式用户与未登录游客各自可创建的最大实战会话数（默认 30 / 3）。
func WithChatConversationLimits(userLimit, guestLimit int) ChatOption {
	return func(s *ChatService) {
		if userLimit > 0 {
			s.maxUserConvs = userLimit
		}
		if guestLimit > 0 {
			s.maxGuestConvs = guestLimit
		}
	}
}

// ChatService 负责多用户隔离的会话管理与多轮上下文对话（支持当前轮看图 + 历史纯文本记忆 + RAG 知识增强 + MCP 工具调用 + 按轮次切换模型）。
type ChatService struct {
	convRepo        repo.ConversationRepository
	chatModel       einoModel.BaseChatModel
	visionModel     einoModel.BaseChatModel
	visionModelName string
	modelPool       map[string]ChatModelEntry
	agent           *agent.ToolRunner
	files           *FileService
	rag             *rag.Retriever
	prompts         *prompt.Registry
	cbHandler       callbacks.Handler
	log             *zap.Logger
	guard           *guard.InputGuard
	optimizer       *rewriter.QueryOptimizer
	modelName       string
	maxMessages     int
	maxUserConvs    int
	maxGuestConvs   int
}

// NewChatService 创建多轮对话服务。
func NewChatService(
	convRepo repo.ConversationRepository,
	chatModel einoModel.BaseChatModel,
	prompts *prompt.Registry,
	log *zap.Logger,
	modelName string,
	maxMessages int,
	opts ...ChatOption,
) *ChatService {
	if log == nil {
		log = zap.L()
	}
	if maxMessages <= 0 {
		maxMessages = 20
	}
	svc := &ChatService{
		convRepo:      convRepo,
		chatModel:     chatModel,
		prompts:       prompts,
		cbHandler:     callback.NewZapHandler(log),
		log:           log,
		modelName:     modelName,
		maxMessages:   maxMessages,
		maxUserConvs:  defaultMaxUserConversations,
		maxGuestConvs: defaultMaxGuestConversations,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// MaxConversations 返回当前请求身份允许同时保留的最大实战会话数量（登录 30 / 游客 3）。
func (s *ChatService) MaxConversations(ctx context.Context) int {
	if strings.EqualFold(logger.UserRoleFromContext(ctx), model.UserRoleGuest) {
		if s.maxGuestConvs > 0 {
			return s.maxGuestConvs
		}
		return defaultMaxGuestConversations
	}
	if s.maxUserConvs > 0 {
		return s.maxUserConvs
	}
	return defaultMaxUserConversations
}

// CreateConversation 为当前用户（或按 guest_key 隔离的游客）创建新会话，并校验会话数量上限。
func (s *ChatService) CreateConversation(ctx context.Context, userID string, in CreateConversationInput) (*model.Conversation, error) {
	isGuest := strings.EqualFold(logger.UserRoleFromContext(ctx), model.UserRoleGuest)
	maxConvs := s.MaxConversations(ctx)
	if maxConvs > 0 {
		current, err := s.convRepo.CountConversations(ctx, userID)
		if err != nil {
			return nil, err
		}
		if int(current) >= maxConvs {
			return nil, &ConversationLimitError{
				IsGuest: isGuest,
				Limit:   maxConvs,
				Current: int(current),
			}
		}
	}

	metaBytes, err := json.Marshal(ConversationMetadata{
		Band:      strings.TrimSpace(in.Band),
		EnemyComp: strings.TrimSpace(in.EnemyComp),
		GuestKey:  strings.TrimSpace(logger.GuestKeyFromContext(ctx)),
	})
	if err != nil {
		return nil, err
	}

	conv := &model.Conversation{
		UserID:   userID,
		Title:    strings.TrimSpace(in.Title),
		Scene:    strings.TrimSpace(in.Scene),
		Champion: strings.TrimSpace(in.Champion),
		Metadata: metaBytes,
	}
	if err := s.convRepo.CreateConversation(ctx, conv); err != nil {
		return nil, err
	}
	return conv, nil
}

// ListConversations 分页查询当前用户的会话列表。
func (s *ChatService) ListConversations(ctx context.Context, userID string, limit, offset int) ([]model.Conversation, int64, error) {
	return s.convRepo.ListConversations(ctx, userID, limit, offset)
}

// RenameConversation 修改当前用户的会话标题。
func (s *ChatService) RenameConversation(ctx context.Context, userID, convID, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("title cannot be empty")
	}
	err := s.convRepo.UpdateConversation(ctx, userID, convID, map[string]any{"title": title})
	if errors.Is(err, repo.ErrNotFound) {
		return ErrConversationNotFound
	}
	return err
}

// DeleteConversation 删除当前用户的指定会话（软删除）。
func (s *ChatService) DeleteConversation(ctx context.Context, userID, convID string) error {
	err := s.convRepo.DeleteConversation(ctx, userID, convID)
	if errors.Is(err, repo.ErrNotFound) {
		return ErrConversationNotFound
	}
	return err
}

// ListMessages 获取当前用户指定会话的历史消息（统一将历史记录中的模型标识转换为对外抽象引擎 ID，不暴露底层模型名）。
func (s *ChatService) ListMessages(ctx context.Context, userID, convID string) ([]model.Message, error) {
	msgs, err := s.convRepo.ListMessages(ctx, userID, convID, 0)
	if errors.Is(err, repo.ErrNotFound) {
		return nil, ErrConversationNotFound
	}
	for i := range msgs {
		if strings.TrimSpace(msgs[i].Model) != "" {
			msgs[i].Model = config.PublicModelID("", msgs[i].Model)
		}
	}
	return msgs, err
}

// SendMessage 同步发送一条多轮消息（可附带图片 ID 与可选指定模型），落库用户消息与助手回复。
func (s *ChatService) SendMessage(ctx context.Context, userID, convID, content string, imageIDs []string, requestedModel ...string) (*model.Message, error) {
	if s.chatModel == nil && s.visionModel == nil {
		return nil, ErrLLMNotConfigured
	}

	turn, err := s.prepareTurn(ctx, userID, convID, content, imageIDs)
	if err != nil {
		return nil, err
	}

	userMsg := &model.Message{
		ConversationID: turn.conv.ID,
		UserID:         userID,
		Role:           model.RoleUser,
		Content:        turn.storedUserText,
		Attachments:    turn.attachmentsJSON,
	}
	if err := s.convRepo.CreateMessage(ctx, userMsg); err != nil {
		return nil, err
	}
	s.maybeAutoTitle(ctx, turn.conv, turn.storedUserText)

	var reqModel string
	if len(requestedModel) > 0 {
		reqModel = requestedModel[0]
	}
	targetModel, targetAgent, usedModelName := s.selectChatTarget(len(turn.images) > 0, reqModel)
	callCtx := s.withModelCallbacks(ctx, targetModel, prompt.TemplateIDAramChat)
	var resp *schema.Message
	if len(turn.images) == 0 && targetAgent != nil && targetAgent.HasTools() {
		resp, err = targetAgent.Run(callCtx, turn.messages)
	} else {
		resp, err = targetModel.Generate(callCtx, turn.messages)
	}
	if err != nil {
		return nil, fmt.Errorf("generate chat reply failed: %w", err)
	}

	var usage *schema.TokenUsage
	if resp.ResponseMeta != nil {
		usage = resp.ResponseMeta.Usage
	}
	return s.saveAssistantMessage(ctx, userID, turn.conv.ID, resp.Content, usedModelName, usage)
}

// StreamChatSession 封装流式多轮对话的输出流、实际使用的模型名与落库回调。
type StreamChatSession struct {
	Model  string
	Stream *schema.StreamReader[*schema.Message]
	Save   func(ctx context.Context, content string, usage *schema.TokenUsage) (*model.Message, error)
}

// StreamMessage 启动流式多轮对话（可附带图片 ID 与可选指定模型）：校验归属与拦截器、落库用户消息后返回 Eino StreamReader。
func (s *ChatService) StreamMessage(ctx context.Context, userID, convID, content string, imageIDs []string, requestedModel ...string) (*StreamChatSession, error) {
	if s.chatModel == nil && s.visionModel == nil {
		return nil, ErrLLMNotConfigured
	}

	turn, err := s.prepareTurn(ctx, userID, convID, content, imageIDs)
	if err != nil {
		return nil, err
	}

	userMsg := &model.Message{
		ConversationID: turn.conv.ID,
		UserID:         userID,
		Role:           model.RoleUser,
		Content:        turn.storedUserText,
		Attachments:    turn.attachmentsJSON,
	}
	if err := s.convRepo.CreateMessage(ctx, userMsg); err != nil {
		return nil, err
	}
	s.maybeAutoTitle(ctx, turn.conv, turn.storedUserText)

	var reqModel string
	if len(requestedModel) > 0 {
		reqModel = requestedModel[0]
	}
	targetModel, targetAgent, usedModelName := s.selectChatTarget(len(turn.images) > 0, reqModel)
	callCtx := s.withModelCallbacks(ctx, targetModel, prompt.TemplateIDAramChat)
	var sr *schema.StreamReader[*schema.Message]
	if len(turn.images) == 0 && targetAgent != nil && targetAgent.HasTools() {
		sr, err = targetAgent.Stream(callCtx, turn.messages)
	} else {
		sr, err = targetModel.Stream(callCtx, turn.messages)
	}
	if err != nil {
		return nil, fmt.Errorf("stream chat reply failed: %w", err)
	}

	return &StreamChatSession{
		Model:  usedModelName,
		Stream: sr,
		Save: func(saveCtx context.Context, reply string, usage *schema.TokenUsage) (*model.Message, error) {
			return s.saveAssistantMessage(saveCtx, userID, turn.conv.ID, reply, usedModelName, usage)
		},
	}, nil
}

type preparedChatTurn struct {
	conv            *model.Conversation
	storedUserText  string
	attachmentsJSON json.RawMessage
	images          []LoadedImage
	messages        []*schema.Message
}

func (s *ChatService) prepareTurn(ctx context.Context, userID, convID, content string, imageIDs []string) (*preparedChatTurn, error) {
	content = strings.TrimSpace(content)
	hasImages := len(imageIDs) > 0
	if content == "" && !hasImages {
		return nil, fmt.Errorf("message content or image_ids is required")
	}

	conv, err := s.convRepo.GetConversation(ctx, userID, convID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrConversationNotFound
		}
		return nil, err
	}

	var loadedImages []LoadedImage
	if hasImages {
		if s.files == nil {
			return nil, ErrFileNotConfigured
		}
		loadedImages, err = s.files.LoadUserImages(ctx, userID, imageIDs)
		if err != nil {
			return nil, err
		}
	}

	historyRows, err := s.convRepo.ListMessages(ctx, userID, convID, s.maxMessages)
	if err != nil {
		return nil, err
	}

	var meta ConversationMetadata
	if len(conv.Metadata) > 0 {
		_ = json.Unmarshal(conv.Metadata, &meta)
	}

	// 仅加载历史文本（附带轻量 [用户此前上传了N张游戏截图] 标记），绝不重复回传旧图片 Base64
	history := memory.BuildHistory(historyRows, s.maxMessages)
	contextHint := buildConversationHint(conv, history)

	// 前置拦截器 1：违禁词 + LOL 相关性校验（携图时允许短文案/空文案，仍严格拦截违禁词）
	if err := s.guard.Check(ctx, guard.CheckRequest{
		Scene:       model.SceneChat,
		Texts:       []string{content},
		ContextHint: contextHint,
		HasImages:   hasImages,
	}); err != nil {
		return nil, err
	}

	storedText := content
	promptText := content
	if promptText == "" && hasImages {
		promptText = "请结合我上传的游戏截图，分析画面信息并给出实战建议。"
		storedText = "请帮我解析这张游戏截图"
	}

	chatInput := prompt.AramChatInput{
		Message:   promptText,
		Champion:  conv.Champion,
		Band:      meta.Band,
		EnemyComp: meta.EnemyComp,
		History:   history,
	}
	// 纯文字或携带具体提问文本时走输入优化器；仅发图无自定义提问时跳过以降低延迟
	if content != "" {
		chatInput = s.optimizer.OptimizeChat(ctx, chatInput, contextHint)
	}
	if s.rag != nil && strings.TrimSpace(chatInput.ReferenceData) == "" && strings.TrimSpace(content) != "" {
		ragQuery := strings.TrimSpace(strings.Join([]string{chatInput.Champion, chatInput.Band, chatInput.Message}, " "))
		chatInput.ReferenceData = s.rag.RetrieveContext(ctx, userID, ragQuery)
	}

	formatted, err := s.prompts.FormatAramChat(ctx, chatInput)
	if err != nil {
		return nil, err
	}

	// 仅将当前轮上传的图片塞入 Eino UserInputMultiContent
	if len(loadedImages) > 0 {
		imgInputs := make([]prompt.ImageInput, 0, len(loadedImages))
		for _, li := range loadedImages {
			imgInputs = append(imgInputs, li.ImageInput)
		}
		formatted = prompt.AttachImages(formatted, imgInputs)
	}

	return &preparedChatTurn{
		conv:            conv,
		storedUserText:  storedText,
		attachmentsJSON: marshalAttachmentRefs(loadedImages),
		images:          loadedImages,
		messages:        formatted,
	}, nil
}

func (s *ChatService) selectChatTarget(hasImages bool, requestedModel string) (einoModel.BaseChatModel, *agent.ToolRunner, string) {
	key := strings.ToLower(strings.TrimSpace(requestedModel))
	if key != "" && len(s.modelPool) > 0 {
		if entry, ok := s.modelPool[key]; ok && entry.ChatModel != nil {
			publicName := entry.ID
			if publicName == "" {
				publicName = config.PublicModelID(entry.Provider, entry.ModelName)
			}
			if !hasImages {
				return entry.ChatModel, entry.Agent, publicName
			}
			// 携图时：若用户指定的引擎支持多模态视觉（Chase-Spark / Chase-Nova），优先按用户选择执行
			if entry.SupportsVision {
				return entry.ChatModel, nil, publicName
			}
		}
	}
	if hasImages && s.visionModel != nil {
		name := s.visionModelName
		if name == "" {
			name = s.modelName
		}
		return s.visionModel, nil, config.PublicModelID("", name)
	}
	return s.chatModel, s.agent, config.PublicModelID("", s.modelName)
}

func (s *ChatService) saveAssistantMessage(
	ctx context.Context,
	userID, convID, content, usedModel string,
	usage *schema.TokenUsage,
) (*model.Message, error) {
	if strings.TrimSpace(usedModel) == "" {
		usedModel = s.modelName
	}
	assistantMsg := &model.Message{
		ConversationID: convID,
		UserID:         userID,
		Role:           model.RoleAssistant,
		Content:        content,
		Model:          usedModel,
	}
	if usage != nil {
		assistantMsg.PromptTokens = usage.PromptTokens
		assistantMsg.CompletionTokens = usage.CompletionTokens
		assistantMsg.TotalTokens = usage.TotalTokens
	}
	if err := s.convRepo.CreateMessage(ctx, assistantMsg); err != nil {
		return nil, err
	}
	return assistantMsg, nil
}

func (s *ChatService) maybeAutoTitle(ctx context.Context, conv *model.Conversation, firstMsg string) {
	if conv.Title != "" && conv.Title != model.DefaultConversationTitle {
		return
	}
	title := memory.AutoTitle(firstMsg, 24)
	_ = s.convRepo.UpdateConversation(ctx, conv.UserID, conv.ID, map[string]any{"title": title})
}

func (s *ChatService) withModelCallbacks(ctx context.Context, target einoModel.BaseChatModel, name string) context.Context {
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

func marshalAttachmentRefs(images []LoadedImage) json.RawMessage {
	if len(images) == 0 {
		return json.RawMessage(`[]`)
	}
	refs := make([]model.MessageAttachmentRef, 0, len(images))
	for _, img := range images {
		refs = append(refs, model.MessageAttachmentRef{
			ID:       img.Attachment.ID,
			FileName: img.Attachment.FileName,
			MimeType: img.Attachment.MimeType,
		})
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return json.RawMessage(`[]`)
	}
	return b
}
