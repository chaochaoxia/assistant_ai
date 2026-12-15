package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/ai/guard"
	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/storage"
	"assistant_ai/internal/repo"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/schema"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type memAttachmentRepo struct {
	mu   sync.RWMutex
	byID map[string]*model.Attachment
}

func newMemAttachmentRepo() *memAttachmentRepo {
	return &memAttachmentRepo{byID: make(map[string]*model.Attachment)}
}

func (r *memAttachmentRepo) Create(_ context.Context, att *model.Attachment) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	att.CreatedAt = time.Now()
	cp := *att
	r.byID[att.ID] = &cp
	return nil
}

func (r *memAttachmentRepo) FindByID(_ context.Context, userID, id string) (*model.Attachment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	att, ok := r.byID[id]
	if !ok || att.UserID != userID {
		return nil, repo.ErrNotFound
	}
	cp := *att
	return &cp, nil
}

func (r *memAttachmentRepo) FindByIDs(_ context.Context, userID string, ids []string) ([]model.Attachment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []model.Attachment
	for _, id := range ids {
		if att, ok := r.byID[id]; ok && att.UserID == userID {
			out = append(out, *att)
		}
	}
	return out, nil
}

func (r *memAttachmentRepo) ListExpired(_ context.Context, before time.Time, limit int) ([]model.Attachment, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []model.Attachment
	for _, att := range r.byID {
		if att.CreatedAt.Before(before) {
			out = append(out, *att)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (r *memAttachmentRepo) DeleteByIDs(_ context.Context, ids []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		delete(r.byID, id)
	}
	return nil
}

func makeSamplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 100, B: 50, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png failed: %v", err)
	}
	return buf.Bytes()
}

func uploadMultipart(t *testing.T, r *gin.Engine, token, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write multipart failed: %v", err)
	}
	_ = writer.Close()

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.ServeHTTP(w, req)
	return w
}

