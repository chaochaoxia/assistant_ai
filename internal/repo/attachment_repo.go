package repo

import (
	"context"
	"errors"
	"time"

	"assistant_ai/internal/model"
	"gorm.io/gorm"
)

// AttachmentRepository 定义按 user_id 强隔离的附件持久化接口。
type AttachmentRepository interface {
	Create(ctx context.Context, att *model.Attachment) error
	FindByID(ctx context.Context, userID, id string) (*model.Attachment, error)
	FindByIDs(ctx context.Context, userID string, ids []string) ([]model.Attachment, error)
	ListExpired(ctx context.Context, before time.Time, limit int) ([]model.Attachment, error)
	DeleteByIDs(ctx context.Context, ids []string) error
}

type gormAttachmentRepo struct {
	db *gorm.DB
}

// NewAttachmentRepository 创建基于 GORM 的附件仓库。
func NewAttachmentRepository(db *gorm.DB) AttachmentRepository {
	return &gormAttachmentRepo{db: db}
}

func (r *gormAttachmentRepo) Create(ctx context.Context, att *model.Attachment) error {
	return r.db.WithContext(ctx).Create(att).Error
}

func (r *gormAttachmentRepo) FindByID(ctx context.Context, userID, id string) (*model.Attachment, error) {
	var att model.Attachment
	err := r.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		First(&att).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &att, nil
}

func (r *gormAttachmentRepo) FindByIDs(ctx context.Context, userID string, ids []string) ([]model.Attachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var list []model.Attachment
	if err := r.db.WithContext(ctx).
		Where("user_id = ? AND id IN ?", userID, ids).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *gormAttachmentRepo) ListExpired(ctx context.Context, before time.Time, limit int) ([]model.Attachment, error) {
	if limit <= 0 {
		limit = 100
	}
	var list []model.Attachment
	if err := r.db.WithContext(ctx).
		Where("created_at < ?", before).
		Order("created_at ASC").
		Limit(limit).
		Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *gormAttachmentRepo) DeleteByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).
		Where("id IN ?", ids).
		Delete(&model.Attachment{}).Error
}
