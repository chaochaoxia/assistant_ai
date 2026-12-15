package ratelimit

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"
)

type memCounterStore struct {
	mu     sync.Mutex
	counts map[string]int64
	err    error
}

func (m *memCounterStore) IncrWithTTL(_ context.Context, key string, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	if m.counts == nil {
		m.counts = make(map[string]int64)
	}
	m.counts[key]++
	return m.counts[key], nil
}

func TestLimiterMinuteAndDailyQuota(t *testing.T) {
	store := &memCounterStore{}
	lim := NewLimiter(store, zap.NewNop())
	ctx := context.Background()

	// 分钟限流：上限 2 次，第 3 次被拒
	if d := lim.AllowPerMinute(ctx, "ai", "u:1", 2); !d.Allowed || d.Remaining != 1 {
		t.Fatalf("1st minute call unexpected: %+v", d)
	}
	if d := lim.AllowPerMinute(ctx, "ai", "u:1", 2); !d.Allowed || d.Remaining != 0 {
		t.Fatalf("2nd minute call unexpected: %+v", d)
	}
	if d := lim.AllowPerMinute(ctx, "ai", "u:1", 2); d.Allowed {
		t.Fatalf("3rd minute call should be blocked: %+v", d)
	}

	// 每日配额：上限 1 次，第 2 次被拒
	if d := lim.AllowDaily(ctx, "upload", "u:1", 1); !d.Allowed || d.Remaining != 0 {
		t.Fatalf("1st daily call unexpected: %+v", d)
	}
	if d := lim.AllowDaily(ctx, "upload", "u:1", 1); d.Allowed {
		t.Fatalf("2nd daily call should be blocked: %+v", d)
	}

	// Redis 故障时优雅降级放行（Fail-Open）
	store.err = errors.New("redis down")
	if d := lim.AllowPerMinute(ctx, "ai", "u:1", 1); !d.Allowed {
		t.Fatalf("expected fail-open when redis fails, got %+v", d)
	}
}
