package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"assistant_ai/internal/ai/guard"
	aiTool "assistant_ai/internal/ai/tool"
	"assistant_ai/internal/mcpserver/arammayhem"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/cache"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/components/embedding"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

const (
	redisLatestPatchKey  = "arammayhem:latest_patch"
	redisAliasKeyPrefix  = "arammayhem:champ_alias:"
	defaultAliasCacheTTL = 7 * 24 * time.Hour
	defaultPatchCacheTTL = 30 * time.Minute
)

// DynamicSyncer 负责：
// 1. 监听线上游戏版本号（arammayhem.com patch），版本升级时自动将旧版本动态英雄文档标记为 stale；
// 2. Cache-Aside 懒沉淀：首次查某英雄调用 MCP 获取实时攻略并异步切分向量化写入 pgvector，后续同版本查询零 MCP 耗时直接走本地 RAG。
type DynamicSyncer struct {
	repo          repo.KnowledgeRepository
	embedder      embedding.Embedder
	redis         *cache.RedisCache
	mcp           aiTool.MCPCaller
	dict          *guard.Dictionary
	log           *zap.Logger
	maxChunkChars int
	patchTTL      time.Duration

	mu             sync.RWMutex
	lastPatch      string
	patchFetchedAt time.Time
	aliasMap       map[string]string // lower(alias/中文名) -> canonical lowercase champion_id

	sf singleflight.Group
}

// NewDynamicSyncer 创建动态版本知识库同步器。
func NewDynamicSyncer(
	knowledgeRepo repo.KnowledgeRepository,
	embedder embedding.Embedder,
	redisCache *cache.RedisCache,
	mcpCaller aiTool.MCPCaller,
	dict *guard.Dictionary,
	maxChunkChars int,
	patchTTL time.Duration,
	log *zap.Logger,
) *DynamicSyncer {
	if log == nil {
		log = zap.L()
	}
	if maxChunkChars <= 0 {
		maxChunkChars = 800
	}
	if patchTTL <= 0 {
		patchTTL = defaultPatchCacheTTL
	}
	return &DynamicSyncer{
		repo:          knowledgeRepo,
		embedder:      embedder,
		redis:         redisCache,
		mcp:           mcpCaller,
		dict:          dict,
		log:           log,
		maxChunkChars: maxChunkChars,
		patchTTL:      patchTTL,
		aliasMap:      make(map[string]string),
	}
}

// GetLatestPatch 获取当前线上活跃版本号。
// 优先读 Redis 缓存；若检测到版本号变化，自动触发旧版本动态知识标 stale；Redis 未命中则回源 MCP。
func (s *DynamicSyncer) GetLatestPatch(ctx context.Context) string {
	if s == nil {
		return ""
	}

	// 1. 优先读 Redis（MCP Server 与主服务共享 arammayhem:latest_patch）
	if s.redis != nil {
		if patch, hit, err := s.redis.GetString(ctx, redisLatestPatchKey); err == nil && hit && strings.TrimSpace(patch) != "" {
			patch = strings.TrimSpace(patch)
			s.handlePatchTransition(ctx, patch)
			return patch
		}
	}

	// 2. 进程内短 TTL 兜底，避免无 Redis 时高频打 MCP
	s.mu.RLock()
	cached := s.lastPatch
	fresh := cached != "" && time.Since(s.patchFetchedAt) < s.patchTTL
	s.mu.RUnlock()
	if fresh {
		return cached
	}

	// 3. 回源 MCP 查询最新版本号
	if s.mcp != nil {
		patch, _, err := s.RefreshPatch(ctx)
		if err == nil && patch != "" {
			return patch
		}
	}

	return cached
}

