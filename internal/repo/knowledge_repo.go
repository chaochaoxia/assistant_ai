package repo

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"assistant_ai/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ChunkInsert 封装待写入 knowledge_chunks 的分块内容与浮点向量。
type ChunkInsert struct {
	Chunk     model.KnowledgeChunk
	Embedding []float64
}

// KnowledgeRepository 定义 RAG 知识库文档与 pgvector 向量分块存储检索接口（支持静态/动态版本分层）。
type KnowledgeRepository interface {
	CreateDocument(ctx context.Context, doc *model.KnowledgeDocument) error
	UpdateDocumentStatus(ctx context.Context, docID, status, errMsg string, chunkCount int) error
	FindDocumentByHash(ctx context.Context, userID *string, visibility, contentHash string) (*model.KnowledgeDocument, error)
	ListDocuments(ctx context.Context, userID string) ([]model.KnowledgeDocument, error)
	DeleteDocument(ctx context.Context, userID, docID string) error

	// 动态版本知识库（由 MCP 查询后按 patch 懒沉淀）
	FindDynamicDocument(ctx context.Context, entityKey, patchVersion string) (*model.KnowledgeDocument, error)
	UpsertDynamicDocument(ctx context.Context, doc *model.KnowledgeDocument, chunks []ChunkInsert) error
	MarkStaleDynamicDocuments(ctx context.Context, activePatch string) (int64, error)

	BatchInsertChunks(ctx context.Context, chunks []ChunkInsert) error
	SearchSimilarChunks(ctx context.Context, userID, activePatch string, queryEmbedding []float64, topK int, minScore float64) ([]model.RetrievedChunk, error)
	SearchKeywordChunks(ctx context.Context, userID, activePatch string, keywords []string, topK int) ([]model.RetrievedChunk, error)
}

type gormKnowledgeRepo struct {
	db *gorm.DB
}

// NewKnowledgeRepository 创建基于 PostgreSQL + pgvector 的知识库仓储。
func NewKnowledgeRepository(db *gorm.DB) KnowledgeRepository {
	return &gormKnowledgeRepo{db: db}
}

func (r *gormKnowledgeRepo) CreateDocument(ctx context.Context, doc *model.KnowledgeDocument) error {
	return r.db.WithContext(ctx).Create(doc).Error
}

func (r *gormKnowledgeRepo) UpdateDocumentStatus(ctx context.Context, docID, status, errMsg string, chunkCount int) error {
	return r.db.WithContext(ctx).
		Model(&model.KnowledgeDocument{}).
		Where("id = ?", docID).
		Updates(map[string]any{
			"status":      status,
			"error_msg":   errMsg,
			"chunk_count": chunkCount,
			"updated_at":  time.Now(),
		}).Error
}

func (r *gormKnowledgeRepo) FindDocumentByHash(ctx context.Context, userID *string, visibility, contentHash string) (*model.KnowledgeDocument, error) {
	if strings.TrimSpace(contentHash) == "" {
		return nil, ErrNotFound
	}
	var doc model.KnowledgeDocument
	q := r.db.WithContext(ctx).Where("visibility = ? AND content_hash = ? AND status = ?", visibility, contentHash, model.DocStatusReady)
	if visibility == model.VisibilityPrivate && userID != nil {
		q = q.Where("user_id = ?", *userID)
	}
	if err := q.First(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &doc, nil
}

func (r *gormKnowledgeRepo) FindDynamicDocument(ctx context.Context, entityKey, patchVersion string) (*model.KnowledgeDocument, error) {
	entityKey = strings.ToLower(strings.TrimSpace(entityKey))
	patchVersion = strings.TrimSpace(patchVersion)
	if entityKey == "" || patchVersion == "" {
		return nil, ErrNotFound
	}
	var doc model.KnowledgeDocument
	err := r.db.WithContext(ctx).
		Where("doc_type = ? AND entity_key = ? AND patch_version = ? AND status = ?",
			model.DocTypeDynamicChampion, entityKey, patchVersion, model.DocStatusReady).
		First(&doc).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &doc, nil
}

// UpsertDynamicDocument 在单事务内原子替换某英雄的旧版本文档与向量分块，写入最新版本数据。
func (r *gormKnowledgeRepo) UpsertDynamicDocument(ctx context.Context, doc *model.KnowledgeDocument, chunks []ChunkInsert) error {
	doc.DocType = model.DocTypeDynamicChampion
	doc.Visibility = model.VisibilityPublic
	doc.EntityKey = strings.ToLower(strings.TrimSpace(doc.EntityKey))
	doc.PatchVersion = strings.TrimSpace(doc.PatchVersion)
	doc.Status = model.DocStatusReady
	doc.ChunkCount = len(chunks)

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删除该英雄旧版本的动态文档（外键 ON DELETE CASCADE 自动清理旧向量分块）
		if err := tx.Where("doc_type = ? AND entity_key = ?", model.DocTypeDynamicChampion, doc.EntityKey).
			Delete(&model.KnowledgeDocument{}).Error; err != nil {
			return err
		}

		if err := tx.Create(doc).Error; err != nil {
			return err
		}

		for i := range chunks {
			chunks[i].Chunk.DocumentID = doc.ID
			chunks[i].Chunk.Visibility = model.VisibilityPublic
			chunks[i].Chunk.UserID = nil
		}
		return insertChunksTx(tx, chunks)
	})
}

