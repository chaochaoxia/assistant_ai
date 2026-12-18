package ratelimit

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
)

// CounterStore 抽象原子自增计数存储（默认由 *cache.RedisCache 实现，便于离线单测注入内存实现）。
type CounterStore interface {
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error)
}

// CounterReader 为可选只读计数查询接口（用于查询游客剩余次数而不消耗配额）。
type CounterReader interface {
	GetInt(ctx context.Context, key string) (int64, error)
}

// Decision 描述单次限流或配额检查的结果。
type Decision struct {
	Allowed    bool
	Used       int
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

type memGuestEntry struct {
	count     int64
	expiresAt time.Time
}

// Limiter 基于 Redis 原子计数器提供分钟级限流、单用户每日配额与游客单功能体验次数检查。
type Limiter struct {
	store    CounterStore
	log      *zap.Logger
	now      func() time.Time
	memMu    sync.Mutex
	memGuest map[string]memGuestEntry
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
		Used:       int(count),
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
		Used:       int(count),
		Limit:      limit,
		Remaining:  remaining,
		RetryAfter: retryAfter,
	}
}

// AllowGuestFeature 校验并消耗 1 次游客单功能免费体验额度（如 chat / champion_guide / augment_pick 各限 3 次）。
// 优先使用 Redis 原子计数；若 Redis 未配置或短暂不可用，则降级到进程内内存计数以确保游客体验限制始终生效。
func (l *Limiter) AllowGuestFeature(ctx context.Context, feature, subject string, limit int, ttl time.Duration) Decision {
	if l == nil || limit <= 0 {
		return Decision{Allowed: true, Limit: limit, Remaining: limit}
	}
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	key := guestFeatureKey(feature, subject)

	var (
		count int64
		err   error
	)
	if l.store != nil {
		count, err = l.store.IncrWithTTL(ctx, key, ttl)
		if err != nil {
			l.log.Warn("guest quota redis error; falling back to local memory",
				zap.String("feature", feature),
				zap.Error(err),
			)
			count = l.incrMemGuest(key, ttl)
		}
	} else {
		count = l.incrMemGuest(key, ttl)
	}

	used := int(count)
	if used > limit {
		used = limit
	}
	remaining := limit - int(count)
	if remaining < 0 {
		remaining = 0
	}
	return Decision{
		Allowed:   int(count) <= limit,
		Used:      used,
		Limit:     limit,
		Remaining: remaining,
	}
}

// PeekGuestFeature 只读查询游客某功能的已用与剩余体验次数（不递增计数器）。
func (l *Limiter) PeekGuestFeature(ctx context.Context, feature, subject string, limit int) Decision {
	if l == nil || limit <= 0 {
		return Decision{Allowed: true, Used: 0, Limit: limit, Remaining: limit}
	}
	key := guestFeatureKey(feature, subject)

	var count int64
	if reader, ok := l.store.(CounterReader); ok && reader != nil {
		val, err := reader.GetInt(ctx, key)
		if err != nil {
			l.log.Warn("peek guest quota redis error; falling back to local memory",
				zap.String("feature", feature),
				zap.Error(err),
			)
			count = l.peekMemGuest(key)
		} else {
			count = val
		}
	} else {
		count = l.peekMemGuest(key)
	}

	if count < 0 {
		count = 0
	}
	used := int(count)
	if used > limit {
		used = limit
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	return Decision{
		Allowed:   remaining > 0,
		Used:      used,
		Limit:     limit,
		Remaining: remaining,
	}
}

func (l *Limiter) incrMemGuest(key string, ttl time.Duration) int64 {
	l.memMu.Lock()
	defer l.memMu.Unlock()
	if l.memGuest == nil {
		l.memGuest = make(map[string]memGuestEntry)
	}
	now := l.now()
	entry, ok := l.memGuest[key]
	if !ok || now.After(entry.expiresAt) {
		entry = memGuestEntry{
			count:     0,
			expiresAt: now.Add(ttl),
		}
	}
	entry.count++
	l.memGuest[key] = entry
	return entry.count
}

func (l *Limiter) peekMemGuest(key string) int64 {
	l.memMu.Lock()
	defer l.memMu.Unlock()
	if l.memGuest == nil {
		return 0
	}
	entry, ok := l.memGuest[key]
	if !ok || l.now().After(entry.expiresAt) {
		return 0
	}
	return entry.count
}

func guestFeatureKey(feature, subject string) string {
	return fmt.Sprintf("rl:guest:%s:%s", sanitizeKeyPart(feature), sanitizeKeyPart(subject))
}

func sanitizeKeyPart(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "anonymous"
	}
	return strings.ReplaceAll(s, ":", "_")
}