// RefreshPatch 主动向 MCP Server 查询最新版本号，刷新 Redis 并将所有旧版本动态英雄文档标记为 stale。
func (s *DynamicSyncer) RefreshPatch(ctx context.Context) (string, int64, error) {
	if s == nil {
		return "", 0, fmt.Errorf("dynamic syncer is nil")
	}
	if s.mcp == nil {
		return "", 0, fmt.Errorf("mcp client is not configured")
	}

	raw, err := s.mcp.Invoke(ctx, "get_latest_patch", map[string]any{})
	if err != nil {
		return "", 0, fmt.Errorf("invoke mcp get_latest_patch failed: %w", err)
	}
	var res arammayhem.PatchResult
	if err := json.Unmarshal([]byte(aiTool.ExtractTextPayload(raw)), &res); err != nil {
		return "", 0, fmt.Errorf("unmarshal patch result failed: %w", err)
	}
	patch := strings.TrimSpace(res.Patch)
	if patch == "" {
		return "", 0, fmt.Errorf("mcp returned empty patch version")
	}

	if s.redis != nil {
		_ = s.redis.SetString(ctx, redisLatestPatchKey, patch, s.patchTTL)
	}

	s.mu.Lock()
	prev := s.lastPatch
	s.lastPatch = patch
	s.patchFetchedAt = time.Now()
	s.mu.Unlock()

	var staleCount int64
	if s.repo != nil {
		staleCount, err = s.repo.MarkStaleDynamicDocuments(ctx, patch)
		if err != nil {
			s.log.Warn("mark stale dynamic documents failed",
				zap.String("patch", patch),
				zap.Error(err),
			)
			return patch, 0, err
		}
	}

	if prev != patch || staleCount > 0 {
		s.log.Info("active patch synced",
			zap.String("prev_patch", prev),
			zap.String("active_patch", patch),
			zap.Int64("stale_marked", staleCount),
		)
	}
	return patch, staleCount, nil
}

// StartPatchWatcher 启动后台定时版本号巡检任务（默认跟随 mcp.arammayhem.patch_ttl）。
func (s *DynamicSyncer) StartPatchWatcher(ctx context.Context, interval time.Duration) {
	if s == nil || s.mcp == nil {
		return
	}
	if interval <= 0 {
		interval = s.patchTTL
	}
	if interval <= 0 {
		interval = defaultPatchCacheTTL
	}

	go func() {
		// 启动时立即同步一次活跃版本号
		initCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		if _, _, err := s.RefreshPatch(initCtx); err != nil {
			s.log.Warn("initial patch sync failed", zap.Error(err))
		}
		cancel()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tickCtx, tickCancel := context.WithTimeout(ctx, 15*time.Second)
				if _, _, err := s.RefreshPatch(tickCtx); err != nil {
					s.log.Warn("periodic patch sync failed", zap.Error(err))
				}
				tickCancel()
			}
		}
	}()
}

// EnsureChampionKnowledge 实现英雄攻略 Cache-Aside 懒沉淀逻辑：
// - 若当前活跃版本的该英雄动态文档已在 pgvector 中就绪，返回 ("", false)，调用方直接走本地 RAG（0 MCP 调用）；
// - 若未命中（首次查询或刚升级版本），实时调 MCP get_champion_build 格式化为参考文本立即返回，同时异步向量化落库。
func (s *DynamicSyncer) EnsureChampionKnowledge(ctx context.Context, championQuery string) (string, bool) {
	if s == nil || s.mcp == nil {
		return "", false
	}
	log := logger.WithContextBase(s.log, ctx)

	normalized := strings.TrimSpace(championQuery)
	if normalized == "" {
		return "", false
	}
	if s.dict != nil {
		normalized = s.dict.NormalizeChampion(normalized)
	}

	activePatch := s.GetLatestPatch(ctx)
	candidateKey := s.resolveAlias(ctx, normalized)

	// 1. 优先查 PG 是否已有当前活跃版本的动态英雄文档
	if s.repo != nil && activePatch != "" && candidateKey != "" {
		if _, err := s.repo.FindDynamicDocument(ctx, candidateKey, activePatch); err == nil {
			log.Info("dynamic champion knowledge hit local rag (0 mcp calls)",
				zap.String("champion", normalized),
				zap.String("entity_key", candidateKey),
				zap.String("patch", activePatch),
			)
			return "", false
		}
	}

	// 2. 未命中：通过 Eino MCP Client 实时拉取 arammayhem 最新攻略
	raw, err := s.mcp.Invoke(ctx, "get_champion_build", map[string]any{"champion": normalized})
	if err != nil {
		log.Warn("mcp get_champion_build failed; fallback to static rag",
			zap.String("champion", normalized),
			zap.Error(err),
		)
		return "", false
	}

	var build arammayhem.ChampionBuildResult
	if err := json.Unmarshal([]byte(aiTool.ExtractTextPayload(raw)), &build); err != nil {
		log.Warn("unmarshal mcp champion build failed",
			zap.String("champion", normalized),
			zap.Error(err),
		)
		return "", false
	}

	canonicalKey := canonicalChampionKey(&build, normalized)
	s.rememberAlias(ctx, normalized, canonicalKey)
	if build.ChampionName != "" {
		s.rememberAlias(ctx, build.ChampionName, canonicalKey)
	}
	if build.Title != "" {
		s.rememberAlias(ctx, build.Title, canonicalKey)
	}
	if build.ChampionName != "" && build.Title != "" {
		s.rememberAlias(ctx, build.ChampionName+"·"+build.Title, canonicalKey)
		s.rememberAlias(ctx, build.Title+"·"+build.ChampionName, canonicalKey)
	}
	if build.Patch != "" {
		s.handlePatchTransition(ctx, build.Patch)
	}

	md := FormatChampionBuildMarkdown(&build)
	if md == "" {
		return "", false
	}

	// 检查权威 key 在 PG 中是否已存在（例如服务重启后别名缓存丢失，但 PG 已有最新 patch 文档）
	alreadyInPG := false
	if s.repo != nil && build.Patch != "" {
		if _, err := s.repo.FindDynamicDocument(ctx, canonicalKey, build.Patch); err == nil {
			alreadyInPG = true
		}
	}
	if !alreadyInPG {
		s.SyncChampionBuildAsync(&build)
	}

	log.Info("fetched live champion build via mcp",
		zap.String("champion", build.ChampionName),
		zap.String("entity_key", canonicalKey),
		zap.String("patch", build.Patch),
		zap.Bool("async_rag_writeback", !alreadyInPG),
	)
	return md, true
}

