package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/mcpserver/arammayhem"
)

const catalogMemCacheTTL = 10 * time.Minute

// AssetCatalog 供前端一次性拉取并缓存的英雄头像、海克斯图标、装备图标与 4.0 乐队字典。
type AssetCatalog struct {
	Patch     string          `json:"patch"`
	Champions []ChampionAsset `json:"champions"`
	Augments  []AugmentAsset  `json:"augments"`
	Items     []ItemAsset     `json:"items"`
	Bands     []BandAsset     `json:"bands"`
}

type ChampionAsset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	FullName string   `json:"full_name"`
	EnName   string   `json:"en_name"`
	Tier     string   `json:"tier"`
	WinRate  string   `json:"win_rate"`
	Icon     string   `json:"icon"`
	Aliases  []string `json:"aliases,omitempty"`
}

type AugmentAsset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	EnName      string `json:"en_name"`
	Rarity      string `json:"rarity"`    // prismatic | gold | silver
	RarityZh    string `json:"rarity_zh"` // 棱彩 | 黄金 | 白银
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

type ItemAsset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	EnName string `json:"en_name"`
	Icon   string `json:"icon"`
}

type BandAsset struct {
	Name string `json:"name"`
	Desc string `json:"desc"`
}

// AssetService 从 arammayhem 索引（优先命中 Redis）构建前端图文渲染所需的全量图标字典。
type AssetService struct {
	client  *arammayhem.Client
	baseURL string
	dict    *guard.Dictionary

	mu       sync.RWMutex
	cached   *AssetCatalog
	cachedAt time.Time
	bands    []BandAsset
}

// NewAssetService 创建资源图标字典服务。
func NewAssetService(client *arammayhem.Client, baseURL string, dict *guard.Dictionary) *AssetService {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://arammayhem.com"
	}
	return &AssetService{
		client:  client,
		baseURL: baseURL,
		dict:    dict,
		bands:   defaultBands(),
	}
}

// SetBands 热更新当前激活赛季的专属机制/乐队选项（同步刷新内存缓存，零重启生效）。
func (s *AssetService) SetBands(bands []BandAsset) {
	if s == nil {
		return
	}
	copied := make([]BandAsset, len(bands))
	copy(copied, bands)
	s.mu.Lock()
	s.bands = copied
	if s.cached != nil {
		updated := *s.cached
		updated.Bands = copied
		s.cached = &updated
	}
	s.mu.Unlock()
}

func (s *AssetService) currentBands() []BandAsset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	copied := make([]BandAsset, len(s.bands))
	copy(copied, s.bands)
	return copied
}

// GetCatalog 返回规范化后的全量英雄头像、海克斯图标与装备图标映射（带 10 分钟内存缓存 + Redis 底层缓存）。
func (s *AssetService) GetCatalog(ctx context.Context) (*AssetCatalog, error) {
	if s == nil || s.client == nil {
		return &AssetCatalog{Bands: defaultBands()}, nil
	}

	s.mu.RLock()
	if s.cached != nil && time.Since(s.cachedAt) < catalogMemCacheTTL {
		out := s.cached
		s.mu.RUnlock()
		return out, nil
	}
	s.mu.RUnlock()

	idx, err := s.client.GetSearchIndex(ctx)
	if err != nil {
		// 若远端拉取失败但有旧内存缓存，优先降级返回旧缓存
		s.mu.RLock()
		fallback := s.cached
		s.mu.RUnlock()
		if fallback != nil {
			return fallback, nil
		}
		return nil, err
	}

	catalog := s.buildCatalog(idx)
	if s.dict != nil && len(catalog.Champions) > 0 {
		merge := make(map[string]string, len(catalog.Champions)*4)
		for _, ch := range catalog.Champions {
			std := ch.FullName
			if std == "" {
				std = ch.Name
			}
			for _, alias := range ch.Aliases {
				merge[alias] = std
			}
		}
		s.dict.MergeChampions(merge)
	}
	s.mu.Lock()
	s.cached = catalog
	s.cachedAt = time.Now()
	s.mu.Unlock()
	return catalog, nil
}

