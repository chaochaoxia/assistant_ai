package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	VisibilityPublic  = "public"
	VisibilityPrivate = "private"

	DocTypeStatic          = "static"           // 基础静态知识（海克斯说明、英雄基础、乐队机制、黑名单等）
	DocTypeDynamicChampion = "dynamic_champion" // 由 MCP 实时查询后按版本懒沉淀的英雄攻略/组合/出装
	DocTypeUserNote        = "user_note"        // 用户上传的私有笔记

	DocStatusIndexing = "indexing"
	DocStatusReady    = "ready"
	DocStatusStale    = "stale" // 游戏版本升级后自动标记过期，退出检索召回
	DocStatusFailed   = "failed"
)

// KnowledgeDocument 对应 knowledge_documents 表（1 份知识文档 = 1 条记录）。
type KnowledgeDocument struct {
	ID           string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID       *string   `gorm:"type:uuid;index" json:"user_id,omitempty"`
	Visibility   string    `gorm:"type:varchar(16);not null;default:'private'" json:"visibility"`
	DocType      string    `gorm:"type:varchar(32);not null;default:'static'" json:"doc_type"`
	PatchVersion string    `gorm:"type:varchar(32);not null;default:''" json:"patch_version,omitempty"`
	EntityKey    string    `gorm:"type:varchar(64);not null;default:''" json:"entity_key,omitempty"`
	Title        string    `gorm:"type:varchar(255);not null" json:"title"`
	Source       string    `gorm:"type:varchar(255);not null;default:''" json:"source,omitempty"`
	ContentHash  string    `gorm:"type:varchar(64);not null;default:''" json:"content_hash,omitempty"`
	ChunkCount   int       `gorm:"not null;default:0" json:"chunk_count"`
	Status       string    `gorm:"type:varchar(32);not null;default:'indexing'" json:"status"`
	ErrorMsg     string    `gorm:"type:text;not null;default:''" json:"error_msg,omitempty"`
	CreatedAt    time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt    time.Time `gorm:"not null" json:"updated_at"`
}

func (KnowledgeDocument) TableName() string { return "knowledge_documents" }

func (d *KnowledgeDocument) BeforeCreate(_ *gorm.DB) error {
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	if d.Visibility == "" {
		d.Visibility = VisibilityPrivate
	}
	if d.DocType == "" {
		if d.Visibility == VisibilityPrivate {
			d.DocType = DocTypeUserNote
		} else {
			d.DocType = DocTypeStatic
		}
	}
	if d.Status == "" {
		d.Status = DocStatusIndexing
	}
	return nil
}

// KnowledgeChunk 对应 knowledge_chunks 表（1 个语义分块 + 2048维 halfvec 向量）。
type KnowledgeChunk struct {
	ID         string          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	DocumentID string          `gorm:"type:uuid;not null;index" json:"document_id"`
	UserID     *string         `gorm:"type:uuid;index" json:"user_id,omitempty"`
	Visibility string          `gorm:"type:varchar(16);not null;default:'private'" json:"visibility"`
	ChunkIndex int             `gorm:"not null;default:0" json:"chunk_index"`
	Heading    string          `gorm:"type:varchar(255);not null;default:''" json:"heading"`
	Content    string          `gorm:"type:text;not null" json:"content"`
	Metadata   json.RawMessage `gorm:"type:jsonb;not null;default:'{}'" json:"metadata,omitempty"`
	CreatedAt  time.Time       `gorm:"not null" json:"created_at"`
}

func (KnowledgeChunk) TableName() string { return "knowledge_chunks" }

func (c *KnowledgeChunk) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if len(c.Metadata) == 0 {
		c.Metadata = json.RawMessage(`{}`)
	}
	return nil
}

// RetrievedChunk 表示单条 RAG 检索命中的知识块及其相似度得分。
type RetrievedChunk struct {
	ID         string  `json:"id"`
	DocumentID string  `json:"document_id"`
	Visibility string  `json:"visibility"`
	Heading    string  `json:"heading"`
	Content    string  `json:"content"`
	Score      float64 `json:"score"`
}