// BuildAugmentPickReference 为局内海克斯三选一补充实时英雄攻略（Cache-Aside）与候选/已选海克斯的组合联动提示。
func (s *DynamicSyncer) BuildAugmentPickReference(ctx context.Context, champion string, options, currentAugments []string) string {
	if s == nil || s.mcp == nil {
		return ""
	}
	var parts []string

	normalizedChamp := strings.TrimSpace(champion)
	if normalizedChamp != "" {
		if s.dict != nil {
			normalizedChamp = s.dict.NormalizeChampion(normalizedChamp)
		}
		if liveRef, fromMCP := s.EnsureChampionKnowledge(ctx, normalizedChamp); fromMCP && liveRef != "" {
			parts = append(parts, "[实时英雄海克斯强度与出装（来自 arammayhem MCP）]\n"+liveRef)
		}

		// 若有候选海克斯或已有海克斯，顺带查询该英雄的精选联动组合，突出与本轮三选一相关的组合
		if len(options) > 0 || len(currentAugments) > 0 {
			if comboRef := s.fetchRelevantCombos(ctx, normalizedChamp, options, currentAugments); comboRef != "" {
				parts = append(parts, comboRef)
			}
		}
	}

	return strings.Join(parts, "\n\n")
}

func (s *DynamicSyncer) fetchRelevantCombos(ctx context.Context, champion string, options, currentAugments []string) string {
	raw, err := s.mcp.Invoke(ctx, "search_augment_combos", map[string]any{
		"champion": champion,
		"limit":    10,
	})
	if err != nil {
		return ""
	}
	var res arammayhem.ComboSearchResult
	if err := json.Unmarshal([]byte(aiTool.ExtractTextPayload(raw)), &res); err != nil || len(res.Items) == 0 {
		return ""
	}

	targets := make([]string, 0, len(options)+len(currentAugments))
	for _, x := range options {
		if t := strings.TrimSpace(x); t != "" {
			targets = append(targets, strings.ToLower(t))
		}
	}
	for _, x := range currentAugments {
		if t := strings.TrimSpace(x); t != "" {
			targets = append(targets, strings.ToLower(t))
		}
	}

	var matched []arammayhem.ChampionComboView
	for _, item := range res.Items {
		if comboMatchesAny(item, targets) {
			matched = append(matched, item)
		}
	}
	if len(matched) == 0 {
		// 未精确命中候选名时，保留该英雄 Top-3 热门组合作为参考
		limit := 3
		if len(res.Items) < limit {
			limit = len(res.Items)
		}
		matched = res.Items[:limit]
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[当前版本（Patch %s）%s 精选海克斯联动组合]\n", res.Patch, champion))
	for _, c := range matched {
		tags := strings.Join(c.Types, "/")
		if c.Tier != "" {
			if tags != "" {
				tags = c.Tier + "级 | " + tags
			} else {
				tags = c.Tier + "级"
			}
		}
		if tags != "" {
			tags = " [" + tags + "]"
		}
		sb.WriteString(fmt.Sprintf("- **%s**%s：%s\n", strings.Join(c.Augments, " + "), tags, strings.TrimSpace(c.Description)))
	}
	return strings.TrimSpace(sb.String())
}

func comboMatchesAny(c arammayhem.ChampionComboView, lowerTargets []string) bool {
	if len(lowerTargets) == 0 {
		return false
	}
	for _, aug := range c.Augments {
		la := strings.ToLower(aug)
		for _, t := range lowerTargets {
			if strings.Contains(la, t) || strings.Contains(t, la) {
				return true
			}
		}
	}
	return false
}

// SyncChampionBuildJSONAsync 解析 MCP get_champion_build 返回的 JSON（支持原始 JSON 或 CallToolResult 包装）并异步反哺到 RAG。
func (s *DynamicSyncer) SyncChampionBuildJSONAsync(raw string) {
	if s == nil {
		return
	}
	payload := aiTool.ExtractTextPayload(raw)
	if payload == "" {
		return
	}
	var build arammayhem.ChampionBuildResult
	if err := json.Unmarshal([]byte(payload), &build); err != nil {
		return
	}
	if strings.TrimSpace(build.ChampionID) == "" && strings.TrimSpace(build.ChampionName) == "" {
		return
	}
	s.SyncChampionBuildAsync(&build)
}

// SyncChampionBuildAsync 在后台协程异步执行切分、向量化与 pgvector 原子替换（按 patch+entityKey singleflight 去重）。
func (s *DynamicSyncer) SyncChampionBuildAsync(build *arammayhem.ChampionBuildResult) {
	if s == nil || build == nil || s.repo == nil || s.embedder == nil {
		return
	}
	cp := *build
	go func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := s.SyncChampionBuildSync(bgCtx, &cp); err != nil {
			s.log.Warn("async champion rag writeback failed",
				zap.String("champion", cp.ChampionName),
				zap.String("patch", cp.Patch),
				zap.Error(err),
			)
		}
	}()
}

