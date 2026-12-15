package rag_test

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/mcpserver/arammayhem"
	"assistant_ai/internal/model"
	"assistant_ai/internal/repo"
	"github.com/cloudwego/eino/components/embedding"
	einoTool "github.com/cloudwego/eino/components/tool"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type fakeMCPCaller struct {
	mu           sync.Mutex
	patch        string
	buildCalls   atomic.Int32
	patchCalls   atomic.Int32
	buildByPatch map[string]arammayhem.ChampionBuildResult
}

func (f *fakeMCPCaller) Tools() []einoTool.BaseTool { return nil }
func (f *fakeMCPCaller) Close() error               { return nil }

func (f *fakeMCPCaller) Invoke(_ context.Context, toolName string, _ map[string]any) (string, error) {
	f.mu.Lock()
	patch := f.patch
	build := f.buildByPatch[patch]
	f.mu.Unlock()

	switch toolName {
	case "get_latest_patch":
		f.patchCalls.Add(1)
		b, _ := json.Marshal(arammayhem.PatchResult{Patch: patch, TotalChampions: 173, TotalAugments: 298})
		return string(b), nil
	case "get_champion_build":
		f.buildCalls.Add(1)
		b, _ := json.Marshal(build)
		return string(b), nil
	case "search_augment_combos":
		b, _ := json.Marshal(arammayhem.ComboSearchResult{
			Patch: patch,
			Total: 1,
			Items: []arammayhem.ChampionComboView{
				{
					ChampionID:   "Kaisa",
					ChampionName: "卡莎",
					Augments:     []string{"秘术冲拳", "台风"},
					Tier:         "S",
					Types:        []string{"强力"},
					Description:  "高频分裂箭无限刷Q",
				},
			},
		})
		return string(b), nil
	default:
		return "{}", nil
	}
}

type keywordEmbedder struct{}

func (e *keywordEmbedder) EmbedStrings(_ context.Context, texts []string, _ ...embedding.Option) ([][]float64, error) {
	vocab := []string{"卡莎", "秘术冲拳", "海妖杀手", "26.24", "26.25", "静态规则", "白银"}
	out := make([][]float64, len(texts))
	for i, t := range texts {
		vec := make([]float64, len(vocab))
		for j, kw := range vocab {
			if strings.Contains(t, kw) {
				vec[j] = 1.0
			}
		}
		out[i] = vec
	}
	return out, nil
}

type fakeKnowledgeRepo struct {
	mu     sync.RWMutex
	docs   map[string]*model.KnowledgeDocument
	chunks []repo.ChunkInsert
}

func newFakeKnowledgeRepo() *fakeKnowledgeRepo {
	return &fakeKnowledgeRepo{docs: make(map[string]*model.KnowledgeDocument)}
}

func (r *fakeKnowledgeRepo) CreateDocument(_ context.Context, doc *model.KnowledgeDocument) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}
	cp := *doc
	r.docs[doc.ID] = &cp
	return nil
}

func (r *fakeKnowledgeRepo) UpdateDocumentStatus(_ context.Context, docID, status, errMsg string, chunkCount int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.docs[docID]; ok {
		d.Status = status
		d.ErrorMsg = errMsg
		d.ChunkCount = chunkCount
	}
	return nil
}

func (r *fakeKnowledgeRepo) FindDocumentByHash(_ context.Context, _ *string, _, _ string) (*model.KnowledgeDocument, error) {
	return nil, repo.ErrNotFound
}

func (r *fakeKnowledgeRepo) ListDocuments(_ context.Context, _ string) ([]model.KnowledgeDocument, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.KnowledgeDocument, 0, len(r.docs))
	for _, d := range r.docs {
		out = append(out, *d)
	}
	return out, nil
}

func (r *fakeKnowledgeRepo) DeleteDocument(_ context.Context, _, _ string) error { return nil }

