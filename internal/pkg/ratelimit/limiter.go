package ratelimit

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
)

// CounterStore 抽象原子自增计数存储（默认由 *cache.RedisCache 实现，便于离线单测注入内存实现）。
type CounterStore interface {
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// Decision 描述单次限流或配额检查的结果。
type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

// Limiter 基于 Redis 原子计数器提供分钟级限流与单用户每日配额检查。
type Limiter struct {
	store CounterStore
	log   *zap.Logger
	now   func() time.Time
}

// NewLimiter 创建限流与配额检查器。
func NewLimiter(store CounterStore, log *zap.Logger) *Limiter {
	if log == nil {
		log = zap.L()
	}
	return &Limiter{
		store: store,
		log:   log,
		now:   time.Now,
	}
}

// AllowPerMinute 按分钟窗口限制指定 scope + subject 的请求频率（limit <= 0 时不限制）。
func (l *Limiter) AllowPerMinute(ctx context.Context, scope, subject string, limit int) Decision {
	if l == nil || l.store == nil || limit <= 0 {
		return Decision{Allowed: true, Limit: limit, Remaining: limit}
	}
	subject = sanitizeKeyPart(subject)
	now := l.now()
	bucket := now.Unix() / 60
	key := fmt.Sprintf("rl:min:%s:%s:%d", scope, subject, bucket)
	ttl := 70 * time.Second

	count, err := l.store.IncrWithTTL(ctx, key, ttl)
	if err != nil {
		// Fail-Open：Redis 短暂不可用时优雅降级放行，避免误杀正常请求
		l.log.Warn("rate limiter redis error; failing open", zap.String("scope", scope), zap.Error(err))
		return Decision{Allowed: true, Limit: limit, Remaining: limit}
	}

	remaining := limit - int(count)
	if remaining < 0 {
		remaining = 0
	}
	retryAfter := time.Duration(60-now.Second()) * time.Second
	if retryAfter <= 0 {
		retryAfter = time.Second
	}
	return Decision{
		Allowed:    int(count) <= limit,
		Limit:      limit,
		Remaining:  remaining,
		RetryAfter: retryAfter,
	}
}

// AllowDaily 按自然日（本地时区 YYYYMMDD）限制指定 scope + subject 的每日调用配额（limit <= 0 时不限制）。
func (l *Limiter) AllowDaily(ctx context.Context, scope, subject string, limit int) Decision {
	if l == nil || l.store == nil || limit <= 0 {
		return Decision{Allowed: true, Limit: limit, Remaining: limit}
	}
	subject = sanitizeKeyPart(subject)
	now := l.now()
	dayKey := now.Format("20060102")
	key := fmt.Sprintf("rl:day:%s:%s:%s", scope, subject, dayKey)

	nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location())
	ttl := time.Until(nextMidnight) + time.Hour
	if ttl < time.Hour {
		ttl = 25 * time.Hour
	}

	count, err := l.store.IncrWithTTL(ctx, key, ttl)
	if err != nil {
		l.log.Warn("daily quota redis error; failing open", zap.String("scope", scope), zap.Error(err))
		return Decision{Allowed: true, Limit: limit, Remaining: limit}
	}

	remaining := limit - int(count)
	if remaining < 0 {
		remaining = 0
	}
	retryAfter := time.Until(nextMidnight)
	if retryAfter <= 0 {
		retryAfter = time.Minute
	}
	return Decision{
		Allowed:    int(count) <= limit,
		Limit:      limit,
		Remaining:  remaining,
		RetryAfter: retryAfter,
	}
}

func sanitizeKeyPart(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "anonymous"
	}
	return strings.ReplaceAll(s, ":", "_")
}
