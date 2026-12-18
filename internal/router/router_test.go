package router

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"assistant_ai/internal/ai/prompt"
	"assistant_ai/internal/config"
	"assistant_ai/internal/model"
	"assistant_ai/internal/pkg/auth"
	"assistant_ai/internal/pkg/ratelimit"
	"assistant_ai/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestHealthzAndPromptsEndpoint(t *testing.T) {
	reg, err := prompt.LoadFromDir("prompts")
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	r := New(Dependencies{
		Logger:         zap.NewNop(),
		RedisPinger:    func(context.Context) error { return nil },
		MCPPinger:      func(context.Context) error { return errors.New("mcp down") },
		PromptRegistry: reg,
		Debug:          false,
	})

	// 1. 测试 /healthz 与 X-Request-ID 透传（包含 redis 与 mcp 状态）
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-ID", "test-req-001")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("X-Request-ID"); got != "test-req-001" {
		t.Errorf("X-Request-ID header = %q, want %q", got, "test-req-001")
	}
	if !strings.Contains(w.Body.String(), `"redis":"ok"`) || !strings.Contains(w.Body.String(), `"mcp":"unhealthy"`) {
		t.Errorf("expected redis=ok and mcp=unhealthy in /healthz, got: %s", w.Body.String())
	}

	var body response.Body
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal /healthz body failed: %v", err)
	}
	if body.Code != response.CodeOK || body.RequestID != "test-req-001" {
		t.Errorf("unexpected /healthz body: %+v", body)
	}

	// 2. 测试 /api/v1/prompts
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/prompts", nil)
	r.ServeHTTP(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/prompts status = %d, want 200", w2.Code)
	}
	if !strings.Contains(w2.Body.String(), "champion_guide") || !strings.Contains(w2.Body.String(), "augment_pick") {
		t.Errorf("GET /api/v1/prompts missing expected templates: %s", w2.Body.String())
	}
}

func TestPanicRecoveryMiddleware(t *testing.T) {
	r := New(Dependencies{
		Logger: zap.NewNop(),
		Debug:  false,
	})
	r.GET("/panic", func(c *gin.Context) {
		panic("boom")
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("GET /panic status = %d, want 500", w.Code)
	}
	var body response.Body
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal /panic body failed: %v", err)
	}
	if body.Code != response.CodeInternalError {
		t.Errorf("body.Code = %d, want %d", body.Code, response.CodeInternalError)
	}
}

func TestSSEWriter(t *testing.T) {
	r := New(Dependencies{
		Logger: zap.NewNop(),
		Debug:  false,
	})
	r.GET("/stream", func(c *gin.Context) {
		sse, err := response.NewSSEWriter(c)
		if err != nil {
			response.InternalError(c, err.Error())
			return
		}
		_ = sse.SendDelta("卡莎")
		_ = sse.SendDelta("T1")
		_ = sse.SendDone(map[string]int{"tokens": 42})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /stream status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}
	out := w.Body.String()
	for _, want := range []string{"event: delta", `data: {"content":"卡莎"}`, `data: {"content":"T1"}`, "event: done", `data: {"tokens":42}`} {
		if !strings.Contains(out, want) {
			t.Errorf("SSE output missing %q, got:\n%s", want, out)
		}
	}
}

type stubCounterStore struct {
	mu     sync.Mutex
	counts map[string]int64
}

func (s *stubCounterStore) IncrWithTTL(_ context.Context, key string, _ time.Duration) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.counts == nil {
		s.counts = make(map[string]int64)
	}
	s.counts[key]++
	return s.counts[key], nil
}

func (s *stubCounterStore) GetInt(_ context.Context, key string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counts[key], nil
}