func (r *fakeKnowledgeRepo) FindDynamicDocument(_ context.Context, entityKey, patchVersion string) (*model.KnowledgeDocument, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion &&
			d.EntityKey == strings.ToLower(entityKey) &&
			d.PatchVersion == patchVersion &&
			d.Status == model.DocStatusReady {
			cp := *d
			return &cp, nil
		}
	}
	return nil, repo.ErrNotFound
}

func (r *fakeKnowledgeRepo) UpsertDynamicDocument(_ context.Context, doc *model.KnowledgeDocument, chunks []repo.ChunkInsert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}
	dropIDs := make(map[string]struct{})
	for id, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion && d.EntityKey == doc.EntityKey {
			dropIDs[id] = struct{}{}
			delete(r.docs, id)
		}
	}
	if len(dropIDs) > 0 {
		var kept []repo.ChunkInsert
		for _, ch := range r.chunks {
			if _, drop := dropIDs[ch.Chunk.DocumentID]; !drop {
				kept = append(kept, ch)
			}
		}
		r.chunks = kept
	}
	cp := *doc
	r.docs[doc.ID] = &cp
	for i := range chunks {
		chunks[i].Chunk.DocumentID = doc.ID
		chunks[i].Chunk.Visibility = model.VisibilityPublic
	}
	r.chunks = append(r.chunks, chunks...)
	return nil
}

func (r *fakeKnowledgeRepo) MarkStaleDynamicDocuments(_ context.Context, activePatch string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion && d.Status == model.DocStatusReady && d.PatchVersion != activePatch {
			d.Status = model.DocStatusStale
			n++
		}
	}
	return n, nil
}

func (r *fakeKnowledgeRepo) BatchInsertChunks(_ context.Context, chunks []repo.ChunkInsert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chunks = append(r.chunks, chunks...)
	return nil
}

