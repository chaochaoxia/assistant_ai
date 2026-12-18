package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"assistant_ai/internal/config"
	"github.com/redis/go-redis/v9"
)

// RedisCache 封装 go-redis 客户端，供 MCP Server 与主服务复用（如版本缓存、MCP 抓取数据 TTL 缓存）。
type RedisCache struct {
	client *redis.Client
}

// NewRedis 初始化 Redis 客户端并校验连通性。
func NewRedis(cfg config.RedisConfig) (*RedisCache, error) {
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		addr = "127.0.0.1:6379"
	}
	client := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  cfg.DialTimeout,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis %s failed: %w", addr, err)
	}
	return &RedisCache{client: client}, nil
}

// Raw 返回底层 *redis.Client。
func (c *RedisCache) Raw() *redis.Client {
	if c == nil {
		return nil
	}
	return c.client
}

// Ping 检查 Redis 连通性。
func (c *RedisCache) Ping(ctx context.Context) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("redis is not initialized")
	}
	return c.client.Ping(ctx).Err()
}

// Close 关闭 Redis 连接。
func (c *RedisCache) Close() error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Close()
}

// GetString 读取字符串缓存；未命中时返回 ("", false, nil)。
func (c *RedisCache) GetString(ctx context.Context, key string) (string, bool, error) {
	if c == nil || c.client == nil {
		return "", false, nil
	}
	val, err := c.client.Get(ctx, key).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", false, nil
		}
		return "", false, err
	}
	return val, true, nil
}

// SetString 写入字符串缓存并设置 TTL。
func (c *RedisCache) SetString(ctx context.Context, key, val string, ttl time.Duration) error {
	if c == nil || c.client == nil {
		return nil
	}
	return c.client.Set(ctx, key, val, ttl).Err()
}

var incrWithTTLScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return current
`)

// IncrWithTTL 原子递增计数器并在首次创建时设置过期时间（供限流与每日配额使用）。
func (c *RedisCache) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	if c == nil || c.client == nil {
		return 0, fmt.Errorf("redis is not initialized")
	}
	ms := ttl.Milliseconds()
	if ms <= 0 {
		ms = 60_000
	}
	return incrWithTTLScript.Run(ctx, c.client, []string{key}, ms).Int64()
}

// GetInt 读取整数计数器当前值；键不存在时返回 (0, nil)。
func (c *RedisCache) GetInt(ctx context.Context, key string) (int64, error) {
	if c == nil || c.client == nil {
		return 0, fmt.Errorf("redis is not initialized")
	}
	val, err := c.client.Get(ctx, key).Int64()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, nil
		}
		return 0, err
	}
	return val, nil
}

// GetJSON 读取并反序列化 JSON 缓存。
func GetJSON[T any](ctx context.Context, c *RedisCache, key string) (*T, bool, error) {
	raw, hit, err := c.GetString(ctx, key)
	if err != nil || !hit {
		return nil, false, err
	}
	var out T
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, false, err
	}
	return &out, true, nil
}

// SetJSON 序列化对象并写入 Redis 缓存。
func SetJSON(ctx context.Context, c *RedisCache, key string, val any, ttl time.Duration) error {
	if c == nil || c.client == nil {
		return nil
	}
	data, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.SetString(ctx, key, string(data), ttl)
}
