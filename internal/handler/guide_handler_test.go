package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/handler"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/response"
	"assistant_ai/internal/router"
	"assistant_ai/internal/service"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type mockChatModel struct {
	generateResp    string
	streamChunks    []string
	reasoningChunks []string
	finishReason    string
	lastMessages    []*schema.Message
}

func (m *mockChatModel) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.lastMessages = msgs
	return &schema.Message{
		Role:    schema.Assistant,
		Content: m.generateResp,
		ResponseMeta: &schema.ResponseMeta{
			FinishReason: m.finishReason,
			Usage: &schema.TokenUsage{
				PromptTokens:     100,
				CompletionTokens: 200,
				TotalTokens:      300,
			},
		},
	}, nil
}

func (m *mockChatModel) Stream(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.lastMessages = msgs
	sr, sw := schema.Pipe[*schema.Message](len(m.reasoningChunks) + len(m.streamChunks) + 2)
	go func() {
		defer sw.Close()
		for _, r := range m.reasoningChunks {
			sw.Send(&schema.Message{
				Role:             schema.Assistant,
				ReasoningContent: r,
			}, nil)
		}
		for i, c := range m.streamChunks {
			msg := schema.AssistantMessage(c, nil)
			if i == len(m.streamChunks)-1 {
				msg.ResponseMeta = &schema.ResponseMeta{
					FinishReason: m.finishReason,
					Usage: &schema.TokenUsage{
						PromptTokens:     50,
						CompletionTokens: 80,
						TotalTokens:      130,
					},
				}
			}
			sw.Send(msg, nil)
		}
		if len(m.streamChunks) == 0 && m.finishReason != "" {
			sw.Send(&schema.Message{
				Role: schema.Assistant,
				ResponseMeta: &schema.ResponseMeta{
					FinishReason: m.finishReason,
				},
			}, nil)
		}
	}()
	return sr, nil
}

func (m *mockChatModel) BindTools(_ []*schema.ToolInfo) error { return nil }

const sampleGuideJSON = `{
	"champion_name": "虚空之女·卡莎",
	"tier": "T1",
	"summary": "高频攻击特效与技能联动上限极高",
	"priority_augments": {
		"prismatic": [{"name": "秘术冲拳", "priority": "S", "reason": "平A刷全技能CD"}],
		"gold": [{"name": "台风", "priority": "S", "reason": "多目标触发电浆"}],
		"silver": [{"name": "翻倍时间", "priority": "A", "reason": "补充法强蓝量"}]
	},
	"augment_combos": [
		{"combo_name": "秘术特效流", "augments": ["秘术冲拳", "虚幻武器"], "synergy_mechanism": "平A刷技能CD叠加技能触发攻击特效，高频引爆电浆", "recommended_items": ["海妖杀手", "卢安娜的飓风"]}
	],
	"builds": {
		"high_winrate": {"name": "海妖特效流", "starter_items": ["守护者之刃"], "boots": "攻速鞋", "core_items": ["海妖杀手", "鬼索的狂暴之刃", "纳什之牙"], "situational_items": []},
		"fun_build": {"name": "虚幻武器AP炮台流", "required_augments": ["虚幻武器"], "core_items": ["魔宗", "卢登的伙伴"], "how_to_play": "远距离无限进化W轰炸", "risk": "怕强开"}
	},
	"uncertain_notes": []
}`

const samplePickJSON = `{
	"champion_name": "无畏战车·厄加特",
	"tier": "黄金",
	"best_pick": "装甲冲击",
	"ranking": ["装甲冲击", "台风", "老练狙神"],
	"one_line_verdict": "无脑拿装甲冲击，配合护甲装高频爆发",
	"should_reroll": false,
	"reroll_reason": "",
	"options_analysis": [
		{"name": "装甲冲击", "score": 10, "verdict": "必拿", "reason": "无CD护甲爆发极度契合开关W"}
	],
	"next_items": [{"item": "千变者贾修", "reason": "叠加高护甲与团战坦度"}],
	"pivot_to_fun_build": false,
	"fun_build_hint": "",
	"uncertain_notes": []
}`