func (r *fakeKnowledgeRepo) SearchSimilarChunks(_ context.Context, _, activePatch string, queryEmbedding []float64, topK int, minScore float64) ([]model.RetrievedChunk, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []model.RetrievedChunk
	for _, item := range r.chunks {
		d := r.docs[item.Chunk.DocumentID]
		if d == nil || d.Status != model.DocStatusReady {
			continue
		}
		if d.DocType == model.DocTypeDynamicChampion && (activePatch == "" || d.PatchVersion != activePatch) {
			continue
		}
		score := cosine(queryEmbedding, item.Embedding)
		if score >= minScore {
			out = append(out, model.RetrievedChunk{
				ID:         item.Chunk.ID,
				DocumentID: item.Chunk.DocumentID,
				Heading:    item.Chunk.Heading,
				Content:    item.Chunk.Content,
				Score:      score,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if topK > 0 && len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

func (r *fakeKnowledgeRepo) SearchKeywordChunks(_ context.Context, _, activePatch string, keywords []string, topK int) ([]model.RetrievedChunk, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []model.RetrievedChunk
	for _, item := range r.chunks {
		d := r.docs[item.Chunk.DocumentID]
		if d == nil || d.Status != model.DocStatusReady {
			continue
		}
		if d.DocType == model.DocTypeDynamicChampion && (activePatch == "" || d.PatchVersion != activePatch) {
			continue
		}
		var score float64
		for _, kw := range keywords {
			if strings.Contains(item.Chunk.Heading, kw) {
				score += 2.0
			}
			if strings.Contains(item.Chunk.Content, kw) {
				score += 1.0
			}
		}
		if score > 0 {
			out = append(out, model.RetrievedChunk{
				ID:         item.Chunk.ID,
				DocumentID: item.Chunk.DocumentID,
				Heading:    item.Chunk.Heading,
				Content:    item.Chunk.Content,
				Score:      score,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if topK > 0 && len(out) > topK {
		out = out[:topK]
	}
	return out, nil
}

func cosine(a, b []float64) float64 {
	var dot, na, nb float64
	for i := 0; i < len(a) && i < len(b); i++ {
		dot += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func TestDynamicSyncerCacheAsideAndPatchInvalidation(t *testing.T) {
	ctx := context.Background()
	kRepo := newFakeKnowledgeRepo()
	emb := &keywordEmbedder{}

	// 预先放一条静态知识文档，验证版本更新时静态文档永不受影响
	staticDoc := &model.KnowledgeDocument{
		ID:         "static-1",
		Visibility: model.VisibilityPublic,
		DocType:    model.DocTypeStatic,
		Title:      "海克斯静态规则",
		Status:     model.DocStatusReady,
	}
	_ = kRepo.CreateDocument(ctx, staticDoc)
	staticVecs, _ := emb.EmbedStrings(ctx, []string{"静态规则 卡莎 白银海克斯说明"})
	_ = kRepo.BatchInsertChunks(ctx, []repo.ChunkInsert{{
		Chunk:     model.KnowledgeChunk{ID: "sc-1", DocumentID: "static-1", Visibility: model.VisibilityPublic, Heading: "静态规则", Content: "静态规则 卡莎 白银海克斯说明"},
		Embedding: staticVecs[0],
	}})

	mcpMock := &fakeMCPCaller{
		patch: "26.24",
		buildByPatch: map[string]arammayhem.ChampionBuildResult{
			"26.24": {
				Patch:        "26.24",
				ChampionID:   "Kaisa",
				ChampionName: "卡莎",
				Title:        "虚空之女",
				Tier:         "S",
				WinRate:      "54.2%",
				PrismaticAugments: []arammayhem.RankedAugment{
					{Name: "秘术冲拳", Tier: "S", Description: "26.24 版本卡莎核心棱彩"},
				},
				RecommendedItems: []string{"海妖杀手", "鬼索的狂暴之刃"},
				SourceURL:        "https://arammayhem.com/zh-cn/build/kaisa/",
			},
			"26.25": {
				Patch:        "26.25",
				ChampionID:   "Kaisa",
				ChampionName: "卡莎",
				Title:        "虚空之女",
				Tier:         "A",
				WinRate:      "51.8%",
				PrismaticAugments: []arammayhem.RankedAugment{
					{Name: "秘术冲拳", Tier: "A", Description: "26.25 版本削弱后依然可选"},
				},
				RecommendedItems: []string{"海妖杀手"},
				SourceURL:        "https://arammayhem.com/zh-cn/build/kaisa/",
			},
		},
	}

	syncer := rag.NewDynamicSyncer(kRepo, emb, nil, mcpMock, nil, 800, 30*time.Minute, zap.NewNop())
	retriever := rag.NewRetriever(emb, kRepo, 5, 0.1, zap.NewNop())
	retriever.SetPatchProvider(syncer.GetLatestPatch)

	// 1. 首次查询卡莎：未命中 PG，触发 1 次 MCP 查询并异步沉淀
	liveRef, fromMCP := syncer.EnsureChampionKnowledge(ctx, "卡莎")
	if !fromMCP || !strings.Contains(liveRef, "26.24") || !strings.Contains(liveRef, "秘术冲拳") {
		t.Fatalf("expected live MCP data for 26.24, fromMCP=%v, ref=%s", fromMCP, liveRef)
	}
	if mcpMock.buildCalls.Load() != 1 {
		t.Fatalf("expected 1 MCP build call, got %d", mcpMock.buildCalls.Load())
	}

	// 等待异步反哺完成（最多 2s）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := kRepo.FindDynamicDocument(ctx, "kaisa", "26.24"); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := kRepo.FindDynamicDocument(ctx, "kaisa", "26.24"); err != nil {
		t.Fatalf("expected dynamic doc for kaisa@26.24 persisted in repo: %v", err)
	}

	// 2. 同版本二次查询卡莎：直接命中本地 PG，MCP 调用次数保持为 1（0 新增 MCP 调用）
	liveRef2, fromMCP2 := syncer.EnsureChampionKnowledge(ctx, "卡莎")
	if fromMCP2 || liveRef2 != "" {
		t.Fatalf("expected local RAG hit on 2nd query (0 MCP calls), got fromMCP=%v ref=%q", fromMCP2, liveRef2)
	}
	if mcpMock.buildCalls.Load() != 1 {
		t.Fatalf("expected buildCalls to remain 1, got %d", mcpMock.buildCalls.Load())
	}

	// 检索本地 RAG 应同时召回 26.24 动态攻略
	chunks24, err := retriever.Search(ctx, "", "卡莎 秘术冲拳 26.24", 5)
	if err != nil {
		t.Fatalf("retriever.Search failed: %v", err)
	}
	found24 := false
	for _, ch := range chunks24 {
		if strings.Contains(ch.Content, "26.24") {
			found24 = true
		}
	}
	if !found24 {
		t.Fatalf("expected 26.24 dynamic chunk retrieved from local RAG, got %+v", chunks24)
	}

	// 3. 模拟线上版本升级到 26.25 -> RefreshPatch 应立刻标 stale，且旧 26.24 动态文档退出检索
	mcpMock.mu.Lock()
	mcpMock.patch = "26.25"
	mcpMock.mu.Unlock()

	newPatch, staleMarked, err := syncer.RefreshPatch(ctx)
	if err != nil {
		t.Fatalf("RefreshPatch failed: %v", err)
	}
	if newPatch != "26.25" || staleMarked != 1 {
		t.Fatalf("expected patch=26.25 staleMarked=1, got patch=%s stale=%d", newPatch, staleMarked)
	}

	// 验证旧 26.24 动态片段已被隔离，仅保留静态规则片段
	chunksAfterBump, _ := retriever.Search(ctx, "", "卡莎 秘术冲拳 静态规则", 5)
	for _, ch := range chunksAfterBump {
		if strings.Contains(ch.Content, "26.24") {
			t.Fatalf("stale 26.24 chunk leaked into 26.25 retrieval: %+v", ch)
		}
	}

	// 4. 新版本 26.25 下首次查询卡莎：重新走 MCP 拉取 26.25 并替换旧文档
	liveRef25, fromMCP25 := syncer.EnsureChampionKnowledge(ctx, "卡莎")
	if !fromMCP25 || !strings.Contains(liveRef25, "26.25") {
		t.Fatalf("expected fresh MCP fetch for 26.25, fromMCP=%v ref=%s", fromMCP25, liveRef25)
	}
	if mcpMock.buildCalls.Load() != 2 {
		t.Fatalf("expected 2 total MCP build calls after patch bump, got %d", mcpMock.buildCalls.Load())
	}

	// 5. 验证海克斯三选一动态组合联动（BuildAugmentPickReference）
	pickRef := syncer.BuildAugmentPickReference(ctx, "卡莎", []string{"台风", "装甲冲击"}, []string{"秘术冲拳"})
	if !strings.Contains(pickRef, "秘术冲拳 + 台风") || !strings.Contains(pickRef, "26.25") {
		t.Fatalf("expected augment pick reference to include matched combo and patch, got: %s", pickRef)
	}

	// 6. 验证 Hybrid RRF 融合排序：同时命中语义与关键词的条目应排第一
	fused := rag.FuseChunksRRF(
		[]model.RetrievedChunk{
			{ID: "c1", Heading: "一般语义", Score: 0.72},
			{ID: "c2", Heading: "秘术冲拳", Score: 0.68},
		},
		[]model.RetrievedChunk{
			{ID: "c2", Heading: "秘术冲拳", Score: 3.0},
			{ID: "c3", Heading: "纯字面命中", Score: 2.0},
		},
		3,
	)
	if len(fused) != 3 || fused[0].ID != "c2" {
		t.Fatalf("expected RRF to rank dual-hit chunk c2 first, got: %+v", fused)
	}
}
