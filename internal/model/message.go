package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
)

// Message 对应 messages 表，记录多轮对话内容及可选的结构化 JSON 结果。
type Message struct {
	ID               string          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ConversationID   string          `gorm:"type:uuid;not null;index:idx_messages_conv_created;index:idx_messages_user_conv" json:"conversation_id"`
	UserID           string          `gorm:"type:uuid;not null;index:idx_messages_user_conv" json:"user_id"`
	Role             string          `gorm:"type:varchar(16);not null" json:"role"`
	Content          string          `gorm:"type:text;not null" json:"content"`
	Attachments      json.RawMessage `gorm:"type:jsonb;not null;default:'[]'" json:"attachments,omitempty"`
	StructuredData   json.RawMessage `gorm:"type:jsonb" json:"structured_data,omitempty"`
	Model            string          `gorm:"type:varchar(64);not null;default:''" json:"model,omitempty"`
	PromptTokens     int             `gorm:"not null;default:0" json:"prompt_tokens,omitempty"`
	CompletionTokens int             `gorm:"not null;default:0" json:"completion_tokens,omitempty"`
	TotalTokens      int             `gorm:"not null;default:0" json:"total_tokens,omitempty"`
	CreatedAt        time.Time       `gorm:"not null;index:idx_messages_conv_created" json:"created_at"`
}

func (Message) TableName() string { return "messages" }

func (m *Message) BeforeCreate(_ *gorm.DB) error {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	if len(m.Attachments) == 0 {
		m.Attachments = json.RawMessage(`[]`)
	}
	return nil
}