// SyncChampionBuildSync 同步将单个英雄的 MCP 攻略切分、向量化并原子写入 pgvector（适合单测与后台协程复用）。
func (s *DynamicSyncer) SyncChampionBuildSync(ctx context.Context, build *arammayhem.ChampionBuildResult) error {
	if s == nil || build == nil || s.repo == nil || s.embedder == nil {
		return nil
	}

	entityKey := canonicalChampionKey(build, build.ChampionName)
	patch := strings.TrimSpace(build.Patch)
	if entityKey == "" || patch == "" {
		return fmt.Errorf("missing entity_key or patch in champion build")
	}

	sfKey := patch + ":" + entityKey
	_, err, _ := s.sf.Do(sfKey, func() (any, error) {
		// 二次检查避免并发重复向量化
		if _, err := s.repo.FindDynamicDocument(ctx, entityKey, patch); err == nil {
			return nil, nil
		} else if !errors.Is(err, repo.ErrNotFound) {
			return nil, err
		}

		md := FormatChampionBuildMarkdown(build)
		if md == "" {
			return nil, fmt.Errorf("empty markdown generated for champion %s", entityKey)
		}

		chunks := SplitMarkdown(md, s.maxChunkChars)
		if len(chunks) == 0 {
			return nil, fmt.Errorf("no chunks extracted for champion %s", entityKey)
		}

		texts := make([]string, len(chunks))
		for i, c := range chunks {
			texts[i] = c.Content
		}
		vectors, err := s.embedder.EmbedStrings(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("embed champion %s chunks failed: %w", entityKey, err)
		}
		if len(vectors) != len(chunks) {
			return nil, fmt.Errorf("embedding count mismatch for %s: got %d want %d", entityKey, len(vectors), len(chunks))
		}

		sum := sha256.Sum256([]byte(md))
		title := fmt.Sprintf("海克斯大乱斗英雄攻略：%s (%s) [Patch %s]", build.ChampionName, build.ChampionID, patch)
		doc := &model.KnowledgeDocument{
			Visibility:   model.VisibilityPublic,
			DocType:      model.DocTypeDynamicChampion,
			PatchVersion: patch,
			EntityKey:    entityKey,
			Title:        title,
			Source:       build.SourceURL,
			ContentHash:  hex.EncodeToString(sum[:]),
			Status:       model.DocStatusReady,
			ChunkCount:   len(chunks),
		}

		inserts := make([]repo.ChunkInsert, len(chunks))
		for i, c := range chunks {
			metaBytes, _ := json.Marshal(map[string]string{
				"doc_type":      model.DocTypeDynamicChampion,
				"patch_version": patch,
				"entity_key":    entityKey,
				"champion":      build.ChampionName,
				"source":        build.SourceURL,
				"section":       c.Section,
			})
			inserts[i] = repo.ChunkInsert{
				Chunk: model.KnowledgeChunk{
					Visibility: model.VisibilityPublic,
					ChunkIndex: c.Index,
					Heading:    c.Heading,
					Content:    c.Content,
					Metadata:   metaBytes,
				},
				Embedding: vectors[i],
			}
		}

		if err := s.repo.UpsertDynamicDocument(ctx, doc, inserts); err != nil {
			return nil, fmt.Errorf("upsert dynamic champion doc %s failed: %w", entityKey, err)
		}

		if build.ChampionName != "" {
			s.rememberAlias(ctx, build.ChampionName, entityKey)
		}
		if build.Title != "" {
			s.rememberAlias(ctx, build.Title, entityKey)
		}
		if build.ChampionName != "" && build.Title != "" {
			s.rememberAlias(ctx, build.ChampionName+"·"+build.Title, entityKey)
			s.rememberAlias(ctx, build.Title+"·"+build.ChampionName, entityKey)
		}
		s.rememberAlias(ctx, entityKey, entityKey)

		s.log.Info("dynamic champion knowledge synced to pgvector",
			zap.String("champion", build.ChampionName),
			zap.String("entity_key", entityKey),
			zap.String("patch", patch),
			zap.Int("chunks", len(inserts)),
		)
		return nil, nil
	})
	return err
}