func TestGuestFeatureQuotaAndLoginBypass(t *testing.T) {
	jwtMgr, err := auth.NewJWTManager("test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}
	userToken, _, err := jwtMgr.GenerateToken("user-123", "summoner", model.UserRoleUser)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	limiter := ratelimit.NewLimiter(&stubCounterStore{}, zap.NewNop())
	r := New(Dependencies{
		Logger:       zap.NewNop(),
		JWTManager:   jwtMgr,
		AuthDisabled: false,
		GuestUserID:  "00000000-0000-0000-0000-000000000002",
		RateLimiter:  limiter,
		RateLimitConfig: config.RateLimitConfig{
			Enabled:             true,
			RequestsPerMinute:   100,
			AIRequestsPerMinute: 100,
			DailyAIQuota:        200,
			GuestFeatureLimit:   3,
			GuestQuotaTTLDays:   30,
		},
		Debug: false,
	})

	// 1. 游客查询初始额度：三大功能均为 3/3
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/guest/quota", nil)
	req.Header.Set("CF-Connecting-IP", "203.0.113.10")
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"is_guest":true`) || !strings.Contains(w.Body.String(), `"remaining":3`) {
		t.Fatalf("unexpected guest quota response: %d %s", w.Code, w.Body.String())
	}

	// 2. 游客对三大功能各自独立拥有 3 次机会，第 4 次返回 429 + 业务码 42901
	endpoints := []string{
		"/api/v1/guides/champion",
		"/api/v1/guides/augment-pick",
		"/api/v1/conversations/conv-1/messages",
	}
	for _, ep := range endpoints {
		for i := 1; i <= 4; i++ {
			rec := httptest.NewRecorder()
			rq := httptest.NewRequest(http.MethodPost, ep, strings.NewReader(`{}`))
			rq.Header.Set("Content-Type", "application/json")
			rq.Header.Set("CF-Connecting-IP", "203.0.113.10")
			r.ServeHTTP(rec, rq)

			if i <= 3 {
				if rec.Code == http.StatusTooManyRequests || rec.Code == http.StatusUnauthorized {
					t.Fatalf("guest call %d to %s should pass auth & quota, got %d: %s", i, ep, rec.Code, rec.Body.String())
				}
			} else {
				if rec.Code != http.StatusTooManyRequests {
					t.Fatalf("guest 4th call to %s should return 429, got %d: %s", ep, rec.Code, rec.Body.String())
				}
				var b response.Body
				if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
					t.Fatalf("unmarshal 429 body failed: %v", err)
				}
				if b.Code != response.CodeGuestQuotaExceeded {
					t.Fatalf("guest 4th call to %s code = %d, want %d", ep, b.Code, response.CodeGuestQuotaExceeded)
				}
			}
		}
	}

	// 3. 另一 IP 的游客不受影响，依然拥有完整 3 次额度
	wOther := httptest.NewRecorder()
	reqOther := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", strings.NewReader(`{}`))
	reqOther.Header.Set("Content-Type", "application/json")
	reqOther.Header.Set("CF-Connecting-IP", "203.0.113.99")
	r.ServeHTTP(wOther, reqOther)
	if wOther.Code == http.StatusTooManyRequests {
		t.Fatalf("different guest IP should not be blocked: %s", wOther.Body.String())
	}

	// 4. 同一 IP 登录后解除 3 次游客限制
	for i := 1; i <= 5; i++ {
		rec := httptest.NewRecorder()
		rq := httptest.NewRequest(http.MethodPost, "/api/v1/guides/champion", strings.NewReader(`{}`))
		rq.Header.Set("Content-Type", "application/json")
		rq.Header.Set("CF-Connecting-IP", "203.0.113.10")
		rq.Header.Set("Authorization", "Bearer "+userToken)
		r.ServeHTTP(rec, rq)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("logged-in user call %d should bypass guest 3-use limit: %s", i, rec.Body.String())
		}
	}

	// 5. 严格受保护接口对游客依然返回 401
	wAuth := httptest.NewRecorder()
	reqAuth := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge/documents", nil)
	r.ServeHTTP(wAuth, reqAuth)
	if wAuth.Code != http.StatusUnauthorized {
		t.Fatalf("guest access to /knowledge/documents should return 401, got %d", wAuth.Code)
	}
}

func TestRateLimitMiddlewareBlocksExcessRequests(t *testing.T) {
	limiter := ratelimit.NewLimiter(&stubCounterStore{}, zap.NewNop())
	r := New(Dependencies{
		Logger:        zap.NewNop(),
		AuthDisabled:  true,
		DefaultUserID: "u-rl-1",
		RateLimiter:   limiter,
		RateLimitConfig: config.RateLimitConfig{
			Enabled:           true,
			RequestsPerMinute: 2,
		},
		Debug: false,
	})

	for i := 1; i <= 3; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/knowledge/documents", nil)
		r.ServeHTTP(w, req)
		if i <= 2 && w.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d should not be rate limited", i)
		}
		if i == 3 && w.Code != http.StatusTooManyRequests {
			t.Fatalf("request 3 should return 429, got %d: %s", w.Code, w.Body.String())
		}
	}
}
