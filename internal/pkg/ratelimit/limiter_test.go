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

func (m *memCounterStore) GetInt(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return 0, m.err
	}
	return m.counts[key], nil
}

func TestLimiterGuestFeatureQuota(t *testing.T) {
	store := &memCounterStore{}
	lim := NewLimiter(store, zap.NewNop())
	ctx := context.Background()
	ttl := 30 * 24 * time.Hour

	// 初始查询应为 0/3，剩余 3 次
	if p := lim.PeekGuestFeature(ctx, "chat", "ip:1.2.3.4", 3); !p.Allowed || p.Used != 0 || p.Remaining != 3 {
		t.Fatalf("initial peek unexpected: %+v", p)
	}

	// 实战对话连续 3 次允许，第 4 次拦截
	for i := 1; i <= 3; i++ {
		d := lim.AllowGuestFeature(ctx, "chat", "ip:1.2.3.4", 3, ttl)
		if !d.Allowed || d.Used != i || d.Remaining != 3-i {
			t.Fatalf("chat call %d unexpected: %+v", i, d)
		}
	}
	if d := lim.AllowGuestFeature(ctx, "chat", "ip:1.2.3.4", 3, ttl); d.Allowed || d.Used != 3 || d.Remaining != 0 {
		t.Fatalf("4th chat call should be blocked: %+v", d)
	}
	if p := lim.PeekGuestFeature(ctx, "chat", "ip:1.2.3.4", 3); p.Allowed || p.Used != 3 || p.Remaining != 0 {
		t.Fatalf("exhausted peek unexpected: %+v", p)
	}

	// 英雄攻略与海克斯多选一各自独立计数，不受实战对话已耗尽影响
	if d := lim.AllowGuestFeature(ctx, "champion_guide", "ip:1.2.3.4", 3, ttl); !d.Allowed || d.Remaining != 2 {
		t.Fatalf("champion_guide 1st call should be allowed: %+v", d)
	}
	if d := lim.AllowGuestFeature(ctx, "augment_pick", "ip:1.2.3.4", 3, ttl); !d.Allowed || d.Remaining != 2 {
		t.Fatalf("augment_pick 1st call should be allowed: %+v", d)
	}

	// 无 Redis 时（nil store）降级到本地内存计数依然严格执行 3 次限制
	memLim := NewLimiter(nil, zap.NewNop())
	for i := 1; i <= 3; i++ {
		if d := memLim.AllowGuestFeature(ctx, "chat", "ip:9.9.9.9", 3, ttl); !d.Allowed {
			t.Fatalf("mem fallback call %d should be allowed", i)
		}
	}
	if d := memLim.AllowGuestFeature(ctx, "chat", "ip:9.9.9.9", 3, ttl); d.Allowed {
		t.Fatalf("mem fallback 4th call should be blocked: %+v", d)
	}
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
