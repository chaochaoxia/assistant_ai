package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"gorm.io/gorm"
)

// ConversationRepository 定义按 user_id（游客额外按 metadata->>'guest_key'）强隔离的会话与消息持久化接口。
type ConversationRepository interface {
	CreateConversation(ctx context.Context, conv *model.Conversation) error
	CountConversations(ctx context.Context, userID string) (int64, error)
	GetConversation(ctx context.Context, userID, convID string) (*model.Conversation, error)
	ListConversations(ctx context.Context, userID string, limit, offset int) ([]model.Conversation, int64, error)
	UpdateConversation(ctx context.Context, userID, convID string, updates map[string]any) error
	DeleteConversation(ctx context.Context, userID, convID string) error

	CreateMessage(ctx context.Context, msg *model.Message) error
	ListMessages(ctx context.Context, userID, convID string, limit int) ([]model.Message, error)
}

type gormConversationRepo struct {
	db *gorm.DB
}

// NewConversationRepository 创建基于 GORM 的会话仓库。
func NewConversationRepository(db *gorm.DB) ConversationRepository {
	return &gormConversationRepo{db: db}
}

func (r *gormConversationRepo) CreateConversation(ctx context.Context, conv *model.Conversation) error {
	return r.db.WithContext(ctx).Create(conv).Error
}

func (r *gormConversationRepo) scopeConversationOwner(ctx context.Context, q *gorm.DB, userID string) *gorm.DB {
	q = q.Where("user_id = ?", userID)
	if gk := strings.TrimSpace(logger.GuestKeyFromContext(ctx)); gk != "" {
		q = q.Where("metadata->>'guest_key' = ?", gk)
	}
	return q
}

func (r *gormConversationRepo) CountConversations(ctx context.Context, userID string) (int64, error) {
	var total int64
	q := r.scopeConversationOwner(ctx, r.db.WithContext(ctx).Model(&model.Conversation{}), userID)
	if err := q.Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func (r *gormConversationRepo) GetConversation(ctx context.Context, userID, convID string) (*model.Conversation, error) {
	var conv model.Conversation
	q := r.scopeConversationOwner(ctx, r.db.WithContext(ctx).Where("id = ?", convID), userID)
	err := q.First(&conv).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &conv, nil
}

func (r *gormConversationRepo) ListConversations(ctx context.Context, userID string, limit, offset int) ([]model.Conversation, int64, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	var total int64
	base := r.scopeConversationOwner(ctx, r.db.WithContext(ctx).Model(&model.Conversation{}), userID)
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var list []model.Conversation
	if err := base.Order("updated_at DESC").Limit(limit).Offset(offset).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *gormConversationRepo) UpdateConversation(ctx context.Context, userID, convID string, updates map[string]any) error {
	if len(updates) == 0 {
		return nil
	}
	updates["updated_at"] = time.Now()
	q := r.scopeConversationOwner(ctx, r.db.WithContext(ctx).Model(&model.Conversation{}).Where("id = ?", convID), userID)
	res := q.Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormConversationRepo) DeleteConversation(ctx context.Context, userID, convID string) error {
	q := r.scopeConversationOwner(ctx, r.db.WithContext(ctx).Where("id = ?", convID), userID)
	res := q.Delete(&model.Conversation{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormConversationRepo) CreateMessage(ctx context.Context, msg *model.Message) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(msg).Error; err != nil {
			return err
		}
		return tx.Model(&model.Conversation{}).
			Where("id = ? AND user_id = ?", msg.ConversationID, msg.UserID).
			Update("updated_at", time.Now()).Error
	})
}

func (r *gormConversationRepo) ListMessages(ctx context.Context, userID, convID string, limit int) ([]model.Message, error) {
	if _, err := r.GetConversation(ctx, userID, convID); err != nil {
		return nil, err
	}

	var msgs []model.Message
	q := r.db.WithContext(ctx).Where("conversation_id = ? AND user_id = ?", convID, userID)

	// limit > 0 时先按倒序取最近 N 条，再翻转为正序（用于多轮记忆窗口）
	if limit > 0 {
		if err := q.Order("created_at DESC").Limit(limit).Find(&msgs).Error; err != nil {
			return nil, err
		}
		for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
			msgs[i], msgs[j] = msgs[j], msgs[i]
		}
		return msgs, nil
	}

	if err := q.Order("created_at ASC").Find(&msgs).Error; err != nil {
		return nil, err
	}
	return msgs, nil
}
