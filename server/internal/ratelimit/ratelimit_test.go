package ratelimit

import (
	"bytes"
	"context"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/sewio/sewio/internal/observability"
)

func TestMemoryLimiter(t *testing.T) {
	l := NewMemory(2, time.Minute)
	ctx := context.Background()
	if !l.Allow(ctx, "client") || !l.Allow(ctx, "client") {
		t.Fatal("first two attempts should be allowed")
	}
	if l.Allow(ctx, "client") {
		t.Fatal("third attempt should be blocked")
	}
	if !l.Allow(ctx, "other") {
		t.Fatal("different key should have its own window")
	}
}

func TestMemoryLimiterRemovesExpiredEntries(t *testing.T) {
	l := NewMemory(2, time.Minute)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	l.now = func() time.Time { return now }
	ctx := context.Background()

	if !l.Allow(ctx, "expiring") || !l.Allow(ctx, "expiring") {
		t.Fatal("initial attempts should be allowed")
	}
	if l.Len() != 1 {
		t.Fatalf("len = %d, want 1", l.Len())
	}
	now = base.Add(2 * time.Minute)
	if !l.Allow(ctx, "fresh") {
		t.Fatal("fresh key should be allowed")
	}
	if l.Len() != 1 {
		t.Fatalf("expired entry was not removed: len = %d, want 1", l.Len())
	}
	if _, ok := l.entries[hashKey("expiring")]; ok {
		t.Fatal("expired key still present in map")
	}
	// Sliding window for the previously blocked key resets after expiry.
	if !l.Allow(ctx, "expiring") {
		t.Fatal("expired key should be allowed again")
	}
}

func TestMemoryLimiterCapsKeysAndEvictsOldest(t *testing.T) {
	l := NewMemoryWithMaxKeys(2, time.Minute, 3)
	ctx := context.Background()
	for _, key := range []string{"k1", "k2", "k3"} {
		if !l.Allow(ctx, key) {
			t.Fatalf("key %s should be allowed", key)
		}
	}
	if l.Len() != 3 {
		t.Fatalf("len = %d, want 3", l.Len())
	}
	// Access k1 so k2 becomes the least recently used key.
	if !l.Allow(ctx, "k1") {
		t.Fatal("k1 second attempt should be allowed")
	}
	if l.Allow(ctx, "k1") {
		t.Fatal("k1 third attempt should be blocked (limit 2)")
	}
	if !l.Allow(ctx, "k4") {
		t.Fatal("k4 should be allowed after capacity eviction")
	}
	if l.Len() != 3 {
		t.Fatalf("len = %d, want 3 after eviction", l.Len())
	}
	if _, ok := l.entries[hashKey("k2")]; ok {
		t.Fatal("least-recently-used k2 should have been evicted")
	}
	if _, ok := l.entries[hashKey("k1")]; !ok {
		t.Fatal("recently used k1 should be retained")
	}
	// Limits still work after eviction.
	if !l.Allow(ctx, "k4") {
		t.Fatal("k4 second attempt should be allowed")
	}
	if l.Allow(ctx, "k4") {
		t.Fatal("k4 third attempt should be blocked (limit 2)")
	}
}

func TestMemoryLimiterLimitAndEvictionRemainSafe(t *testing.T) {
	l := NewMemoryWithMaxKeys(2, time.Minute, 4)
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		l.Allow(ctx, "attacker-"+string(rune('a'+i%26)))
	}
	if l.Len() > 4 {
		t.Fatalf("len = %d exceeds cap %d", l.Len(), l.Cap())
	}
	for i := 0; i < 4; i++ {
		l.Allow(ctx, "hot")
	}
	if l.Allow(ctx, "hot") {
		t.Fatal("limit should still block after eviction churn")
	}
}

func TestMemoryLimiterHugeKeysAreHashedAndBounded(t *testing.T) {
	l := NewMemoryWithMaxKeys(10, time.Minute, 3)
	ctx := context.Background()
	huge := strings.Repeat("A", 1<<20)
	for i := 0; i < 10; i++ {
		key := huge + string(rune('0'+i))
		l.Allow(ctx, key)
	}
	if l.Len() > 3 {
		t.Fatalf("len = %d exceeds cap 3", l.Len())
	}
	for key := range l.entries {
		if len(key) != 64 {
			t.Fatalf("stored key length = %d, want sha256 hex length 64", len(key))
		}
	}
}

func TestMemoryLimiterConcurrent(t *testing.T) {
	l := NewMemoryWithMaxKeys(5, time.Minute, 64)
	ctx := context.Background()
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				key := "client-" + string(rune('0'+(g+i)%100))
				l.Allow(ctx, key)
			}
		}(g)
	}
	wg.Wait()
	if l.Len() > l.Cap() {
		t.Fatalf("len = %d exceeds cap %d", l.Len(), l.Cap())
	}
}

