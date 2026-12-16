package ratelimit

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/sewio/sewio/internal/observability"
)

// Limiter is the authentication rate-limiting contract.
type Limiter interface {
	Allow(ctx context.Context, key string) bool
}

// DefaultMemoryMaxKeys bounds the number of distinct keys retained by a
// process-local limiter so unauthenticated traffic cannot exhaust memory.
const DefaultMemoryMaxKeys = 10000

var (
	metricFallbackTotal          = "sewio_ratelimit_fallback_total"
	metricMemoryEvictionsTotal   = "sewio_ratelimit_memory_evictions_total"
	metricMemoryPressureTotal    = "sewio_ratelimit_memory_capacity_pressure_total"
	metricMemoryKeys             = "sewio_ratelimit_memory_keys"
	defaultLimiterName           = "default"
	redisFallbackWarningInterval = time.Minute
)

type memoryEntry struct {
	key      string
	attempts []time.Time
	lastSeen time.Time
}

// Memory is a process-local sliding-window limiter. It is used in development,
// tests and whenever Redis is unavailable.
//
// Keys are hashed with SHA-256 before being stored, entries are tracked in an
// LRU list, expired entries are removed from the oldest tail on Allow, and the
// number of keys is capped (evicting the least-recently-used key when full).
type Memory struct {
	mu      sync.Mutex
	window  time.Duration
	limit   int
	maxKeys int
	name    string
	entries map[string]*list.Element
	order   *list.List // front = most recently used, back = oldest
	now     func() time.Time
}

func NewMemory(limit int, window time.Duration) *Memory {
	return NewMemoryWithMaxKeys(limit, window, DefaultMemoryMaxKeys)
}

// NewMemoryWithMaxKeys creates a bounded memory limiter with an explicit
// maximum number of distinct keys. Non-positive maxKeys uses the default cap.
func NewMemoryWithMaxKeys(limit int, window time.Duration, maxKeys int) *Memory {
	if maxKeys <= 0 {
		maxKeys = DefaultMemoryMaxKeys
	}
	m := &Memory{
		limit:   limit,
		window:  window,
		maxKeys: maxKeys,
		name:    defaultLimiterName,
		entries: map[string]*list.Element{},
		order:   list.New(),
		now:     time.Now,
	}
	m.updateGaugeLocked()
	return m
}

// WithName sets the bounded static limiter name used in metrics labels.
func (m *Memory) WithName(name string) *Memory {
	if name == "" {
		name = defaultLimiterName
	}
	m.mu.Lock()
	m.name = name
	m.updateGaugeLocked()
	m.mu.Unlock()
	return m
}

func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (m *Memory) updateGaugeLocked() {
	observability.SetGauge(metricMemoryKeys, map[string]string{"limiter": m.name}, float64(len(m.entries)))
}

func (m *Memory) incEvictionLocked(reason string) {
	observability.IncCounter(metricMemoryEvictionsTotal,
		map[string]string{"limiter": m.name, "reason": reason}, 1)
	if reason == "capacity" {
		observability.IncCounter(metricMemoryPressureTotal, map[string]string{"limiter": m.name}, 1)
	}
}

func (m *Memory) removeElementLocked(elem *list.Element, reason string) {
	m.order.Remove(elem)
	e := elem.Value.(*memoryEntry)
	delete(m.entries, e.key)
	m.incEvictionLocked(reason)
}

func (m *Memory) Allow(_ context.Context, key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	cutoff := now.Add(-m.window)

	// Prune expired entries from the oldest tail. Because the list is ordered
	// by last-seen time, once the tail is still live every remaining entry is
	// live too, so this is O(evicted) rather than a full-map scan.
	for back := m.order.Back(); back != nil; back = m.order.Back() {
		e := back.Value.(*memoryEntry)
		if e.lastSeen.After(cutoff) {
			break
		}
		m.removeElementLocked(back, "expired")
		m.updateGaugeLocked()
	}

	hashed := hashKey(key)
	elem, ok := m.entries[hashed]
	var entry *memoryEntry
	if ok {
		entry = elem.Value.(*memoryEntry)
		m.order.MoveToFront(elem)
	} else {
		if len(m.entries) >= m.maxKeys {
			if back := m.order.Back(); back != nil {
				m.removeElementLocked(back, "capacity")
			}
		}
		entry = &memoryEntry{key: hashed}
		elem = m.order.PushFront(entry)
		m.entries[hashed] = elem
		m.updateGaugeLocked()
	}
	entry.lastSeen = now

	kept := entry.attempts[:0]
	for _, t := range entry.attempts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= m.limit {
		entry.attempts = kept
		return false
	}
	entry.attempts = append(kept, now)
	return true
}

// Len reports the number of live keys currently held by the limiter.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

// Cap reports the configured maximum number of keys.
func (m *Memory) Cap() int {
	return m.maxKeys
}

// Redis is a distributed fixed-window limiter. On Redis errors it falls back to
// a local limiter so authentication remains available during a cache outage.
type Redis struct {
	client       *redis.Client
	limit        int
	window       time.Duration
	fallback     *Memory
	prefix       string
	timeout      time.Duration
	name         string
	logMu        sync.Mutex
	lastWarn     time.Time
	suppressed   int
	warnInterval time.Duration
	now          func() time.Time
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
		fallback:     NewMemory(limit, window).WithName(defaultLimiterName),
		prefix:       "sewio:ratelimit:",
		timeout:      2 * time.Second,
		name:         defaultLimiterName,
		warnInterval: redisFallbackWarningInterval,
		now:          time.Now,
	}, nil
}

// WithName sets the bounded static limiter name used in metrics labels.
func (r *Redis) WithName(name string) *Redis {
	if name == "" {
		name = defaultLimiterName
	}
	r.name = name
	if r.fallback != nil {
		r.fallback.WithName(name)
	}
	return r
}

func (r *Redis) logFallback(err error) {
	r.logMu.Lock()
	now := r.now()
	interval := r.warnInterval
	if interval <= 0 {
		interval = redisFallbackWarningInterval
	}
	if !r.lastWarn.IsZero() && now.Sub(r.lastWarn) < interval {
		r.suppressed++
		r.logMu.Unlock()
		return
	}
	suppressed := r.suppressed
	r.suppressed = 0
	r.lastWarn = now
	name := r.name
	r.logMu.Unlock()

	attrs := []any{"limiter", name, "error", err}
	if suppressed > 0 {
		attrs = append(attrs, "suppressed", suppressed)
	}
	slog.Warn("redis rate limiter unavailable; using local fallback", attrs...)
}

func (r *Redis) Allow(ctx context.Context, key string) bool {
	sum := sha256.Sum256([]byte(key))
	redisKey := r.prefix + hex.EncodeToString(sum[:])
	callCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	value, err := redisScript.Run(callCtx, r.client, []string{redisKey}, r.window.Milliseconds()).Int64()
	if err != nil {
		observability.IncCounter(metricFallbackTotal, map[string]string{"limiter": r.name}, 1)
		r.logFallback(err)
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
