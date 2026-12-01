package cache

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Cache is a small byte-oriented cache used for expensive read responses.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	DeletePrefix(ctx context.Context, prefix string) error
	Close() error
}

type entry struct {
	value   []byte
	expires time.Time
}

// Memory is a bounded in-process cache. It is used in tests, local development
// and as a fallback when Redis is unavailable.
type Memory struct {
	mu      sync.Mutex
	entries map[string]entry
	max     int
	now     func() time.Time
}

func NewMemory(maxEntries int) *Memory {
	if maxEntries < 1 {
		maxEntries = 1000
	}
	return &Memory{entries: map[string]entry{}, max: maxEntries, now: time.Now}
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.entries[key]
	if !ok {
		return nil, false
	}
	if !item.expires.IsZero() && m.now().After(item.expires) {
		delete(m.entries, key)
		return nil, false
	}
	return item.value, true
}

func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) >= m.max {
		now := m.now()
		for k, item := range m.entries {
			if !item.expires.IsZero() && now.After(item.expires) {
				delete(m.entries, k)
			}
		}
		for k := range m.entries {
			if len(m.entries) < m.max {
				break
			}
			delete(m.entries, k)
		}
	}
	var expires time.Time
	if ttl > 0 {
		expires = m.now().Add(ttl)
	}
	m.entries[key] = entry{value: value, expires: expires}
	return nil
}

func (m *Memory) DeletePrefix(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.entries {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(m.entries, key)
		}
	}
	return nil
}

func (m *Memory) Close() error { return nil }

// Redis is a distributed cache with a bounded in-process fallback so reads keep
// working during a Redis outage.
type Redis struct {
	client   *redis.Client
	fallback *Memory
	prefix   string
	timeout  time.Duration
}

func NewRedis(ctx context.Context, url string, maxFallbackEntries int) (*Redis, error) {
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
		client:   client,
		fallback: NewMemory(maxFallbackEntries),
		prefix:   "sewio:cache:",
		timeout:  250 * time.Millisecond,
	}, nil
}

func (r *Redis) Get(ctx context.Context, key string) ([]byte, bool) {
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	value, err := r.client.Get(callCtx, r.prefix+key).Bytes()
	if err == redis.Nil {
		return nil, false
	}
	if err != nil {
		slog.Warn("redis cache get failed; using local fallback", "error", err)
		return r.fallback.Get(ctx, key)
	}
	return value, true
}

func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	if err := r.client.Set(callCtx, r.prefix+key, value, ttl).Err(); err != nil {
		slog.Warn("redis cache set failed; using local fallback", "error", err)
		_ = r.fallback.Set(ctx, key, value, ttl)
		return err
	}
	return nil
}

func (r *Redis) DeletePrefix(ctx context.Context, prefix string) error {
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var cursor uint64
	for {
		keys, next, err := r.client.Scan(callCtx, cursor, r.prefix+prefix+"*", 500).Result()
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := r.client.Del(callCtx, keys...).Err(); err != nil {
				return err
			}
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
	return r.fallback.DeletePrefix(ctx, prefix)
}

func (r *Redis) Close() error {
	return r.client.Close()
}

var (
	_ Cache = (*Memory)(nil)
	_ Cache = (*Redis)(nil)
)
