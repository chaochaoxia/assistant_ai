package arammayhem

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/pkg/cache"
	"go.uber.org/zap"
)

const (
	redisKeyLatestPatch = "arammayhem:latest_patch"
)

// Client 封装对 arammayhem.com 的只读抓取、解析与按 patch 分区的 Redis TTL 缓存。
type Client struct {
	baseURL    string
	httpClient *http.Client
	cache      *cache.RedisCache
	dict       *guard.Dictionary
	patchTTL   time.Duration
	dataTTL    time.Duration
	log        *zap.Logger
}

// NewClient 创建 arammayhem.com 数据客户端。
func NewClient(
	baseURL string,
	redisCache *cache.RedisCache,
	dict *guard.Dictionary,
	patchTTL, dataTTL, timeout time.Duration,
	log *zap.Logger,
) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "https://arammayhem.com"
	}
	if patchTTL <= 0 {
		patchTTL = 30 * time.Minute
	}
	if dataTTL <= 0 {
		dataTTL = 12 * time.Hour
	}
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	if log == nil {
		log = zap.L()
	}
	return &Client{
		baseURL:    baseURL,
		httpClient: &http.Client{Timeout: timeout},
		cache:      redisCache,
		dict:       dict,
		patchTTL:   patchTTL,
		dataTTL:    dataTTL,
		log:        log,
	}
}

// SetHTTPClient 替换底层 HTTP 客户端（主要用于单元测试注入离线 RoundTripper）。
func (c *Client) SetHTTPClient(cli *http.Client) {
	if cli != nil {
		c.httpClient = cli
	}
}

// GetLatestPatch 返回当前线上版本号（优先读 Redis 缓存，过期则请求 search-index 探测并更新缓存）。
func (c *Client) GetLatestPatch(ctx context.Context) (*PatchResult, error) {
	idx, err := c.GetSearchIndex(ctx)
	if err != nil {
		return nil, err
	}
	return &PatchResult{
		Patch:          idx.Patch,
		TotalChampions: len(idx.Champions),
		TotalAugments:  len(idx.Augments),
		SourceURL:      c.baseURL + "/search-index/zh-cn.json",
	}, nil
}

// GetSearchIndex 读取全站中文索引（按 patch 分区存 Redis）。
func (c *Client) GetSearchIndex(ctx context.Context) (*SearchIndex, error) {
	if patch, hit, err := c.cache.GetString(ctx, redisKeyLatestPatch); err == nil && hit && patch != "" {
		if idx, idxHit, idxErr := cache.GetJSON[SearchIndex](ctx, c.cache, c.indexCacheKey(patch)); idxErr == nil && idxHit && idx != nil {
			return idx, nil
		}
	}

	raw, err := c.httpGet(ctx, c.baseURL+"/search-index/zh-cn.json")
	if err != nil {
		return nil, fmt.Errorf("fetch search index failed: %w", err)
	}
	var idx SearchIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, fmt.Errorf("unmarshal search index failed: %w", err)
	}
	if idx.Patch == "" {
		idx.Patch = "unknown"
	}

	_ = c.cache.SetString(ctx, redisKeyLatestPatch, idx.Patch, c.patchTTL)
	_ = cache.SetJSON(ctx, c.cache, c.indexCacheKey(idx.Patch), &idx, c.dataTTL)
	c.log.Info("arammayhem search index refreshed",
		zap.String("patch", idx.Patch),
		zap.Int("champions", len(idx.Champions)),
		zap.Int("augments", len(idx.Augments)),
	)
	return &idx, nil
}

// GetComboIndex 读取全站 437 套海克斯联动组合（按 patch 分区存 Redis）。
func (c *Client) GetComboIndex(ctx context.Context, patch string) (*ComboIndexData, error) {
	if patch == "" {
		idx, err := c.GetSearchIndex(ctx)
		if err != nil {
			return nil, err
		}
		patch = idx.Patch
	}

	key := c.comboCacheKey(patch)
	if cached, hit, err := cache.GetJSON[ComboIndexData](ctx, c.cache, key); err == nil && hit && cached != nil {
		return cached, nil
	}

	raw, err := c.httpGet(ctx, c.baseURL+"/zh-cn/combo-index-data.json")
	if err != nil {
		return nil, fmt.Errorf("fetch combo index failed: %w", err)
	}
	var data ComboIndexData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("unmarshal combo index failed: %w", err)
	}

	_ = cache.SetJSON(ctx, c.cache, key, &data, c.dataTTL)
	return &data, nil
}

