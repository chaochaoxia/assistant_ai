package handler_test

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/ai/rag"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/components/embedding"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// 简单确定性词袋 Embedder（用于离线单测余弦相似度召回）
type stubEmbedder struct{}

func (e *stubEmbedder) EmbedStrings(_ context.Context, texts []string, _ ...embedding.Option) ([][]float64, error) {
	vocab := []string{"卡莎", "秘术冲拳", "厄加特", "装甲冲击", "私有笔记", "大树"}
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

type memKnowledgeRepo struct {
	mu     sync.RWMutex
	docs   map[string]*model.KnowledgeDocument
	chunks []repo.ChunkInsert
}

func newMemKnowledgeRepo() *memKnowledgeRepo {
	return &memKnowledgeRepo{docs: make(map[string]*model.KnowledgeDocument)}
}

func (r *memKnowledgeRepo) CreateDocument(_ context.Context, doc *model.KnowledgeDocument) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}
	now := time.Now()
	doc.CreatedAt, doc.UpdatedAt = now, now
	cp := *doc
	r.docs[doc.ID] = &cp
	return nil
}

func (r *memKnowledgeRepo) UpdateDocumentStatus(_ context.Context, docID, status, errMsg string, chunkCount int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if d, ok := r.docs[docID]; ok {
		d.Status = status
		d.ErrorMsg = errMsg
		d.ChunkCount = chunkCount
		d.UpdatedAt = time.Now()
	}
	return nil
}

func (r *memKnowledgeRepo) FindDocumentByHash(_ context.Context, userID *string, visibility, contentHash string) (*model.KnowledgeDocument, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, d := range r.docs {
		if d.Status != model.DocStatusReady || d.Visibility != visibility || d.ContentHash != contentHash {
			continue
		}
		if visibility == model.VisibilityPrivate && (d.UserID == nil || userID == nil || *d.UserID != *userID) {
			continue
		}
		cp := *d
		return &cp, nil
	}
	return nil, repo.ErrNotFound
}

func (r *memKnowledgeRepo) ListDocuments(_ context.Context, userID string) ([]model.KnowledgeDocument, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []model.KnowledgeDocument
	for _, d := range r.docs {
		if d.Visibility == model.VisibilityPublic || (d.UserID != nil && *d.UserID == userID) {
			list = append(list, *d)
		}
	}
	return list, nil
}

func (r *memKnowledgeRepo) DeleteDocument(_ context.Context, userID, docID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.docs[docID]
	if !ok || d.UserID == nil || *d.UserID != userID {
		return repo.ErrNotFound
	}
	delete(r.docs, docID)
	var kept []repo.ChunkInsert
	for _, ch := range r.chunks {
		if ch.Chunk.DocumentID != docID {
			kept = append(kept, ch)
		}
	}
	r.chunks = kept
	return nil
}

func (r *memKnowledgeRepo) FindDynamicDocument(_ context.Context, entityKey, patchVersion string) (*model.KnowledgeDocument, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entityKey = strings.ToLower(strings.TrimSpace(entityKey))
	patchVersion = strings.TrimSpace(patchVersion)
	for _, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion &&
			d.EntityKey == entityKey &&
			d.PatchVersion == patchVersion &&
			d.Status == model.DocStatusReady {
			cp := *d
			return &cp, nil
		}
	}
	return nil, repo.ErrNotFound
}

func (r *memKnowledgeRepo) UpsertDynamicDocument(_ context.Context, doc *model.KnowledgeDocument, chunks []repo.ChunkInsert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	doc.DocType = model.DocTypeDynamicChampion
	doc.Visibility = model.VisibilityPublic
	doc.EntityKey = strings.ToLower(strings.TrimSpace(doc.EntityKey))
	doc.PatchVersion = strings.TrimSpace(doc.PatchVersion)
	doc.Status = model.DocStatusReady
	doc.ChunkCount = len(chunks)
	if doc.ID == "" {
		doc.ID = uuid.NewString()
	}

	// 删除该英雄旧文档及旧分块
	var oldIDs = make(map[string]struct{})
	for id, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion && d.EntityKey == doc.EntityKey {
			oldIDs[id] = struct{}{}
			delete(r.docs, id)
		}
	}
	if len(oldIDs) > 0 {
		var kept []repo.ChunkInsert
		for _, ch := range r.chunks {
			if _, drop := oldIDs[ch.Chunk.DocumentID]; !drop {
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
		chunks[i].Chunk.UserID = nil
		if chunks[i].Chunk.ID == "" {
			chunks[i].Chunk.ID = uuid.NewString()
		}
	}
	r.chunks = append(r.chunks, chunks...)
	return nil
}

func (r *memKnowledgeRepo) MarkStaleDynamicDocuments(_ context.Context, activePatch string) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	for _, d := range r.docs {
		if d.DocType == model.DocTypeDynamicChampion && d.Status == model.DocStatusReady && d.PatchVersion != activePatch {
			d.Status = model.DocStatusStale
			count++
		}
	}
	return count, nil
}

