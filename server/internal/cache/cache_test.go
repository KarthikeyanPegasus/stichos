package cache

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestMemoryCache(t *testing.T) {
	ctx := context.Background()
	c := NewMemory(10)
	if _, ok := c.Get(ctx, "missing"); ok {
		t.Fatal("expected cache miss")
	}
	if err := c.Set(ctx, "tenant:1:dashboard", []byte(`{"data":1}`), time.Minute); err != nil {
		t.Fatal(err)
	}
	if value, ok := c.Get(ctx, "tenant:1:dashboard"); !ok || string(value) != `{"data":1}` {
		t.Fatalf("unexpected value: %q %v", value, ok)
	}
	if err := c.DeletePrefix(ctx, "tenant:1:"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(ctx, "tenant:1:dashboard"); ok {
		t.Fatal("prefix delete did not remove entry")
	}
}

func TestMemoryCacheExpiry(t *testing.T) {
	c := NewMemory(10)
	now := time.Now()
	c.now = func() time.Time { return now }
	if err := c.Set(context.Background(), "k", []byte("v"), time.Second); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	if _, ok := c.Get(context.Background(), "k"); ok {
		t.Fatal("expected expired entry to miss")
	}
}

func TestRedisCache(t *testing.T) {
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		t.Skip("REDIS_TEST_URL not set")
	}
	ctx := context.Background()
	c, err := NewRedis(ctx, url, 100)
	if err != nil {
		t.Fatalf("open redis cache: %v", err)
	}
	defer c.Close()
	key := "test:" + time.Now().Format("150405.000000000")
	if err := c.Set(ctx, key, []byte("value"), time.Minute); err != nil {
		t.Fatalf("set: %v", err)
	}
	if value, ok := c.Get(ctx, key); !ok || string(value) != "value" {
		t.Fatalf("unexpected value: %q %v", value, ok)
	}
	if err := c.DeletePrefix(ctx, "test:"); err != nil {
		t.Fatalf("delete prefix: %v", err)
	}
}