// GetChampionTierList 查询英雄强度梯队榜（可按梯队如 S+/S/A 筛选，默认 Top 20）。
func (c *Client) GetChampionTierList(ctx context.Context, tierFilter string, limit int) (*TierListResult, error) {
	idx, err := c.GetSearchIndex(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	tierFilter = strings.ToUpper(strings.TrimSpace(tierFilter))

	var items []TierListEntry
	for i, ch := range idx.Champions {
		if tierFilter != "" && strings.ToUpper(ch.Tier) != tierFilter {
			continue
		}
		items = append(items, TierListEntry{
			Rank:         i + 1,
			ChampionID:   ch.ID,
			ChampionName: ch.Name.ZhCN,
			Title:        ch.Title.ZhCN,
			Tier:         ch.Tier,
			WinRate:      ch.WinRate,
		})
		if len(items) >= limit {
			break
		}
	}

	return &TierListResult{
		Patch:     idx.Patch,
		Total:     len(items),
		Items:     items,
		SourceURL: c.baseURL + "/zh-cn/tier-list/",
	}, nil
}

// GetChampionBuild 查询单个英雄的最新版本胜率、分位阶海克斯推荐、装备与联动组合（带按 patch 分区的 Redis 缓存）。
func (c *Client) GetChampionBuild(ctx context.Context, championQuery string) (*ChampionBuildResult, error) {
	idx, err := c.GetSearchIndex(ctx)
	if err != nil {
		return nil, err
	}
	champ, ok := c.resolveChampion(idx, championQuery)
	if !ok {
		return nil, fmt.Errorf("champion %q not found in arammayhem index (patch %s)", championQuery, idx.Patch)
	}

	slug := strings.ToLower(champ.ID)
	cacheKey := c.buildCacheKey(idx.Patch, slug)
	if cached, hit, err := cache.GetJSON[ChampionBuildResult](ctx, c.cache, cacheKey); err == nil && hit && cached != nil {
		return cached, nil
	}

	pageURL := fmt.Sprintf("%s/zh-cn/build/%s/", c.baseURL, slug)
	rawHTML, err := c.httpGet(ctx, pageURL)
	if err != nil {
		return nil, fmt.Errorf("fetch champion build page %s failed: %w", pageURL, err)
	}

	augDescByName := make(map[string]string, len(idx.Augments))
	augNameByID := make(map[string]string, len(idx.Augments))
	for _, a := range idx.Augments {
		desc := CleanMarkup(a.Description.ZhCN)
		augDescByName[a.Name.ZhCN] = desc
		augNameByID[strings.ToLower(a.ID)] = a.Name.ZhCN
	}

	res := &ChampionBuildResult{
		Patch:        idx.Patch,
		ChampionID:   champ.ID,
		ChampionName: champ.Name.ZhCN,
		Title:        champ.Title.ZhCN,
		Tier:         champ.Tier,
		WinRate:      champ.WinRate,
		SourceURL:    pageURL,
	}
	ParseChampionBuildHTML(string(rawHTML), res, augDescByName)

	// 合并该英雄的精选组合（来自 search-index + combo-index-data）
	comboData, comboErr := c.GetComboIndex(ctx, idx.Patch)
	res.Combos = collectChampionCombos(idx, comboData, comboErr == nil, champ, augNameByID, 8)

	_ = cache.SetJSON(ctx, c.cache, cacheKey, res, c.dataTTL)
	return res, nil
}

// SearchAugmentCombos 按英雄、海克斯名称或类型（神级/强力/娱乐/黑科技/陷阱）检索海克斯联动组合。
func (c *Client) SearchAugmentCombos(ctx context.Context, championQuery, augmentQuery, comboType string, limit int) (*ComboSearchResult, error) {
	idx, err := c.GetSearchIndex(ctx)
	if err != nil {
		return nil, err
	}
	comboData, err := c.GetComboIndex(ctx, idx.Patch)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}

	var targetChampID string
	if strings.TrimSpace(championQuery) != "" {
		if ch, ok := c.resolveChampion(idx, championQuery); ok {
			targetChampID = strings.ToLower(ch.ID)
		}
	}

	champNameByID := make(map[string]string, len(idx.Champions))
	for _, ch := range idx.Champions {
		champNameByID[strings.ToLower(ch.ID)] = formatFullChampName(ch)
	}
	augNameByID := make(map[string]string, len(idx.Augments))
	for _, a := range idx.Augments {
		augNameByID[strings.ToLower(a.ID)] = a.Name.ZhCN
	}

	augFilter := strings.ToLower(strings.TrimSpace(augmentQuery))
	typeFilter := strings.ToLower(strings.TrimSpace(comboType))

	var items []ChampionComboView
	for _, card := range comboData.Cards {
		cid := strings.ToLower(card.ChampionID)
		if targetChampID != "" && cid != targetChampID {
			continue
		}

		augName := augNameByID[strings.ToLower(card.AugmentID)]
		if augName == "" {
			augName = card.AugmentID
		}
		if augFilter != "" &&
			!strings.Contains(strings.ToLower(augName), augFilter) &&
			!strings.Contains(strings.ToLower(card.AugmentID), augFilter) &&
			!strings.Contains(strings.ToLower(card.Description), augFilter) {
			continue
		}

		var typeLabels []string
		typeMatched := typeFilter == ""
		for _, t := range card.Types {
			lbl := comboData.TypeLabels[t]
			if lbl == "" {
				lbl = t
			}
			typeLabels = append(typeLabels, lbl)
			if !typeMatched && (strings.Contains(strings.ToLower(t), typeFilter) || strings.Contains(strings.ToLower(lbl), typeFilter)) {
				typeMatched = true
			}
		}
		if !typeMatched {
			continue
		}

		cName := champNameByID[cid]
		if cName == "" {
			cName = card.ChampionID
		}
		items = append(items, ChampionComboView{
			ChampionName: cName,
			ChampionID:   card.ChampionID,
			Augments:     []string{augName},
			Tier:         card.Tier,
			Types:        typeLabels,
			Description:  strings.TrimSpace(card.Description),
		})
		if len(items) >= limit {
			break
		}
	}

	return &ComboSearchResult{
		Patch:     idx.Patch,
		Total:     len(items),
		Items:     items,
		SourceURL: c.baseURL + "/zh-cn/combo/",
	}, nil
}

