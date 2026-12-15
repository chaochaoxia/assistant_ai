package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"assistant_ai/internal/ai/prompt"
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
		PromptRegistry: reg,
		Debug:          false,
	})

	// 1. 测试 /healthz 与 X-Request-ID 透传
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