func setupTestRouter(t *testing.T, cm model.BaseChatModel) (*gin.Engine, string) {
	t.Helper()
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	jwtMgr, err := auth.NewJWTManager("test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}
	token, _, err := jwtMgr.GenerateToken("test-user-id", "tester")
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	log := zap.NewNop()
	svc := service.NewGuideService(cm, reg, log)
	engine := router.New(router.Dependencies{
		Logger:         log,
		JWTManager:     jwtMgr,
		PromptRegistry: reg,
		GuideHandler:   handler.NewGuideHandler(svc, log),
		Debug:          false,
	})
	return engine, token
}

func TestGenerateChampionGuideGuestQuotaAndInvalidToken(t *testing.T) {
	r, _ := setupTestRouter(t, &mockChatModel{generateResp: sampleGuideJSON})

	// 1. 携带无效 Token 依然严格返回 401
	wInvalid := httptest.NewRecorder()
	reqInvalid := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", bytes.NewBufferString(`{"champion":"卡莎"}`))
	reqInvalid.Header.Set("Content-Type", "application/json")
	reqInvalid.Header.Set("Authorization", "Bearer invalid-token")
	r.ServeHTTP(wInvalid, reqInvalid)
	if wInvalid.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d, want 401", wInvalid.Code)
	}

	// 2. 游客免登录免费体验 3 次，第 4 次返回 429 + 业务码 42901
	for i := 1; i <= 4; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", bytes.NewBufferString(`{"champion":"卡莎"}`))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)

		if i <= 3 {
			if w.Code != http.StatusOK {
				t.Fatalf("guest call %d status = %d, want 200 (body: %s)", i, w.Code, w.Body.String())
			}
		} else {
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("guest 4th call status = %d, want 429 (body: %s)", w.Code, w.Body.String())
			}
			var body response.Body
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal 429 body failed: %v", err)
			}
			if body.Code != response.CodeGuestQuotaExceeded {
				t.Fatalf("guest 4th call code = %d, want %d", body.Code, response.CodeGuestQuotaExceeded)
			}
		}
	}
}

func TestGenerateChampionGuideWithAuthDisabled(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}
	log := zap.NewNop()
	svc := service.NewGuideService(&mockChatModel{generateResp: sampleGuideJSON}, reg, log)
	r := router.New(router.Dependencies{
		Logger:         log,
		AuthDisabled:   true,
		PromptRegistry: reg,
		GuideHandler:   handler.NewGuideHandler(svc, log),
		Debug:          false,
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", bytes.NewBufferString(`{"champion":"卡莎","stream":false}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 when auth is disabled (body: %s)", w.Code, w.Body.String())
	}
}

func TestGenerateChampionGuideJSON(t *testing.T) {
	r, token := setupTestRouter(t, &mockChatModel{generateResp: sampleGuideJSON})

	payload := `{"champion":"卡莎","band":"五杀摇滚","enemy_comp":"多前排坦克","stream":false}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body = %s", w.Code, w.Body.String())
	}

	var resp struct {
		Code int                        `json:"code"`
		Data prompt.ChampionGuideOutput `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.Code != response.CodeOK {
		t.Fatalf("code = %d, want 0", resp.Code)
	}
	if resp.Data.ChampionName != "虚空之女·卡莎" || resp.Data.Tier != "T1" || len(resp.Data.AugmentCombos) != 1 || resp.Data.Builds.FunBuild.Name != "虚幻武器AP炮台流" {
		t.Errorf("unexpected guide data: %+v", resp.Data)
	}
}

func TestPickAugmentSSEStream(t *testing.T) {
	mid := len(samplePickJSON) / 2
	r, token := setupTestRouter(t, &mockChatModel{
		streamChunks: []string{samplePickJSON[:mid], samplePickJSON[mid:]},
	})

	payload := `{"champion":"厄加特","tier":"黄金","options":["装甲冲击","台风","老练狙神"],"current_items":["心之钢"],"stream":true}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/augment-pick", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}

	out := w.Body.String()
	for _, want := range []string{"event: delta", "event: result", `"best_pick":"装甲冲击"`, "event: done", `"total_tokens":130`} {
		if !strings.Contains(out, want) {
			t.Errorf("SSE body missing %q, got:\n%s", want, out)
		}
	}
}

func TestGuideValidationErrors(t *testing.T) {
	r, token := setupTestRouter(t, &mockChatModel{})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestPickAugmentSSETruncatedWithReasoning(t *testing.T) {
	r, token := setupTestRouter(t, &mockChatModel{
		reasoningChunks: []string{"正在分析厄加特技能机制..."},
		finishReason:    "length",
	})

	payload := `{"champion":"厄加特","tier":"黄金","options":["装甲冲击","台风","老练狙神"],"stream":true}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guides/augment-pick", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	r.ServeHTTP(w, req)

	out := w.Body.String()
	if strings.Contains(out, "event: reasoning") || strings.Contains(out, "正在分析厄加特技能机制") {
		t.Errorf("SSE output must not expose reasoning stream, got:\n%s", out)
	}
	for _, want := range []string{"event: error", "truncated by max_tokens"} {
		if !strings.Contains(out, want) {
			t.Errorf("SSE output missing %q, got:\n%s", want, out)
		}
	}
}
