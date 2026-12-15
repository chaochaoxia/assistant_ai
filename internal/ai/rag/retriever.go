package rag

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/logger"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/components/embedding"
	"go.uber.org/zap"
)

const (
	rrfK            = 60.0
	rrfVectorWeight = 1.0
	rrfKeywordWeight = 0.85
)

// Retriever 封装查询向量化、pgvector 语义检索与关键词字面召回的 RRF 混合重排（支持按活跃版本号隔离动态知识）。
type Retriever struct {
	embedder      embedding.Embedder
	repo          repo.KnowledgeRepository
	dict          *guard.Dictionary
	topK          int
	minScore      float64
	patchProvider func(ctx context.Context) string
	log           *zap.Logger
}

// NewRetriever 创建 RAG 混合检索器。
func NewRetriever(
	embedder embedding.Embedder,
	knowledgeRepo repo.KnowledgeRepository,
	topK int,
	minScore float64,
	log *zap.Logger,
) *Retriever {
	if log == nil {
		log = zap.L()
	}
	if topK <= 0 {
		topK = 4
	}
	return &Retriever{
		embedder: embedder,
		repo:     knowledgeRepo,
		topK:     topK,
		minScore: minScore,
		log:      log,
	}
}

// SetPatchProvider 设置当前游戏活跃版本号提供器（如 DynamicSyncer.GetLatestPatch）。
func (r *Retriever) SetPatchProvider(fn func(ctx context.Context) string) {
	if r == nil {
		return
	}
	r.patchProvider = fn
}

// SetDictionary 挂载 LOL 领域词典，用于在混合检索中从连续中文句子里精准抽取出英雄名/海克斯/乐队关键词。
func (r *Retriever) SetDictionary(dict *guard.Dictionary) {
	if r == nil {
		return
	}
	r.dict = dict
}

// Search 执行 Hybrid Search（pgvector 语义召回 + 关键词/trigram 字面召回 + RRF 倒数排名融合重排）。
func (r *Retriever) Search(ctx context.Context, userID, query string, topK int) ([]model.RetrievedChunk, error) {
	if r == nil || r.embedder == nil || r.repo == nil {
		return nil, nil
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if topK <= 0 {
		topK = r.topK
	}

	vecs, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed search query failed: %w", err)
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return nil, fmt.Errorf("empty embedding vector returned for query")
	}

	var activePatch string
	if r.patchProvider != nil {
		activePatch = strings.TrimSpace(r.patchProvider(ctx))
	}

	candidateK := topK * 3
	if candidateK < 12 {
		candidateK = 12
	}

	// 1. 语义向量召回
	vecChunks, err := r.repo.SearchSimilarChunks(ctx, userID, activePatch, vecs[0], candidateK, r.minScore)
	if err != nil {
		return nil, err
	}

	// 2. 关键词 / pg_trgm 字面召回（异常时优雅降级为纯向量召回）
	keywords := ExtractSearchKeywords(query, r.dict)
	kwChunks, kwErr := r.repo.SearchKeywordChunks(ctx, userID, activePatch, keywords, candidateK)
	if kwErr != nil {
		logger.WithContextBase(r.log, ctx).Debug("keyword recall failed; falling back to vector-only", zap.Error(kwErr))
		if len(vecChunks) > topK {
			return vecChunks[:topK], nil
		}
		return vecChunks, nil
	}

	if len(kwChunks) == 0 {
		if len(vecChunks) > topK {
			return vecChunks[:topK], nil
		}
		return vecChunks, nil
	}

	// 3. RRF（Reciprocal Rank Fusion）融合重排
	return FuseChunksRRF(vecChunks, kwChunks, topK), nil
}