// MarkStaleDynamicDocuments 当线上游戏版本号更新时，将所有旧版本的动态英雄文档标记为 stale（立刻退出检索召回）。
func (r *gormKnowledgeRepo) MarkStaleDynamicDocuments(ctx context.Context, activePatch string) (int64, error) {
	activePatch = strings.TrimSpace(activePatch)
	if activePatch == "" {
		return 0, nil
	}
	res := r.db.WithContext(ctx).
		Model(&model.KnowledgeDocument{}).
		Where("doc_type = ? AND status = ? AND patch_version <> ?", model.DocTypeDynamicChampion, model.DocStatusReady, activePatch).
		Updates(map[string]any{
			"status":     model.DocStatusStale,
			"updated_at": time.Now(),
		})
	return res.RowsAffected, res.Error
}

func (r *gormKnowledgeRepo) ListDocuments(ctx context.Context, userID string) ([]model.KnowledgeDocument, error) {
	var docs []model.KnowledgeDocument
	q := r.db.WithContext(ctx).Model(&model.KnowledgeDocument{})
	if strings.TrimSpace(userID) != "" {
		q = q.Where("visibility = ? OR user_id = ?", model.VisibilityPublic, userID)
	} else {
		q = q.Where("visibility = ?", model.VisibilityPublic)
	}
	if err := q.Order("created_at DESC").Find(&docs).Error; err != nil {
		return nil, err
	}
	return docs, nil
}

func (r *gormKnowledgeRepo) DeleteDocument(ctx context.Context, userID, docID string) error {
	res := r.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", docID, userID).
		Delete(&model.KnowledgeDocument{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormKnowledgeRepo) BatchInsertChunks(ctx context.Context, chunks []ChunkInsert) error {
	if len(chunks) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return insertChunksTx(tx, chunks)
	})
}