func (s *DynamicSyncer) handlePatchTransition(ctx context.Context, newPatch string) {
	newPatch = strings.TrimSpace(newPatch)
	if newPatch == "" {
		return
	}

	s.mu.Lock()
	prev := s.lastPatch
	s.lastPatch = newPatch
	s.patchFetchedAt = time.Now()
	s.mu.Unlock()

	if prev != newPatch && s.repo != nil {
		if staleCount, err := s.repo.MarkStaleDynamicDocuments(ctx, newPatch); err == nil && staleCount > 0 {
			s.log.Info("patch version changed; marked old dynamic champion docs stale",
				zap.String("prev_patch", prev),
				zap.String("new_patch", newPatch),
				zap.Int64("stale_marked", staleCount),
			)
		}
	}
}

func (s *DynamicSyncer) resolveAlias(ctx context.Context, name string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return ""
	}
	s.mu.RLock()
	if mapped, ok := s.aliasMap[key]; ok {
		s.mu.RUnlock()
		return mapped
	}
	s.mu.RUnlock()

	if s.redis != nil {
		if mapped, hit, err := s.redis.GetString(ctx, redisAliasKeyPrefix+key); err == nil && hit && mapped != "" {
			s.mu.Lock()
			s.aliasMap[key] = mapped
			s.mu.Unlock()
			return mapped
		}
	}
	return key
}

func (s *DynamicSyncer) rememberAlias(ctx context.Context, alias, canonical string) {
	a := strings.ToLower(strings.TrimSpace(alias))
	c := strings.ToLower(strings.TrimSpace(canonical))
	if a == "" || c == "" {
		return
	}
	s.mu.Lock()
	s.aliasMap[a] = c
	s.mu.Unlock()
	if s.redis != nil {
		_ = s.redis.SetString(ctx, redisAliasKeyPrefix+a, c, defaultAliasCacheTTL)
	}
}

func canonicalChampionKey(build *arammayhem.ChampionBuildResult, fallback string) string {
	if build != nil && strings.TrimSpace(build.ChampionID) != "" {
		return strings.ToLower(strings.TrimSpace(build.ChampionID))
	}
	return strings.ToLower(strings.TrimSpace(fallback))
}

