package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// ---------- 内存测试仓储（严格模拟 user_id 隔离语义） ----------

type memUserRepo struct {
	mu    sync.RWMutex
	byID  map[string]*model.User
	byKey map[string]*model.User
}

func newMemUserRepo() *memUserRepo {
	return &memUserRepo{
		byID:  make(map[string]*model.User),
		byKey: make(map[string]*model.User),
	}
}

func (r *memUserRepo) Create(_ context.Context, u *model.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byKey[u.Username]; exists {
		return repo.ErrConflict
	}
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	if u.Nickname == "" {
		u.Nickname = u.Username
	}
	now := time.Now()
	u.CreatedAt, u.UpdatedAt = now, now
	cp := *u
	r.byID[u.ID] = &cp
	r.byKey[u.Username] = &cp
	return nil
}

func (r *memUserRepo) FindByUsername(_ context.Context, username string) (*model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.byKey[username]
	if !ok {
		return nil, repo.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *memUserRepo) FindByID(_ context.Context, id string) (*model.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.byID[id]
	if !ok {
		return nil, repo.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

type memConvRepo struct {
	mu    sync.RWMutex
	convs map[string]*model.Conversation
	msgs  map[string][]model.Message
}

func newMemConvRepo() *memConvRepo {
	return &memConvRepo{
		convs: make(map[string]*model.Conversation),
		msgs:  make(map[string][]model.Message),
	}
}

func (r *memConvRepo) CreateConversation(_ context.Context, c *model.Conversation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Title == "" {
		c.Title = model.DefaultConversationTitle
	}
	if c.Scene == "" {
		c.Scene = model.SceneChat
	}
	now := time.Now()
	c.CreatedAt, c.UpdatedAt = now, now
	cp := *c
	r.convs[c.ID] = &cp
	return nil
}

func (r *memConvRepo) CountConversations(_ context.Context, userID string) (int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var n int64
	for _, c := range r.convs {
		if c.UserID == userID {
			n++
		}
	}
	return n, nil
}

func (r *memConvRepo) GetConversation(_ context.Context, userID, convID string) (*model.Conversation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.convs[convID]
	if !ok || c.UserID != userID {
		return nil, repo.ErrNotFound
	}
	cp := *c
	return &cp, nil
}

func (r *memConvRepo) ListConversations(_ context.Context, userID string, _, _ int) ([]model.Conversation, int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var list []model.Conversation
	for _, c := range r.convs {
		if c.UserID == userID {
			list = append(list, *c)
		}
	}
	return list, int64(len(list)), nil
}

func (r *memConvRepo) UpdateConversation(_ context.Context, userID, convID string, updates map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.convs[convID]
	if !ok || c.UserID != userID {
		return repo.ErrNotFound
	}
	if v, ok := updates["title"].(string); ok {
		c.Title = v
	}
	if v, ok := updates["champion"].(string); ok {
		c.Champion = v
	}
	c.UpdatedAt = time.Now()
	return nil
}

func (r *memConvRepo) DeleteConversation(_ context.Context, userID, convID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.convs[convID]
	if !ok || c.UserID != userID {
		return repo.ErrNotFound
	}
	delete(r.convs, convID)
	delete(r.msgs, convID)
	return nil
}

func (r *memConvRepo) CreateMessage(_ context.Context, msg *model.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.convs[msg.ConversationID]
	if !ok || c.UserID != msg.UserID {
		return repo.ErrNotFound
	}
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	msg.CreatedAt = time.Now()
	r.msgs[msg.ConversationID] = append(r.msgs[msg.ConversationID], *msg)
	c.UpdatedAt = msg.CreatedAt
	return nil
}

func (r *memConvRepo) ListMessages(_ context.Context, userID, convID string, limit int) ([]model.Message, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.convs[convID]
	if !ok || c.UserID != userID {
		return nil, repo.ErrNotFound
	}
	all := r.msgs[convID]
	if limit > 0 && len(all) > limit {
		all = all[len(all)-limit:]
	}
	out := make([]model.Message, len(all))
	copy(out, all)
	return out, nil
}

func doJSONRequest(r *gin.Engine, method, path, token, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.ServeHTTP(w, req)
	return w
}

func TestAuthMultiUserIsolationAndMultiTurnChat(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	jwtMgr, err := auth.NewJWTManager("integration-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}

	userRepo := newMemUserRepo()
	convRepo := newMemConvRepo()
	cm := &mockChatModel{
		generateResp: sampleGuideJSON,
		streamChunks: []string{"第三件优先补", "多米尼克领主的致意"},
	}
	log := zap.NewNop()

	authSvc := service.NewAuthService(userRepo, jwtMgr)
	chatSvc := service.NewChatService(convRepo, cm, reg, log, "qwen4-max", 20)
	guideSvc := service.NewGuideService(cm, reg, log, service.WithGuidePersistence(convRepo, "qwen4-max", 20))

	r := router.New(router.Dependencies{
		Logger:         log,
		JWTManager:     jwtMgr,
		PromptRegistry: reg,
		AuthHandler:    handler.NewAuthHandler(authSvc, log),
		ChatHandler:    handler.NewChatHandler(chatSvc, log),
		GuideHandler:   handler.NewGuideHandler(guideSvc, log),
		Debug:          false,
	})

	// 1. 注册用户 Alice 与 Bob
	wA := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"alice","password":"password123","nickname":"艾丽丝"}`)
	if wA.Code != http.StatusOK {
		t.Fatalf("register alice status = %d, body = %s", wA.Code, wA.Body.String())
	}
	var resA struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wA.Body.Bytes(), &resA)
	tokenA := resA.Data.Token

	// 重复注册应返回 409
	wDup := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"alice","password":"password123"}`)
	if wDup.Code != http.StatusConflict {
		t.Fatalf("duplicate register status = %d, want 409", wDup.Code)
	}

	// 错误密码登录返回 401
	wBadLogin := doJSONRequest(r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"alice","password":"wrong"}`)
	if wBadLogin.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password login status = %d, want 401", wBadLogin.Code)
	}

	// 正确密码登录返回 200
	wGoodLogin := doJSONRequest(r, http.MethodPost, "/api/v1/auth/login", "", `{"username":"alice","password":"password123"}`)
	if wGoodLogin.Code != http.StatusOK {
		t.Fatalf("login alice status = %d, body = %s", wGoodLogin.Code, wGoodLogin.Body.String())
	}

	wB := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"bob","password":"password456"}`)
	var resB struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wB.Body.Bytes(), &resB)
	tokenB := resB.Data.Token

	// 2. Alice 创建会话，并在该会话中生成结构化卡莎攻略（conversation_id 持久化）
	wConv := doJSONRequest(r, http.MethodPost, "/api/v1/conversations", tokenA, `{"scene":"champion_guide","champion":"卡莎","band":"五杀摇滚"}`)
	if wConv.Code != http.StatusOK {
		t.Fatalf("create conversation status = %d, body = %s", wConv.Code, wConv.Body.String())
	}
	var convResp struct {
		Data model.Conversation `json:"data"`
	}
	_ = json.Unmarshal(wConv.Body.Bytes(), &convResp)
	convID := convResp.Data.ID

	guideBody := `{"conversation_id":"` + convID + `","champion":"卡莎","band":"五杀摇滚","stream":false}`
	wGuide := doJSONRequest(r, http.MethodPost, "/api/v1/guides/champion", tokenA, guideBody)
	if wGuide.Code != http.StatusOK {
		t.Fatalf("guide with conversation_id status = %d, body = %s", wGuide.Code, wGuide.Body.String())
	}

	// 3. Alice 在同一会话继续流式追问（验证历史攻略已自动注入 Eino history）
	wChat := doJSONRequest(r, http.MethodPost, "/api/v1/conversations/"+convID+"/messages", tokenA, `{"content":"对面三个前排坦克第三件出什么？","stream":true}`)
	if wChat.Code != http.StatusOK {
		t.Fatalf("stream chat status = %d, body = %s", wChat.Code, wChat.Body.String())
	}
	if !strings.Contains(wChat.Body.String(), "多米尼克领主的致意") || !strings.Contains(wChat.Body.String(), "event: done") {
		t.Errorf("unexpected stream chat body: %s", wChat.Body.String())
	}
	// system + 2 history (guide user/assistant) + current user = 4 messages passed to ChatModel
	if len(cm.lastMessages) != 4 {
		t.Errorf("expected 4 messages passed to ChatModel (with prior guide history), got %d", len(cm.lastMessages))
	}

	// 验证 Alice 历史消息共 4 条（攻略问答 2 条 + 追问问答 2 条），且第 2 条带 structured_data
	wMsgs := doJSONRequest(r, http.MethodGet, "/api/v1/conversations/"+convID+"/messages", tokenA, "")
	var msgsResp struct {
		Data struct {
			Items []model.Message `json:"items"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wMsgs.Body.Bytes(), &msgsResp)
	if len(msgsResp.Data.Items) != 4 {
		t.Fatalf("alice messages count = %d, want 4", len(msgsResp.Data.Items))
	}
	if len(msgsResp.Data.Items[1].StructuredData) == 0 {
		t.Error("expected structured_data to be saved on guide assistant message")
	}

	// 4. 多用户强隔离校验：Bob 无法查看/追问/重命名/删除 Alice 的会话，也无法往 Alice 会话写攻略
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/conversations/" + convID + "/messages", ""},
		{http.MethodPost, "/api/v1/conversations/" + convID + "/messages", `{"content":"偷看","stream":false}`},
		{http.MethodPatch, "/api/v1/conversations/" + convID, `{"title":"越权改名"}`},
		{http.MethodDelete, "/api/v1/conversations/" + convID, ""},
		{http.MethodPost, "/api/v1/guides/champion", guideBody},
	} {
		w := doJSONRequest(r, tc.method, tc.path, tokenB, tc.body)
		if w.Code != http.StatusNotFound {
			t.Errorf("isolation breach: Bob %s %s returned %d, want 404 (body: %s)", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestConversationsZeroHeadersWhenAuthDisabled(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	userRepo := newMemUserRepo()
	convRepo := newMemConvRepo()
	guestID := "00000000-0000-0000-0000-000000000001"
	_ = userRepo.Create(context.Background(), &model.User{
		ID:       guestID,
		Username: "dev_guest",
		Nickname: "本地调试访客",
		Status:   model.UserStatusActive,
	})

	log := zap.NewNop()
	cm := &mockChatModel{generateResp: "推荐先出海妖杀手"}
	chatSvc := service.NewChatService(convRepo, cm, reg, log, "qwen4-max", 20)
	r := router.New(router.Dependencies{
		Logger:         log,
		AuthDisabled:   true,
		DefaultUserID:  guestID,
		PromptRegistry: reg,
		ChatHandler:    handler.NewChatHandler(chatSvc, log),
		Debug:          false,
	})

	// 不带任何 Authorization / X-User-ID 直接建会话 + 发消息
	wConv := doJSONRequest(r, http.MethodPost, "/api/v1/conversations", "", `{"scene":"chat","champion":"卡莎"}`)
	if wConv.Code != http.StatusOK {
		t.Fatalf("create conversation without headers status = %d, body = %s", wConv.Code, wConv.Body.String())
	}
	var convResp struct {
		Data model.Conversation `json:"data"`
	}
	_ = json.Unmarshal(wConv.Body.Bytes(), &convResp)
	if convResp.Data.UserID != guestID {
		t.Errorf("conv.UserID = %q, want %q", convResp.Data.UserID, guestID)
	}

	wMsg := doJSONRequest(r, http.MethodPost, "/api/v1/conversations/"+convResp.Data.ID+"/messages", "", `{"content":"卡莎第一件出什么","stream":false}`)
	if wMsg.Code != http.StatusOK {
		t.Fatalf("send message without headers status = %d, body = %s", wMsg.Code, wMsg.Body.String())
	}
}
