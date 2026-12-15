package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Attachment 对应 attachments 表，按 user_id 强隔离存储用户上传的图片元信息。
type Attachment struct {
	ID         string    `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID     string    `gorm:"type:uuid;not null;index:idx_attachments_user_created" json:"user_id"`
	FileName   string    `gorm:"type:varchar(255);not null;default:''" json:"file_name"`
	MimeType   string    `gorm:"type:varchar(64);not null" json:"mime_type"`
	SizeBytes  int64     `gorm:"not null;default:0" json:"size_bytes"`
	StorageKey string    `gorm:"type:varchar(512);not null" json:"-"`
	SHA256     string    `gorm:"type:varchar(64);not null;default:''" json:"sha256,omitempty"`
	CreatedAt  time.Time `gorm:"not null;index:idx_attachments_user_created" json:"created_at"`
}

func (Attachment) TableName() string { return "attachments" }

func (a *Attachment) BeforeCreate(_ *gorm.DB) error {
	if a.ID == "" {
		a.ID = uuid.NewString()
	}
	return nil
}

// MessageAttachmentRef 保存在 messages.attachments JSONB 中的轻量附件引用。
type MessageAttachmentRef struct {
	ID       string `json:"id"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
}