// FormatChampionBuildMarkdown 将 MCP 返回的实时英雄数据格式化为高信息密度的 Markdown（同时用于提示词注入与 RAG 向量化切分）。
func FormatChampionBuildMarkdown(b *arammayhem.ChampionBuildResult) string {
	if b == nil {
		return ""
	}
	name := strings.TrimSpace(b.ChampionName)
	if name == "" {
		name = strings.TrimSpace(b.ChampionID)
	}
	if name == "" {
		return ""
	}

	var sb strings.Builder
	titleLine := name
	if b.Title != "" {
		titleLine = b.Title + "·" + name
	}
	sb.WriteString(fmt.Sprintf("# %s（%s）海克斯大乱斗实时攻略 [Patch %s]\n\n", titleLine, b.ChampionID, b.Patch))

	// 1. 英雄概览与强度
	sb.WriteString("## 英雄强度概览\n")
	sb.WriteString(fmt.Sprintf("- 英雄：%s（%s）\n", titleLine, b.ChampionID))
	if b.Patch != "" {
		sb.WriteString(fmt.Sprintf("- 数据版本：Patch %s", b.Patch))
		if b.DataDate != "" {
			sb.WriteString(fmt.Sprintf("（更新日期：%s）", b.DataDate))
		}
		sb.WriteString("\n")
	}
	if b.Tier != "" || b.WinRate != "" {
		sb.WriteString(fmt.Sprintf("- 梯度：%s | 胜率：%s", nonEmpty(b.Tier, "未知"), nonEmpty(b.WinRate, "未知")))
		if b.PickRate != "" {
			sb.WriteString(fmt.Sprintf(" | 登场率：%s", b.PickRate))
		}
		if b.Rank != "" {
			sb.WriteString(fmt.Sprintf(" | 排名：%s", b.Rank))
		}
		sb.WriteString("\n")
	}
	if b.SourceURL != "" {
		sb.WriteString(fmt.Sprintf("- 数据来源：%s\n", b.SourceURL))
	}
	sb.WriteString("\n")

	// 2. 分位阶优先海克斯强化符文
	writeAugmentTier(&sb, "棱彩海克斯优先推荐", b.PrismaticAugments)
	writeAugmentTier(&sb, "黄金海克斯优先推荐", b.GoldAugments)
	writeAugmentTier(&sb, "白银海克斯优先推荐", b.SilverAugments)

	// 3. 海克斯联动与流派组合
	if len(b.Combos) > 0 {
		sb.WriteString(fmt.Sprintf("## %s 海克斯联动组合与流派\n", name))
		for _, combo := range b.Combos {
			tagParts := make([]string, 0, 2)
			if combo.Tier != "" {
				tagParts = append(tagParts, combo.Tier+"级")
			}
			if len(combo.Types) > 0 {
				tagParts = append(tagParts, strings.Join(combo.Types, "/"))
			}
			tag := ""
			if len(tagParts) > 0 {
				tag = " [" + strings.Join(tagParts, " | ") + "]"
			}
			augList := strings.Join(combo.Augments, " + ")
			sb.WriteString(fmt.Sprintf("- **%s**%s：%s\n", augList, tag, strings.TrimSpace(combo.Description)))
		}
		sb.WriteString("\n")
	}

	// 4. 热门核心装备出装
	if len(b.RecommendedItems) > 0 {
		sb.WriteString(fmt.Sprintf("## %s 热门核心装备出装\n", name))
		sb.WriteString("- 推荐核心装备顺序：" + strings.Join(b.RecommendedItems, " → ") + "\n")
	}

	return strings.TrimSpace(sb.String())
}

func writeAugmentTier(sb *strings.Builder, heading string, items []arammayhem.RankedAugment) {
	if len(items) == 0 {
		return
	}
	sb.WriteString("## " + heading + "\n")
	for _, a := range items {
		meta := make([]string, 0, 3)
		if a.Tier != "" {
			meta = append(meta, "梯度 "+a.Tier)
		}
		if a.Rank != "" {
			meta = append(meta, a.Rank)
		}
		if a.PickRate != "" {
			meta = append(meta, "选择率 "+a.PickRate)
		}
		line := "- **" + a.Name + "**"
		if len(meta) > 0 {
			line += "（" + strings.Join(meta, "，") + "）"
		}
		if a.Description != "" {
			line += "：" + strings.TrimSpace(a.Description)
		}
		sb.WriteString(line + "\n")
	}
	sb.WriteString("\n")
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
