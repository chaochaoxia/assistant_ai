package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/model"
	"assistant_ai/internal/repo"
	"go.uber.org/zap"
)

var (
	ErrSeasonNotFound = errors.New("season profile not found")
)

// SeasonService 管理大赛季版本配置（如 4.0 -> 5.0）的持久化、内存热缓存，并在切换时同步刷新
// PromptRegistry、Dictionary 与 AssetService，做到前后端与提示词零改代码热更新。
type SeasonService struct {
	repo    repo.SeasonRepository
	prompts *prompt.Registry
	dict    *guard.Dictionary
	assets  *AssetService
	log     *zap.Logger

	mu     sync.RWMutex
	active model.SeasonProfile
}

// NewSeasonService 创建赛季配置服务。
func NewSeasonService(
	seasonRepo repo.SeasonRepository,
	prompts *prompt.Registry,
	dict *guard.Dictionary,
	assets *AssetService,
	log *zap.Logger,
) *SeasonService {
	if log == nil {
		log = zap.L()
	}
	svc := &SeasonService{
		repo:    seasonRepo,
		prompts: prompts,
		dict:    dict,
		assets:  assets,
		log:     log,
		active:  model.DefaultSeasonProfile(),
	}
	svc.applyRuntime(svc.active)
	return svc
}

// Init 从数据库加载（或自动初始化默认 4.0）当前激活赛季配置并同步至运行期各模块。
func (s *SeasonService) Init(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	active, err := s.repo.EnsureSeed(ctx, model.DefaultSeasonProfile())
	if err != nil {
		// 兼容尚未执行 000007 迁移的场景：记录告警并回退内置 4.0 默认配置，不阻断服务启动
		s.log.Warn("load season profile from db failed; using built-in default 4.0 profile", zap.Error(err))
		s.applyRuntime(model.DefaultSeasonProfile())
		return err
	}
	s.setActive(*active)
	s.log.Info("active season profile loaded",
		zap.String("version", active.Version),
		zap.String("season_name", active.SeasonName),
		zap.String("app_title", active.AppTitle),
		zap.Int("mechanic_options", len(active.MechanicOptions)),
	)
	return nil
}

// GetActive 返回当前生效的赛季版本配置（优先读内存热缓存）。
func (s *SeasonService) GetActive(_ context.Context) model.SeasonProfile {
	if s == nil {
		return model.DefaultSeasonProfile()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.active
}

// List 返回全部赛季配置列表（激活版本排在最前）。
func (s *SeasonService) List(ctx context.Context) ([]model.SeasonProfile, error) {
	if s == nil || s.repo == nil {
		return []model.SeasonProfile{model.DefaultSeasonProfile()}, nil
	}
	return s.repo.List(ctx)
}

// Upsert 创建或更新指定大版本配置；若 activate=true 或目标本就是当前激活版本，则立即热生效。
func (s *SeasonService) Upsert(ctx context.Context, profile model.SeasonProfile, activate bool) (*model.SeasonProfile, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("season repository is not configured")
	}
	profile.Version = strings.TrimSpace(profile.Version)
	if profile.Version == "" {
		return nil, fmt.Errorf("version is required")
	}
	if len(profile.Version) > 32 {
		return nil, fmt.Errorf("version is too long (max 32 chars)")
	}
	profile.AppTitle = strings.TrimSpace(profile.AppTitle)
	if profile.AppTitle == "" {
		profile.AppTitle = "海克斯大乱斗 " + profile.Version + " AI 攻略助手"
	}
	profile.ChatTitle = strings.TrimSpace(profile.ChatTitle)
	if profile.ChatTitle == "" {
		profile.ChatTitle = "海克斯大乱斗 " + profile.Version + " 实战对话助手"
	}

	// 清洗空白机制项与空白文本
	cleanOpts := make([]model.SeasonMechanicOption, 0, len(profile.MechanicOptions))
	for _, opt := range profile.MechanicOptions {
		name := strings.TrimSpace(opt.Name)
		if name == "" {
			continue
		}
		cleanOpts = append(cleanOpts, model.SeasonMechanicOption{
			Name: name,
			Desc: strings.TrimSpace(opt.Desc),
		})
	}
	profile.MechanicOptions = cleanOpts

	cleanRemoved := make([]string, 0, len(profile.RemovedAugments))
	for _, r := range profile.RemovedAugments {
		if t := strings.TrimSpace(r); t != "" {
			cleanRemoved = append(cleanRemoved, t)
		}
	}
	profile.RemovedAugments = cleanRemoved

	cleanQuick := make([]string, 0, len(profile.QuickPrompts))
	for _, q := range profile.QuickPrompts {
		if t := strings.TrimSpace(q); t != "" {
			cleanQuick = append(cleanQuick, t)
		}
	}
	profile.QuickPrompts = cleanQuick

	saved, err := s.repo.Upsert(ctx, profile, activate)
	if err != nil {
		return nil, err
	}
	if saved.IsActive {
		s.setActive(*saved)
		s.log.Info("season profile updated and hot-applied",
			zap.String("version", saved.Version),
			zap.String("season_name", saved.SeasonName),
			zap.String("app_title", saved.AppTitle),
		)
	}
	return saved, nil
}

// Activate 切换当前全站激活的大版本配置并立即热刷新 Prompt、词典与前端资源字典。
func (s *SeasonService) Activate(ctx context.Context, version string) (*model.SeasonProfile, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("season repository is not configured")
	}
	version = strings.TrimSpace(version)
	if version == "" {
		return nil, fmt.Errorf("version is required")
	}
	saved, err := s.repo.Activate(ctx, version)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return nil, ErrSeasonNotFound
		}
		return nil, err
	}
	s.setActive(*saved)
	s.log.Info("active season profile switched",
		zap.String("version", saved.Version),
		zap.String("season_name", saved.SeasonName),
		zap.String("app_title", saved.AppTitle),
	)
	return saved, nil
}

func (s *SeasonService) setActive(profile model.SeasonProfile) {
	s.mu.Lock()
	s.active = profile
	s.mu.Unlock()
	s.applyRuntime(profile)
}

func (s *SeasonService) applyRuntime(profile model.SeasonProfile) {
	if s.prompts != nil {
		s.prompts.SetSeasonContext(prompt.SeasonContext{
			Version:         profile.Version,
			SeasonName:      profile.SeasonName,
			SeasonLabel:     profile.Label(),
			MechanicLabel:   profile.MechanicLabel,
			MechanicDesc:    profile.MechanicDesc,
			RemovedAugments: strings.Join(profile.RemovedAugments, "、"),
			ExtraRules:      profile.ExtraRules,
		})
	}
	if s.dict != nil {
		names := make([]string, 0, len(profile.MechanicOptions))
		for _, opt := range profile.MechanicOptions {
			names = append(names, opt.Name)
		}
		s.dict.SetBands(profile.MechanicAliases, names)
	}
	if s.assets != nil {
		bands := make([]BandAsset, 0, len(profile.MechanicOptions))
		for _, opt := range profile.MechanicOptions {
			bands = append(bands, BandAsset{Name: opt.Name, Desc: opt.Desc})
		}
		s.assets.SetBands(bands)
	}
}
