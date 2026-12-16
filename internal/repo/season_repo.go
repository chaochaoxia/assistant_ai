package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"assistant_ai/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SeasonRepository 负责大赛季版本配置的持久化与激活切换。
type SeasonRepository interface {
	GetActive(ctx context.Context) (*model.SeasonProfile, error)
	GetByVersion(ctx context.Context, version string) (*model.SeasonProfile, error)
	List(ctx context.Context) ([]model.SeasonProfile, error)
	Upsert(ctx context.Context, profile model.SeasonProfile, activate bool) (*model.SeasonProfile, error)
	Activate(ctx context.Context, version string) (*model.SeasonProfile, error)
	EnsureSeed(ctx context.Context, fallback model.SeasonProfile) (*model.SeasonProfile, error)
}

type gormSeasonRepository struct {
	db *gorm.DB
}

// NewSeasonRepository 创建基于 GORM 的赛季配置仓储。
func NewSeasonRepository(db *gorm.DB) SeasonRepository {
	return &gormSeasonRepository{db: db}
}

func (r *gormSeasonRepository) GetActive(ctx context.Context) (*model.SeasonProfile, error) {
	var row model.SeasonProfileRow
	err := r.db.WithContext(ctx).Where("is_active = ?", true).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p := row.ToProfile()
	return &p, nil
}

func (r *gormSeasonRepository) GetByVersion(ctx context.Context, version string) (*model.SeasonProfile, error) {
	version = strings.TrimSpace(version)
	var row model.SeasonProfileRow
	err := r.db.WithContext(ctx).Where("version = ?", version).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p := row.ToProfile()
	return &p, nil
}

func (r *gormSeasonRepository) List(ctx context.Context) ([]model.SeasonProfile, error) {
	var rows []model.SeasonProfileRow
	if err := r.db.WithContext(ctx).
		Order("is_active DESC, updated_at DESC, version DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.SeasonProfile, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ToProfile())
	}
	return out, nil
}

func (r *gormSeasonRepository) Upsert(ctx context.Context, profile model.SeasonProfile, activate bool) (*model.SeasonProfile, error) {
	row := profile.ToRow()
	row.UpdatedAt = time.Now()

	var saved model.SeasonProfileRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if activate {
			if err := tx.Model(&model.SeasonProfileRow{}).
				Where("is_active = ? AND version <> ?", true, row.Version).
				Update("is_active", false).Error; err != nil {
				return err
			}
			row.IsActive = true
		} else {
			// 若原本就是激活版本，保持激活状态
			var existing model.SeasonProfileRow
			if err := tx.Select("is_active").Where("version = ?", row.Version).First(&existing).Error; err == nil {
				row.IsActive = existing.IsActive
			}
		}

		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "version"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"season_name",
				"app_title",
				"chat_title",
				"mechanic_label",
				"mechanic_desc",
				"mechanic_options",
				"mechanic_aliases",
				"removed_augments",
				"extra_rules",
				"quick_prompts",
				"is_active",
				"updated_at",
			}),
		}).Create(&row).Error; err != nil {
			return err
		}
		return tx.Where("version = ?", row.Version).First(&saved).Error
	})
	if err != nil {
		return nil, err
	}
	p := saved.ToProfile()
	return &p, nil
}

func (r *gormSeasonRepository) Activate(ctx context.Context, version string) (*model.SeasonProfile, error) {
	version = strings.TrimSpace(version)
	var saved model.SeasonProfileRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var target model.SeasonProfileRow
		if err := tx.Where("version = ?", version).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.Model(&model.SeasonProfileRow{}).
			Where("is_active = ? AND version <> ?", true, version).
			Update("is_active", false).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.SeasonProfileRow{}).
			Where("version = ?", version).
			Updates(map[string]any{"is_active": true, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		return tx.Where("version = ?", version).First(&saved).Error
	})
	if err != nil {
		return nil, err
	}
	p := saved.ToProfile()
	return &p, nil
}

func (r *gormSeasonRepository) EnsureSeed(ctx context.Context, fallback model.SeasonProfile) (*model.SeasonProfile, error) {
	active, err := r.GetActive(ctx)
	if err == nil && active != nil {
		return active, nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	// 表里无激活赛季：若存在任意赛季则激活最新一条，否则写入兜底默认 4.0 配置
	list, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(list) > 0 {
		return r.Activate(ctx, list[0].Version)
	}
	return r.Upsert(ctx, fallback, true)
}
