package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter is the authentication rate-limiting contract.
type Limiter interface {
	Allow(ctx context.Context, key string) bool
}

// Memory is a process-local fixed-window limiter. It is used in development,
// tests and whenever Redis is unavailable.
type Memory struct {
	mu       sync.Mutex
	window   time.Duration
	limit    int
	attempts map[string][]time.Time
	now      func() time.Time
}

func NewMemory(limit int, window time.Duration) *Memory {
	return &Memory{limit: limit, window: window, attempts: map[string][]time.Time{}, now: time.Now}
}

func (m *Memory) Allow(_ context.Context, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	cutoff := now.Add(-m.window)
	kept := m.attempts[key][:0]
	for _, t := range m.attempts[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= m.limit {
		m.attempts[key] = kept
		return false
	}
	m.attempts[key] = append(kept, now)
	return true
}

// Redis is a distributed fixed-window limiter. On Redis errors it falls back to
// a local limiter so authentication remains available during a cache outage.
type Redis struct {
	client   *redis.Client
	limit    int
	window   time.Duration
	fallback *Memory
	prefix   string
	timeout  time.Duration
}

var redisScript = redis.NewScript(`
local current = redis.call('INCR', KEYS[1])
if current == 1 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return current
`)

func NewRedis(ctx context.Context, url string, limit int, window time.Duration) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(opts)
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, err
	}
	return &Redis{
		client: client, limit: limit, window: window,
		fallback: NewMemory(limit, window), prefix: "sewio:ratelimit:", timeout: 2 * time.Second,
	}, nil
}

func (r *Redis) Allow(ctx context.Context, key string) bool {
	sum := sha256.Sum256([]byte(key))
	redisKey := r.prefix + hex.EncodeToString(sum[:])
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	value, err := redisScript.Run(callCtx, r.client, []string{redisKey}, r.window.Milliseconds()).Int64()
	if err != nil {
		slog.Warn("redis rate limiter unavailable; using local fallback", "error", err)
		return r.fallback.Allow(ctx, key)
	}
	return value <= int64(r.limit)
}

func (r *Redis) Close() error {
	return r.client.Close()
}

// Compile-time checks.
var (
	_ Limiter = (*Memory)(nil)
	_ Limiter = (*Redis)(nil)
)
