package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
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