func TestMultimodalUploadChatMemoryAndScreenshotAugmentPick(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	blocked, err := guard.LoadBlockedMatcher("configs/blocked_words.txt")
	if err != nil {
		t.Fatalf("LoadBlockedMatcher failed: %v", err)
	}
	dict, err := guard.LoadDictionary("configs/lol_dictionary.yaml")
	if err != nil {
		t.Fatalf("LoadDictionary failed: %v", err)
	}
	jwtMgr, err := auth.NewJWTManager("mm-test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}
	localStore, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage failed: %v", err)
	}

	userRepo := newMemUserRepo()
	convRepo := newMemConvRepo()
	attRepo := newMemAttachmentRepo()
	log := zap.NewNop()

	fileSvc := service.NewFileService(attRepo, localStore, 5*1024*1024, 3)
	chatCM := &mockChatModel{generateResp: "图中厄加特建议拿【装甲冲击】，配合心之钢与护甲装伤害极高。"}
	guideCM := &mockChatModel{generateResp: samplePickJSON}

	inputGuard := guard.NewInputGuard(blocked, dict, nil, reg, log, false, 5*time.Second)
	authSvc := service.NewAuthService(userRepo, jwtMgr)
	chatSvc := service.NewChatService(
		convRepo, chatCM, reg, log, "qwen4-max", 20,
		service.WithChatPipeline(inputGuard, nil),
		service.WithChatMultimodal(chatCM, fileSvc),
	)
	guideSvc := service.NewGuideService(
		guideCM, reg, log,
		service.WithGuidePersistence(convRepo, "qwen4-max", 20),
		service.WithGuidePipeline(inputGuard, nil),
		service.WithGuideMultimodal(guideCM, fileSvc),
	)

	r := router.New(router.Dependencies{
		Logger:         log,
		JWTManager:     jwtMgr,
		PromptRegistry: reg,
		AuthHandler:    handler.NewAuthHandler(authSvc, log),
		ChatHandler:    handler.NewChatHandler(chatSvc, log),
		GuideHandler:   handler.NewGuideHandler(guideSvc, log),
		FileHandler:    handler.NewFileHandler(fileSvc, log),
		Debug:          false,
	})

	// 注册 Alice 与 Bob
	wA := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"alice_mm","password":"password123"}`)
	var resA struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wA.Body.Bytes(), &resA)
	tokenA := resA.Data.Token

	wB := doJSONRequest(r, http.MethodPost, "/api/v1/auth/register", "", `{"username":"bob_mm","password":"password123"}`)
	var resB struct {
		Data service.AuthResult `json:"data"`
	}
	_ = json.Unmarshal(wB.Body.Bytes(), &resB)
	tokenB := resB.Data.Token

	// 1. 伪装成 .png 的纯文本文件应被真实 MIME 校验拦截（400）
	wFake := uploadMultipart(t, r, tokenA, "fake.png", []byte("not a real png file"))
	if wFake.Code != http.StatusBadRequest {
		t.Fatalf("fake png upload status = %d, want 400 (body: %s)", wFake.Code, wFake.Body.String())
	}

	// 2. Alice 上传真实 PNG 截图
	pngBytes := makeSamplePNG(t)
	wUp := uploadMultipart(t, r, tokenA, "augment_screen.png", pngBytes)
	if wUp.Code != http.StatusOK {
		t.Fatalf("png upload status = %d, want 200 (body: %s)", wUp.Code, wUp.Body.String())
	}
	var upResp struct {
		Data model.Attachment `json:"data"`
	}
	_ = json.Unmarshal(wUp.Body.Bytes(), &upResp)
	fileID := upResp.Data.ID
	if fileID == "" || upResp.Data.MimeType != "image/png" {
		t.Fatalf("unexpected attachment: %+v", upResp.Data)
	}

	// 3. 多用户附件隔离：Bob 无法预览或引用 Alice 上传的截图
	wBobGet := doJSONRequest(r, http.MethodGet, "/api/v1/files/"+fileID, tokenB, "")
	if wBobGet.Code != http.StatusNotFound {
		t.Fatalf("Bob GET Alice's file status = %d, want 404", wBobGet.Code)
	}
	wBobPick := doJSONRequest(r, http.MethodPost, "/api/v1/guides/augment-pick", tokenB, `{"image_ids":["`+fileID+`"],"stream":false}`)
	if wBobPick.Code != http.StatusNotFound {
		t.Fatalf("Bob augment-pick using Alice's file status = %d, want 404 (body: %s)", wBobPick.Code, wBobPick.Body.String())
	}

	// 4. Alice 多轮对话：第 1 轮发图 + 短文案“选哪个？”
	wConv := doJSONRequest(r, http.MethodPost, "/api/v1/conversations", tokenA, `{"scene":"chat"}`)
	var convResp struct {
		Data model.Conversation `json:"data"`
	}
	_ = json.Unmarshal(wConv.Body.Bytes(), &convResp)
	convID := convResp.Data.ID

	wTurn1 := doJSONRequest(r, http.MethodPost, "/api/v1/conversations/"+convID+"/messages", tokenA, `{"content":"选哪个？","image_ids":["`+fileID+`"],"stream":false}`)
	if wTurn1.Code != http.StatusOK {
		t.Fatalf("turn 1 multimodal chat status = %d, body = %s", wTurn1.Code, wTurn1.Body.String())
	}
	// 验证 Eino UserInputMultiContent 正确拼装（清空 Content，包含 1 个 Text + 1 个 ImageURL）
	lastTurn1Msg := chatCM.lastMessages[len(chatCM.lastMessages)-1]
	if lastTurn1Msg.Content != "" || len(lastTurn1Msg.UserInputMultiContent) != 2 {
		t.Fatalf("turn 1 user msg should use UserInputMultiContent (len=2, empty Content), got content=%q parts=%d",
			lastTurn1Msg.Content, len(lastTurn1Msg.UserInputMultiContent))
	}
	if lastTurn1Msg.UserInputMultiContent[1].Type != schema.ChatMessagePartTypeImageURL ||
		lastTurn1Msg.UserInputMultiContent[1].Image == nil ||
		lastTurn1Msg.UserInputMultiContent[1].Image.Base64Data == nil {
		t.Fatalf("expected raw Base64Data image part, got %+v", lastTurn1Msg.UserInputMultiContent[1])
	}

	// 5. Alice 第 2 轮纯文字追问：验证历史不重复传旧图片 Base64，只保留文本 + “[用户此前上传了1张游戏截图]”
	chatCM.generateResp = "下一件直接补千变者贾修叠加护甲即可。"
	wTurn2 := doJSONRequest(r, http.MethodPost, "/api/v1/conversations/"+convID+"/messages", tokenA, `{"content":"那下一件装备出什么？","stream":false}`)
	if wTurn2.Code != http.StatusOK {
		t.Fatalf("turn 2 follow-up chat status = %d, body = %s", wTurn2.Code, wTurn2.Body.String())
	}
	for i, m := range chatCM.lastMessages {
		if len(m.UserInputMultiContent) > 0 {
			t.Errorf("turn 2 message[%d] must NOT re-send historical image Base64", i)
		}
	}
	if !strings.Contains(chatCM.lastMessages[1].Content, "[用户此前上传了1张游戏截图]") {
		t.Errorf("turn 2 history should include attachment marker, got: %q", chatCM.lastMessages[1].Content)
	}

	// 6. 局内海克斯三选一纯截图模式（不手打 champion / tier / options）
	wPick := doJSONRequest(r, http.MethodPost, "/api/v1/guides/augment-pick", tokenA, `{"conversation_id":"`+convID+`","image_ids":["`+fileID+`"],"stream":false}`)
	if wPick.Code != http.StatusOK {
		t.Fatalf("screenshot augment-pick status = %d, body = %s", wPick.Code, wPick.Body.String())
	}
	if !strings.Contains(wPick.Body.String(), `"best_pick":"装甲冲击"`) {
		t.Errorf("unexpected screenshot augment-pick response: %s", wPick.Body.String())
	}
	pickUserMsg := guideCM.lastMessages[len(guideCM.lastMessages)-1]
	if len(pickUserMsg.UserInputMultiContent) != 2 {
		t.Errorf("expected screenshot attached to augment-pick user message, got parts=%d", len(pickUserMsg.UserInputMultiContent))
	}
}