// FuseChunksRRF 将向量召回列表与关键词召回列表按 RRF 公式融合重排，兼顾语义理解与专有名词精确命中。
func FuseChunksRRF(vecChunks, kwChunks []model.RetrievedChunk, topK int) []model.RetrievedChunk {
	type fusedItem struct {
		chunk    model.RetrievedChunk
		rrfScore float64
		vecScore float64
		kwHit    bool
	}

	byID := make(map[string]*fusedItem, len(vecChunks)+len(kwChunks))
	for i, ch := range vecChunks {
		key := chunkKey(ch, i)
		byID[key] = &fusedItem{
			chunk:    ch,
			rrfScore: rrfVectorWeight / (rrfK + float64(i+1)),
			vecScore: ch.Score,
		}
	}

	for i, ch := range kwChunks {
		key := chunkKey(ch, 10000+i)
		kwContrib := rrfKeywordWeight / (rrfK + float64(i+1))
		if item, exists := byID[key]; exists {
			item.rrfScore += kwContrib
			item.kwHit = true
		} else {
			byID[key] = &fusedItem{
				chunk:    ch,
				rrfScore: kwContrib,
				kwHit:    true,
			}
		}
	}

	items := make([]*fusedItem, 0, len(byID))
	for _, it := range byID {
		// 对展示分值做直观归一化：同时命中语义与专有名词时轻微提权（上限 0.99），纯字面命中则按关键词强度映射到 [0.50, 0.85]
		if it.vecScore > 0 {
			if it.kwHit {
				it.chunk.Score = math.Min(0.99, it.vecScore+0.08)
			} else {
				it.chunk.Score = it.vecScore
			}
		} else {
			it.chunk.Score = math.Min(0.85, 0.50+math.Min(0.35, it.chunk.Score*0.1))
		}
		items = append(items, it)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].rrfScore != items[j].rrfScore {
			return items[i].rrfScore > items[j].rrfScore
		}
		return items[i].chunk.Score > items[j].chunk.Score
	})

	if topK > 0 && len(items) > topK {
		items = items[:topK]
	}
	out := make([]model.RetrievedChunk, len(items))
	for i, it := range items {
		out[i] = it.chunk
	}
	return out
}

func chunkKey(ch model.RetrievedChunk, fallbackIdx int) string {
	if strings.TrimSpace(ch.ID) != "" {
		return ch.ID
	}
	return fmt.Sprintf("%s#%s#%d", ch.DocumentID, ch.Heading, fallbackIdx)
}

// ExtractSearchKeywords 从查询语句中切分并提取用于字面召回的专有词条（最多 8 个）。
func ExtractSearchKeywords(query string, dict *guard.Dictionary) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len([]rune(s)) < 2 {
			return
		}
		lower := strings.ToLower(s)
		if _, ok := seen[lower]; ok {
			return
		}
		seen[lower] = struct{}{}
		out = append(out, s)
	}

	// 1. 若挂载了 LOL 领域词典，优先抽取英雄标准名与 4.0 乐队名
	if dict != nil {
		if champ := dict.ExtractChampionFromText(query); champ != "" {
			add(champ)
		}
		if band := dict.ExtractBandFromText(query); band != "" {
			add(band)
		}
	}

	// 2. 按空白与中英文标点切分
	parts := strings.FieldsFunc(query, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r)
	})
	for _, p := range parts {
		if isStopWord(p) {
			continue
		}
		add(p)
		if len(out) >= 8 {
			break
		}
	}

	if len(out) == 0 && strings.TrimSpace(query) != "" {
		out = append(out, strings.TrimSpace(query))
	}
	return out
}

func isStopWord(s string) bool {
	switch strings.TrimSpace(s) {
	case "英雄攻略", "怎么", "如何", "什么", "请问", "一下", "可以", "帮我", "看看", "推荐":
		return true
	default:
		return false
	}
}

// RetrieveContext 检索并拼装为可直接注入提示词 reference_data 的参考资料文本；异常时自动降级返回空串不阻断主流程。
func (r *Retriever) RetrieveContext(ctx context.Context, userID, query string) string {
	if r == nil {
		return ""
	}
	log := logger.WithContextBase(r.log, ctx)

	chunks, err := r.Search(ctx, userID, query, r.topK)
	if err != nil {
		log.Warn("rag retrieval failed; proceeding without reference_data", zap.Error(err))
		return ""
	}
	if len(chunks) == 0 {
		log.Debug("rag retrieval returned 0 matching chunks")
		return ""
	}

	log.Info("rag retrieval hit",
		zap.Int("chunks", len(chunks)),
		zap.Float64("top_score", chunks[0].Score),
		zap.String("top_heading", chunks[0].Heading),
	)

	var sb strings.Builder
	for i, ch := range chunks {
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(fmt.Sprintf("[知识库片段 %d | 相关度 %.2f | %s]\n", i+1, ch.Score, ch.Heading))
		sb.WriteString(strings.TrimSpace(ch.Content))
	}
	return sb.String()
}