func insertChunksTx(tx *gorm.DB, chunks []ChunkInsert) error {
	const insertSQL = `
		INSERT INTO knowledge_chunks
			(id, document_id, user_id, visibility, chunk_index, heading, content, embedding, metadata, created_at)
		VALUES
			(?, ?, ?, ?, ?, ?, ?, ?::halfvec, ?::jsonb, ?)
	`
	now := time.Now()
	for _, item := range chunks {
		c := item.Chunk
		if c.ID == "" {
			c.ID = uuid.NewString()
		}
		meta := string(c.Metadata)
		if strings.TrimSpace(meta) == "" {
			meta = "{}"
		}
		vecLiteral := formatVectorLiteral(item.Embedding)
		if err := tx.Exec(
			insertSQL,
			c.ID,
			c.DocumentID,
			c.UserID,
			c.Visibility,
			c.ChunkIndex,
			c.Heading,
			c.Content,
			vecLiteral,
			meta,
			now,
		).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *gormKnowledgeRepo) SearchSimilarChunks(
	ctx context.Context,
	userID, activePatch string,
	queryEmbedding []float64,
	topK int,
	minScore float64,
) ([]model.RetrievedChunk, error) {
	if len(queryEmbedding) == 0 {
		return nil, nil
	}
	if topK <= 0 {
		topK = 4
	}
	vecLiteral := formatVectorLiteral(queryEmbedding)
	activePatch = strings.TrimSpace(activePatch)

	var (
		rows []model.RetrievedChunk
		err  error
	)
	// 动态英雄知识严格按 patch_version == activePatch 硬隔离，避免版本更新后旧版本攻略污染召回
	if strings.TrimSpace(userID) != "" {
		const sqlQuery = `
			SELECT
				kc.id,
				kc.document_id,
				kc.visibility,
				kc.heading,
				kc.content,
				(1 - (kc.embedding <=> ?::halfvec))::float8 AS score
			FROM knowledge_chunks kc
			INNER JOIN knowledge_documents kd ON kd.id = kc.document_id
			WHERE kd.status = 'ready'
			  AND (kc.visibility = 'public' OR kc.user_id = ?)
			  AND (kd.doc_type <> 'dynamic_champion' OR (? <> '' AND kd.patch_version = ?))
			ORDER BY kc.embedding <=> ?::halfvec ASC
			LIMIT ?
		`
		err = r.db.WithContext(ctx).Raw(sqlQuery, vecLiteral, userID, activePatch, activePatch, vecLiteral, topK).Scan(&rows).Error
	} else {
		const sqlQuery = `
			SELECT
				kc.id,
				kc.document_id,
				kc.visibility,
				kc.heading,
				kc.content,
				(1 - (kc.embedding <=> ?::halfvec))::float8 AS score
			FROM knowledge_chunks kc
			INNER JOIN knowledge_documents kd ON kd.id = kc.document_id
			WHERE kd.status = 'ready'
			  AND kc.visibility = 'public'
			  AND (kd.doc_type <> 'dynamic_champion' OR (? <> '' AND kd.patch_version = ?))
			ORDER BY kc.embedding <=> ?::halfvec ASC
			LIMIT ?
		`
		err = r.db.WithContext(ctx).Raw(sqlQuery, vecLiteral, activePatch, activePatch, vecLiteral, topK).Scan(&rows).Error
	}
	if err != nil {
		return nil, err
	}

	if minScore <= 0 {
		return rows, nil
	}
	filtered := make([]model.RetrievedChunk, 0, len(rows))
	for _, row := range rows {
		if row.Score >= minScore {
			filtered = append(filtered, row)
		}
	}
	return filtered, nil
}

// SearchKeywordChunks 基于专有名词关键词命中（heading 权重更高）+ pg_trgm 相似度进行字面召回，用于与 pgvector 做 RRF 混合重排。
func (r *gormKnowledgeRepo) SearchKeywordChunks(
	ctx context.Context,
	userID, activePatch string,
	keywords []string,
	topK int,
) ([]model.RetrievedChunk, error) {
	cleaned := make([]string, 0, len(keywords))
	for _, kw := range keywords {
		kw = strings.TrimSpace(kw)
		if kw != "" {
			cleaned = append(cleaned, kw)
		}
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	if topK <= 0 {
		topK = 8
	}
	activePatch = strings.TrimSpace(activePatch)
	fullQuery := strings.Join(cleaned, " ")

	// 动态拼接关键词得分表达式与 WHERE 命中条件（全部参数化防注入）
	var (
		scoreTerms []string
		matchConds []string
		args       []any
	)
	for _, kw := range cleaned {
		pat := "%" + kw + "%"
		scoreTerms = append(scoreTerms,
			"(CASE WHEN kc.heading ILIKE ? THEN 2.0 ELSE 0.0 END)",
			"(CASE WHEN kc.content ILIKE ? THEN 1.0 ELSE 0.0 END)",
		)
		args = append(args, pat, pat)
	}
	// 追加 pg_trgm 相似度作为平滑兜底分
	scoreTerms = append(scoreTerms, "COALESCE(similarity(kc.heading || ' ' || kc.content, ?), 0.0)")
	args = append(args, fullQuery)

	whereArgs := make([]any, 0, len(cleaned)*2+6)
	if strings.TrimSpace(userID) != "" {
		whereArgs = append(whereArgs, userID)
	}
	whereArgs = append(whereArgs, activePatch, activePatch)

	for _, kw := range cleaned {
		pat := "%" + kw + "%"
		matchConds = append(matchConds, "kc.heading ILIKE ? OR kc.content ILIKE ?")
		whereArgs = append(whereArgs, pat, pat)
	}
	matchConds = append(matchConds, "similarity(kc.heading || ' ' || kc.content, ?) >= 0.12")
	whereArgs = append(whereArgs, fullQuery)

	visCond := "kc.visibility = 'public'"
	if strings.TrimSpace(userID) != "" {
		visCond = "(kc.visibility = 'public' OR kc.user_id = ?)"
	}

	sqlQuery := `
		SELECT
			kc.id,
			kc.document_id,
			kc.visibility,
			kc.heading,
			kc.content,
			(` + strings.Join(scoreTerms, " + ") + `)::float8 AS score
		FROM knowledge_chunks kc
		INNER JOIN knowledge_documents kd ON kd.id = kc.document_id
		WHERE kd.status = 'ready'
		  AND ` + visCond + `
		  AND (kd.doc_type <> 'dynamic_champion' OR (? <> '' AND kd.patch_version = ?))
		  AND (` + strings.Join(matchConds, " OR ") + `)
		ORDER BY score DESC
		LIMIT ?
	`
	args = append(args, whereArgs...)
	args = append(args, topK)

	var rows []model.RetrievedChunk
	if err := r.db.WithContext(ctx).Raw(sqlQuery, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// formatVectorLiteral 将 []float64 序列化为 pgvector 文本字面量 "[0.1,0.2,...]"。
func formatVectorLiteral(vec []float64) string {
	var sb strings.Builder
	sb.Grow(len(vec) * 10)
	sb.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatFloat(v, 'f', 6, 64))
	}
	sb.WriteByte(']')
	return sb.String()
}