// SearchAugments 查询指定海克斯名称（支持传三选一列表）或按位阶筛选海克斯详细说明。
func (c *Client) SearchAugments(ctx context.Context, names []string, rarity string, limit int) (*AugmentSearchResult, error) {
	idx, err := c.GetSearchIndex(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 15
	}

	rarityFilter := normalizeRarityFilter(rarity)
	var cleanNames []string
	for _, n := range names {
		if t := strings.ToLower(strings.TrimSpace(n)); t != "" {
			cleanNames = append(cleanNames, t)
		}
	}

	var items []AugmentDetailView
	for _, a := range idx.Augments {
		if rarityFilter != "" && strings.ToLower(a.Rarity) != rarityFilter {
			continue
		}
		if len(cleanNames) > 0 {
			matched := false
			zh := strings.ToLower(a.Name.ZhCN)
			en := strings.ToLower(a.Name.EN)
			id := strings.ToLower(a.ID)
			for _, q := range cleanNames {
				if strings.Contains(zh, q) || strings.Contains(en, q) || strings.Contains(id, q) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		items = append(items, AugmentDetailView{
			ID:          a.ID,
			Name:        a.Name.ZhCN,
			EnglishName: a.Name.EN,
			Rarity:      rarityToZh(a.Rarity),
			Description: CleanMarkup(a.Description.ZhCN),
		})
		if len(items) >= limit {
			break
		}
	}

	return &AugmentSearchResult{
		Patch:     idx.Patch,
		Total:     len(items),
		Items:     items,
		SourceURL: c.baseURL + "/zh-cn/augments/",
	}, nil
}

func (c *Client) resolveChampion(idx *SearchIndex, raw string) (*ChampionIndexItem, bool) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return nil, false
	}

	candidates := []string{q}
	if c.dict != nil {
		if norm := c.dict.NormalizeChampion(q); norm != "" && norm != q {
			candidates = append(candidates, norm)
			if parts := strings.Split(norm, "·"); len(parts) == 2 {
				candidates = append(candidates, strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
			}
		}
	}
	if parts := strings.Split(q, "·"); len(parts) == 2 {
		candidates = append(candidates, strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
	}

	// 精确匹配优先
	for _, cand := range candidates {
		lc := strings.ToLower(cand)
		for i := range idx.Champions {
			ch := &idx.Champions[i]
			if strings.ToLower(ch.ID) == lc ||
				strings.ToLower(ch.Name.EN) == lc ||
				strings.ToLower(ch.Name.ZhCN) == lc ||
				strings.ToLower(ch.Title.ZhCN) == lc {
				return ch, true
			}
		}
	}
	// 模糊包含匹配兜底
	for _, cand := range candidates {
		lc := strings.ToLower(cand)
		for i := range idx.Champions {
			ch := &idx.Champions[i]
			full := strings.ToLower(ch.Name.ZhCN + "·" + ch.Title.ZhCN + " " + ch.Name.EN)
			if strings.Contains(full, lc) {
				return ch, true
			}
		}
	}
	return nil, false
}

func collectChampionCombos(
	idx *SearchIndex,
	comboData *ComboIndexData,
	hasComboData bool,
	champ *ChampionIndexItem,
	augNameByID map[string]string,
	limit int,
) []ChampionComboView {
	targetID := strings.ToLower(champ.ID)
	fullName := formatFullChampName(*champ)
	seen := make(map[string]struct{})
	var out []ChampionComboView

	if hasComboData && comboData != nil {
		for _, card := range comboData.Cards {
			if strings.ToLower(card.ChampionID) != targetID {
				continue
			}
			augName := augNameByID[strings.ToLower(card.AugmentID)]
			if augName == "" {
				augName = card.AugmentID
			}
			key := augName + "|" + card.Description
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			var labels []string
			for _, t := range card.Types {
				if lbl := comboData.TypeLabels[t]; lbl != "" {
					labels = append(labels, lbl)
				}
			}
			out = append(out, ChampionComboView{
				ChampionName: fullName,
				ChampionID:   champ.ID,
				Augments:     []string{augName},
				Tier:         card.Tier,
				Types:        labels,
				Description:  strings.TrimSpace(card.Description),
			})
			if len(out) >= limit {
				return out
			}
		}
	}

	for _, ic := range idx.Combos {
		if strings.ToLower(ic.ChampionID) != targetID {
			continue
		}
		var augs []string
		for _, aid := range ic.AugmentIDs {
			if name := augNameByID[strings.ToLower(aid)]; name != "" {
				augs = append(augs, name)
			} else {
				augs = append(augs, aid)
			}
		}
		key := strings.Join(augs, "+") + "|" + ic.Desc.ZhCN
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ChampionComboView{
			ChampionName: fullName,
			ChampionID:   champ.ID,
			Augments:     augs,
			Tier:         ic.Tier,
			Description:  strings.TrimSpace(ic.Desc.ZhCN),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func formatFullChampName(ch ChampionIndexItem) string {
	if ch.Title.ZhCN != "" && ch.Name.ZhCN != "" && ch.Title.ZhCN != ch.Name.ZhCN {
		return ch.Name.ZhCN + "·" + ch.Title.ZhCN
	}
	if ch.Title.ZhCN != "" {
		return ch.Title.ZhCN
	}
	return ch.Name.ZhCN
}

func normalizeRarityFilter(r string) string {
	switch strings.ToLower(strings.TrimSpace(r)) {
	case "棱彩", "彩", "prismatic":
		return "prismatic"
	case "黄金", "金", "金色", "gold":
		return "gold"
	case "白银", "银", "银色", "silver":
		return "silver"
	default:
		return ""
	}
}

func rarityToZh(r string) string {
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

func (c *Client) indexCacheKey(patch string) string {
	return fmt.Sprintf("arammayhem:%s:search_index", patch)
}

func (c *Client) comboCacheKey(patch string) string {
	return fmt.Sprintf("arammayhem:%s:combos", patch)
}

func (c *Client) buildCacheKey(patch, slug string) string {
	return fmt.Sprintf("arammayhem:%s:build:%s", patch, slug)
}

func (c *Client) httpGet(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; AssistantAI-MCP/1.0)")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %d for %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}
