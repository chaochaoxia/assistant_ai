package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/model"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/components/embedding"
	"go.uber.org/zap"
)

var (
	ErrKnowledgeDocNotFound = errors.New("knowledge document not found")
	ErrRAGNotConfigured     = errors.New("rag embedding service is not configured")
	ErrMCPNotConfigured     = errors.New("mcp dynamic sync service is not configured")
)

// PatchSyncResult 描述手动/定时版本号同步的结果。
type PatchSyncResult struct {
	Patch       string `json:"patch"`
	StaleMarked int64  `json:"stale_marked"`
}

// KnowledgeService 负责知识库文档切分、向量化入库、列表查询、删除、检索调试与线上版本号同步。
type KnowledgeService struct {
	repo          repo.KnowledgeRepository
	embedder      embedding.Embedder
	retriever     *rag.Retriever
	syncer        *rag.DynamicSyncer
	log           *zap.Logger
	maxChunkChars int
}

// SetDynamicSyncer 挂载动态版本同步器，供 POST /api/v1/knowledge/sync-patch 调用。
func (s *KnowledgeService) SetDynamicSyncer(syncer *rag.DynamicSyncer) {
	if s == nil {
		return
	}
	s.syncer = syncer
}

// NewKnowledgeService 创建知识库服务。
func NewKnowledgeService(
	knowledgeRepo repo.KnowledgeRepository,
	embedder embedding.Embedder,
	retriever *rag.Retriever,
	log *zap.Logger,
	maxChunkChars int,
) *KnowledgeService {
	if log == nil {
		log = zap.L()
	}
	if maxChunkChars <= 0 {
		maxChunkChars = 800
	}
	return &KnowledgeService{
		repo:          knowledgeRepo,
		embedder:      embedder,
		retriever:     retriever,
		log:           log,
		maxChunkChars: maxChunkChars,
	}
}

// IngestMarkdown 将 Markdown 文档切分、向量化并入库（按内容哈希幂等去重）。
func (s *KnowledgeService) IngestMarkdown(
	ctx context.Context,
	userID *string,
	visibility, title, source, markdown string,
) (*model.KnowledgeDocument, error) {
	if s.embedder == nil || s.repo == nil {
		return nil, ErrRAGNotConfigured
	}

	title = strings.TrimSpace(title)
	markdown = strings.TrimSpace(markdown)
	if title == "" || markdown == "" {
		return nil, fmt.Errorf("title and content are required")
	}

	visibility = normalizeVisibility(visibility)
	sum := sha256.Sum256([]byte(markdown))
	contentHash := hex.EncodeToString(sum[:])

	// 幂等检查：相同内容已成功入库则直接返回已有文档
	if existing, err := s.repo.FindDocumentByHash(ctx, userID, visibility, contentHash); err == nil {
		return existing, nil
	} else if !errors.Is(err, repo.ErrNotFound) {
		return nil, err
	}

	chunks := rag.SplitMarkdown(markdown, s.maxChunkChars)
	if len(chunks) == 0 {
		return nil, fmt.Errorf("no valid chunks extracted from document")
	}

	docType := model.DocTypeStatic
	if visibility == model.VisibilityPrivate {
		docType = model.DocTypeUserNote
	}
	doc := &model.KnowledgeDocument{
		UserID:      userID,
		Visibility:  visibility,
		DocType:     docType,
		Title:       title,
		Source:      strings.TrimSpace(source),
		ContentHash: contentHash,
		Status:      model.DocStatusIndexing,
	}
	if err := s.repo.CreateDocument(ctx, doc); err != nil {
		return nil, fmt.Errorf("create knowledge document failed: %w", err)
	}

	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Content
	}

	vectors, err := s.embedder.EmbedStrings(ctx, texts)
	if err != nil {
		_ = s.repo.UpdateDocumentStatus(ctx, doc.ID, model.DocStatusFailed, err.Error(), 0)
		return nil, fmt.Errorf("embed document chunks failed: %w", err)
	}
	if len(vectors) != len(chunks) {
		msg := fmt.Sprintf("embedding count mismatch: got %d, want %d", len(vectors), len(chunks))
		_ = s.repo.UpdateDocumentStatus(ctx, doc.ID, model.DocStatusFailed, msg, 0)
		return nil, errors.New(msg)
	}

	inserts := make([]repo.ChunkInsert, len(chunks))
	for i, c := range chunks {
		metaBytes, _ := json.Marshal(map[string]string{
			"section": c.Section,
			"source":  doc.Source,
			"title":   doc.Title,
		})
		inserts[i] = repo.ChunkInsert{
			Chunk: model.KnowledgeChunk{
				DocumentID: doc.ID,
				UserID:     userID,
				Visibility: visibility,
				ChunkIndex: c.Index,
				Heading:    c.Heading,
				Content:    c.Content,
				Metadata:   metaBytes,
			},
			Embedding: vectors[i],
		}
	}

	if err := s.repo.BatchInsertChunks(ctx, inserts); err != nil {
		_ = s.repo.UpdateDocumentStatus(ctx, doc.ID, model.DocStatusFailed, err.Error(), 0)
		return nil, fmt.Errorf("insert knowledge chunks failed: %w", err)
	}

	if err := s.repo.UpdateDocumentStatus(ctx, doc.ID, model.DocStatusReady, "", len(inserts)); err != nil {
		return nil, err
	}
	doc.Status = model.DocStatusReady
	doc.ChunkCount = len(inserts)
	return doc, nil
}

// IngestLocalFile 读取本地 Markdown 文件并入库（适合导入官方公共知识库）。
func (s *KnowledgeService) IngestLocalFile(ctx context.Context, userID *string, visibility, filePath string) (*model.KnowledgeDocument, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read local knowledge file %q: %w", filePath, err)
	}
	title := filepath.Base(filePath)
	return s.IngestMarkdown(ctx, userID, visibility, title, filePath, string(data))
}

// ListDocuments 列出当前用户可见的知识文档（公共 + 自己的私有文档）。
func (s *KnowledgeService) ListDocuments(ctx context.Context, userID string) ([]model.KnowledgeDocument, error) {
	return s.repo.ListDocuments(ctx, userID)
}

// DeleteDocument 删除当前用户拥有的知识文档（级联删除所有向量分块）。
func (s *KnowledgeService) DeleteDocument(ctx context.Context, userID, docID string) error {
	err := s.repo.DeleteDocument(ctx, userID, docID)
	if errors.Is(err, repo.ErrNotFound) {
		return ErrKnowledgeDocNotFound
	}
	return err
}

// Search 直接检索知识库 Top-K 片段（用于效果测试与召回调试）。
func (s *KnowledgeService) Search(ctx context.Context, userID, query string, topK int) ([]model.RetrievedChunk, error) {
	if s.retriever == nil {
		return nil, ErrRAGNotConfigured
	}
	return s.retriever.Search(ctx, userID, query, topK)
}

// SyncPatch 立即向 MCP Server 拉取最新游戏版本号，并将旧版本动态英雄知识标记为 stale。
func (s *KnowledgeService) SyncPatch(ctx context.Context) (*PatchSyncResult, error) {
	if s.syncer == nil {
		return nil, ErrMCPNotConfigured
	}
	patch, staleCount, err := s.syncer.RefreshPatch(ctx)
	if err != nil {
		return nil, err
	}
	return &PatchSyncResult{
		Patch:       patch,
		StaleMarked: staleCount,
	}, nil
}

func normalizeVisibility(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), model.VisibilityPublic) {
		return model.VisibilityPublic
	}
	return model.VisibilityPrivate
}