func TestMemoryLimiterMetricsExposeBoundedLabels(t *testing.T) {
	l := NewMemoryWithMaxKeys(2, time.Minute, 2).WithName("test_capacity")
	ctx := context.Background()
	l.Allow(ctx, "a")
	l.Allow(ctx, "b")
	l.Allow(ctx, "c") // capacity eviction
	if l.Len() != 2 {
		t.Fatalf("len = %d, want 2", l.Len())
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	observability.Default.ServeHTTP(rec, req)
	body := rec.Body.String()
	for _, want := range []string{
		`sewio_ratelimit_memory_evictions_total{limiter="test_capacity",reason="capacity"}`,
		`sewio_ratelimit_memory_capacity_pressure_total{limiter="test_capacity"}`,
		`sewio_ratelimit_memory_keys{limiter="test_capacity"} 2`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q", want)
		}
	}
}

func TestRedisLimiterDistributedWindow(t *testing.T) {
	srv := miniredis.RunT(t)
	limiter, err := NewRedis(context.Background(), "redis://"+srv.Addr(), 2, time.Minute)
	if err != nil {
		t.Fatalf("new redis limiter: %v", err)
	}
	defer limiter.Close()
	ctx := context.Background()
	if !limiter.Allow(ctx, "192.0.2.1") || !limiter.Allow(ctx, "192.0.2.1") {
		t.Fatal("first two attempts should be allowed")
	}
	if limiter.Allow(ctx, "192.0.2.1") {
		t.Fatal("third attempt should be blocked")
	}
	// Another limiter instance shares the same Redis key state.
	second, err := NewRedis(context.Background(), "redis://"+srv.Addr(), 2, time.Minute)
	if err != nil {
		t.Fatalf("second limiter: %v", err)
	}
	defer second.Close()
	if second.Allow(ctx, "192.0.2.1") {
		t.Fatal("distributed limiter should reject across instances")
	}
	if !second.Allow(ctx, "192.0.2.2") {
		t.Fatal("different key should be allowed")
	}
	srv.FastForward(61 * time.Second)
	if !limiter.Allow(ctx, "192.0.2.1") {
		t.Fatal("window should reset after expiry")
	}
}

func TestRedisLimiterFallsBackToLocal(t *testing.T) {
	srv := miniredis.RunT(t)
	limiter, err := NewRedis(context.Background(), "redis://"+srv.Addr(), 1, time.Minute)
	if err != nil {
		t.Fatalf("new redis limiter: %v", err)
	}
	defer limiter.Close()
	srv.Close()
	if !limiter.Allow(context.Background(), "fallback-key") {
		t.Fatal("Redis failure should fall back to local limiter")
	}
}

func TestRedisLimiterFallbackLogsAreRateLimited(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(old) })

	srv := miniredis.RunT(t)
	limiter, err := NewRedis(context.Background(), "redis://"+srv.Addr(), 1, time.Minute)
	if err != nil {
		t.Fatalf("new redis limiter: %v", err)
	}
	defer limiter.Close()
	limiter.WithName("test_redis_outage")
	limiter.timeout = 50 * time.Millisecond
	limiter.warnInterval = time.Hour
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base
	limiter.now = func() time.Time { return now }
	srv.Close()

	ctx := context.Background()
	if !limiter.Allow(ctx, "fallback-key") {
		t.Fatal("Redis failure should fall back to local limiter")
	}
	for i := 0; i < 9; i++ {
		limiter.Allow(ctx, "fallback-key")
	}
	if got := strings.Count(buf.String(), "redis rate limiter unavailable"); got != 1 {
		t.Fatalf("fallback warnings = %d, want 1; logs: %s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "suppressed=0") {
		// First log must occur before any suppressed count accumulates.
		if strings.Count(buf.String(), "suppressed") != 0 {
			t.Fatalf("unexpected suppressed field in first warning: %s", buf.String())
		}
	}
	// Advancing past the interval emits one more summary log with suppressed count.
	now = base.Add(2 * time.Hour)
	limiter.Allow(ctx, "fallback-key")
	if got := strings.Count(buf.String(), "redis rate limiter unavailable"); got != 2 {
		t.Fatalf("fallback warnings after interval = %d, want 2; logs: %s", got, buf.String())
	}
	if !strings.Contains(buf.String(), "suppressed=9") {
		t.Fatalf("expected suppressed=9 summary in logs: %s", buf.String())
	}
	// Metrics expose the bounded limiter name for fallback activation.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	observability.Default.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), `sewio_ratelimit_fallback_total{limiter="test_redis_outage"}`) {
		t.Fatalf("fallback metric missing test_redis_outage label: %s", rec.Body.String())
	}
}