func (r *memKnowledgeRepo) BatchInsertChunks(_ context.Context, chunks []repo.ChunkInsert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.chunks = append(r.chunks, chunks...)
	return nil
}

func (r *memKnowledgeRepo) SearchSimilarChunks(_ context.Context, userID, activePatch string, queryEmbedding []float64, topK int, minScore float64) ([]model.RetrievedChunk, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	activePatch = strings.TrimSpace(activePatch)
	var scored []model.RetrievedChunk
	for _, item := range r.chunks {
		d := r.docs[item.Chunk.DocumentID]
		if d == nil || d.Status != model.DocStatusReady {
			continue
		}
		if d.DocType == model.DocTypeDynamicChampion && (activePatch == "" || d.PatchVersion != activePatch) {
			continue
		}
		if item.Chunk.Visibility != model.VisibilityPublic && (item.Chunk.UserID == nil || *item.Chunk.UserID != userID) {
			continue
		}
		score := cosineSim(queryEmbedding, item.Embedding)
		if score >= minScore {
			scored = append(scored, model.RetrievedChunk{
				ID:         item.Chunk.ID,
				DocumentID: item.Chunk.DocumentID,
				Visibility: item.Chunk.Visibility,
				Heading:    item.Chunk.Heading,
				Content:    item.Chunk.Content,
				Score:      score,
			})
		}
	}
	sort.Slice(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if topK > 0 && len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, nil
}

func (r *memKnowledgeRepo) SearchKeywordChunks(_ context.Context, userID, activePatch string, keywords []string, topK int) ([]model.RetrievedChunk, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	activePatch = strings.TrimSpace(activePatch)
	var scored []model.RetrievedChunk
	for _, item := range r.chunks {
		d := r.docs[item.Chunk.DocumentID]
		if d == nil || d.Status != model.DocStatusReady {
			continue
		}
		if d.DocType == model.DocTypeDynamicChampion && (activePatch == "" || d.PatchVersion != activePatch) {
			continue
		}
		if item.Chunk.Visibility != model.VisibilityPublic && (item.Chunk.UserID == nil || *item.Chunk.UserID != userID) {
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
			scored = append(scored, model.RetrievedChunk{
				ID:         item.Chunk.ID,
				DocumentID: item.Chunk.DocumentID,
				Visibility: item.Chunk.Visibility,
				Heading:    item.Chunk.Heading,
				Content:    item.Chunk.Content,
				Score:      score,
			})
		}
	}
	sort.Slice(scored, func(i, j int) bool { return scored[i].Score > scored[j].Score })
	if topK > 0 && len(scored) > topK {
		scored = scored[:topK]
	}
	return scored, nil
}

func cosineSim(a, b []float64) float64 {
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

func TestRAGKnowledgeIsolationAndAutoInjection(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	jwtMgr, err := auth.NewJWTManager("rag-test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}

	log := zap.NewNop()
	userRepo := newMemUserRepo()
	convRepo := newMemConvRepo()
	kRepo := newMemKnowledgeRepo()
	embedder := &stubEmbedder{}
	retriever := rag.NewRetriever(embedder, kRepo, 3, 0.2, log)
	kSvc := service.NewKnowledgeService(kRepo, embedder, retriever, log, 800)

	guideCM := &mockChatModel{generateResp: sampleGuideJSON}
	authSvc := service.NewAuthService(userRepo, jwtMgr)
	guideSvc := service.NewGuideService(guideCM, reg, log, service.WithGuideRAG(retriever))
	chatSvc := service.NewChatService(convRepo, guideCM, reg, log, "qwen4-max", 20, service.WithChatRAG(retriever))

	r := router.New(router.Dependencies{
		Logger:           log,
		JWTManager:       jwtMgr,
		PromptRegistry:   reg,
		AuthHandler:      handler.NewAuthHandler(authSvc, log),
		ChatHandler:      handler.NewChatHandler(chatSvc, log),
		GuideHandler:     handler.NewGuideHandler(guideSvc, log),
		KnowledgeHandler: handler.NewKnowledgeHandler(kSvc, log),
		Debug:            false,
	})

	// 注册 Alice 与 Bob
	wA := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"alice_rag","password":"password123"}`)
	var resA struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wA.Body.Bytes(), &resA)
	tokenA := resA.Data.Token

	wB := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"bob_rag","password":"password123"}`)
	var resB struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wB.Body.Bytes(), &resB)
	tokenB := resB.Data.Token

	// 1. RBAC 校验：普通用户 Alice 尝试导入公共文档和同步版本号必须返回 403 Forbidden
	pubBody := `{"title":"4.0公共攻略","visibility":"public","content":"## 英雄攻略\n### 虚空之女·卡莎\n卡莎优先拿秘术冲拳，配合海妖杀手无限刷技能。\n### 无畏战车·厄加特\n厄加特核心海克斯装甲冲击。"}`
	wForbiddenPub := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/documents", tokenA, pubBody)
	if wForbiddenPub.Code != http.StatusForbidden {
		t.Fatalf("non-admin public ingest should be 403, got %d: %s", wForbiddenPub.Code, wForbiddenPub.Body.String())
	}
	wForbiddenSync := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/sync-patch", tokenA, `{}`)
	if wForbiddenSync.Code != http.StatusForbidden {
		t.Fatalf("non-admin sync-patch should be 403, got %d: %s", wForbiddenSync.Code, wForbiddenSync.Body.String())
	}

	// 签发管理员 Token 导入公共文档
	adminToken, _, err := jwtMgr.GenerateToken("admin-1", "root", model.UserRoleAdmin)
	if err != nil {
		t.Fatalf("generate admin token failed: %v", err)
	}
	wPub := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/documents", adminToken, pubBody)
	if wPub.Code != http.StatusOK {
		t.Fatalf("admin ingest public doc status = %d, body = %s", wPub.Code, wPub.Body.String())
	}

	// 普通用户 Alice 可以正常导入自己的私有笔记
	privBody := `{"title":"Alice私有笔记","visibility":"private","content":"## 个人笔记\n### 私有笔记大树\n这是Alice独享的大树私有笔记。"}`
	wPriv := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/documents", tokenA, privBody)
	if wPriv.Code != http.StatusOK {
		t.Fatalf("ingest private doc status = %d, body = %s", wPriv.Code, wPriv.Body.String())
	}

	// 2. 检索隔离校验：Alice 可以搜到私有笔记，Bob 只能搜到公共文档、搜不到 Alice 的私有笔记
	wSearchA := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/search", tokenA, `{"query":"私有笔记 大树","top_k":3}`)
	if !strings.Contains(wSearchA.Body.String(), "Alice独享的大树私有笔记") {
		t.Errorf("Alice should retrieve her own private note, got: %s", wSearchA.Body.String())
	}

	wSearchB := doJSONRequest(r, http.MethodPost, "/api/v1/knowledge/search", tokenB, `{"query":"私有笔记 大树","top_k":3}`)
	if strings.Contains(wSearchB.Body.String(), "Alice独享的大树私有笔记") {
		t.Errorf("isolation breach: Bob retrieved Alice's private note: %s", wSearchB.Body.String())
	}

	// 3. 验证单英雄攻略自动检索知识库并注入 reference_data 到主模型提示词
	wGuide := doJSONRequest(r, http.MethodPost, "/api/v1/guides/champion", tokenB, `{"champion":"卡莎","stream":false}`)
	if wGuide.Code != http.StatusOK {
		t.Fatalf("guide with rag status = %d, body = %s", wGuide.Code, wGuide.Body.String())
	}
	sentPrompt := guideCM.lastMessages[len(guideCM.lastMessages)-1].Content
	if !strings.Contains(sentPrompt, "参考数据 / 知识库资料") || !strings.Contains(sentPrompt, "秘术冲拳") {
		t.Errorf("expected RAG reference_data injected into guide prompt, got:\n%s", sentPrompt)
	}
}