func (s *AssetService) buildCatalog(idx *arammayhem.SearchIndex) *AssetCatalog {
	// 反向聚合 configs/lol_dictionary.yaml 中的英雄别名（同时按全称与简称建索引，兼容称号变更如 审判天使/正义天使·凯尔）
	aliasesByStd := make(map[string][]string)
	if s.dict != nil {
		for alias, std := range s.dict.Champions {
			std = strings.TrimSpace(std)
			if std == "" {
				continue
			}
			aliasesByStd[std] = append(aliasesByStd[std], alias)
			if idxDot := strings.LastIndex(std, "·"); idxDot >= 0 {
				short := strings.TrimSpace(std[idxDot+len("·"):])
				if short != "" && short != std {
					aliasesByStd[short] = append(aliasesByStd[short], alias)
				}
			}
		}
	}

	champions := make([]ChampionAsset, 0, len(idx.Champions))
	for _, ch := range idx.Champions {
		// arammayhem 中文索引中 Name.ZhCN 为称号（如“虚空之女”），Title.ZhCN 为英雄名（如“卡莎”）
		shortName := strings.TrimSpace(ch.Title.ZhCN)
		title := strings.TrimSpace(ch.Name.ZhCN)
		if shortName == "" {
			shortName = title
			title = ""
		}
		fullName := shortName
		if title != "" && title != shortName {
			fullName = title + "·" + shortName
		}

		aliasSet := make(map[string]struct{})
		var aliases []string
		addAlias := func(a string) {
			a = strings.TrimSpace(a)
			if a == "" {
				return
			}
			key := strings.ToLower(a)
			if _, ok := aliasSet[key]; !ok {
				aliasSet[key] = struct{}{}
				aliases = append(aliases, a)
			}
		}
		addAlias(shortName)
		addAlias(title)
		addAlias(fullName)
		addAlias(ch.Name.EN)
		addAlias(ch.ID)
		for _, a := range aliasesByStd[fullName] {
			addAlias(a)
		}
		for _, a := range aliasesByStd[shortName] {
			addAlias(a)
		}

		champions = append(champions, ChampionAsset{
			ID:       ch.ID,
			Name:     shortName,
			Title:    title,
			FullName: fullName,
			EnName:   ch.Name.EN,
			Tier:     ch.Tier,
			WinRate:  ch.WinRate,
			Icon:     s.resolveIconURL(ch.Icon),
			Aliases:  aliases,
		})
	}

	augments := make([]AugmentAsset, 0, len(idx.Augments))
	for _, a := range idx.Augments {
		name := strings.TrimSpace(a.Name.ZhCN)
		if name == "" {
			name = strings.TrimSpace(a.Name.EN)
		}
		augments = append(augments, AugmentAsset{
			ID:          a.ID,
			Name:        name,
			EnName:      a.Name.EN,
			Rarity:      strings.ToLower(strings.TrimSpace(a.Rarity)),
			RarityZh:    rarityZhLabel(a.Rarity),
			Description: arammayhem.CleanMarkup(a.Description.ZhCN),
			Icon:        s.resolveIconURL(a.Icon),
		})
	}

	items := make([]ItemAsset, 0, len(idx.Items))
	for _, it := range idx.Items {
		name := strings.TrimSpace(it.Name.ZhCN)
		if name == "" {
			name = strings.TrimSpace(it.Name.EN)
		}
		items = append(items, ItemAsset{
			ID:     it.ID,
			Name:   name,
			EnName: it.Name.EN,
			Icon:   s.resolveIconURL(it.Icon),
		})
	}

	return &AssetCatalog{
		Patch:     idx.Patch,
		Champions: champions,
		Augments:  augments,
		Items:     items,
		Bands:     s.currentBands(),
	}
}

func (s *AssetService) resolveIconURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	if strings.HasPrefix(raw, "/") {
		return s.baseURL + raw
	}
	return s.baseURL + "/" + raw
}

func rarityZhLabel(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "prismatic":
		return "棱彩"
	case "gold":
		return "黄金"
	case "silver":
		return "白银"
	default:
		return r
	}
}

func defaultBands() []BandAsset {
	return []BandAsset{
		{Name: "K/DA", Desc: "抢卡与高频刷新乐队"},
		{Name: "真实伤害", Desc: "锻造器与属性成长乐队"},
		{Name: "五杀摇滚", Desc: "单技能极效强化乐队"},
		{Name: "命令行", Desc: "海克斯升阶与质变乐队"},
		{Name: "太空律动", Desc: "开局经济与滚雪球乐队"},
		{Name: "心之钢", Desc: "心之钢贴纸叠层乐队"},
		{Name: "咖啡甜心", Desc: "血包续航与移速乐队"},
		{Name: "小蜜蜂", Desc: "蜂蜜召唤与弹射乐队"},
	}
}
