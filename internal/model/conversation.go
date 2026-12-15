package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	SceneChat          = "chat"
	SceneChampionGuide = "champion_guide"
	SceneAugmentPick   = "augment_pick"

	DefaultConversationTitle = "新对话"
)

// Conversation 对应 conversations 表，按 user_id 实现多用户强隔离。
type Conversation struct {
	ID        string          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID    string          `gorm:"type:uuid;not null;index:idx_conversations_user_updated" json:"user_id"`
	Title     string          `gorm:"type:varchar(128);not null;default:'新对话'" json:"title"`
	Scene     string          `gorm:"type:varchar(32);not null;default:'chat'" json:"scene"`
	Champion  string          `gorm:"type:varchar(64);not null;default:''" json:"champion"`
	Metadata  json.RawMessage `gorm:"type:jsonb;not null;default:'{}'" json:"metadata"`
	CreatedAt time.Time       `gorm:"not null" json:"created_at"`
	UpdatedAt time.Time       `gorm:"not null;index:idx_conversations_user_updated" json:"updated_at"`
	DeletedAt gorm.DeletedAt  `gorm:"index" json:"-"`
}

func (Conversation) TableName() string { return "conversations" }

func (c *Conversation) BeforeCreate(_ *gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Title == "" {
		c.Title = DefaultConversationTitle
	}
	if c.Scene == "" {
		c.Scene = SceneChat
	}
	if len(c.Metadata) == 0 {
		c.Metadata = json.RawMessage(`{}`)
	}
	return nil
}
