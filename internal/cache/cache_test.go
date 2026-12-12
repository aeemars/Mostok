package cache

import (
	"testing"
	"time"
)

func TestMemoryCacheTTLAndPrefixInvalidation(t *testing.T) {
	c := New(100)
	c.Set("data:user:1:dashboard", "ok", 50*time.Millisecond)
	c.Set("data:user:1:analytics", "ok2", time.Minute)
	c.Set("data:user:2:dashboard", "other", time.Minute)

	if v, ok := c.Get("data:user:1:dashboard"); !ok || v != "ok" {
		t.Fatalf("expected cached value, got %v %v", v, ok)
	}

	time.Sleep(60 * time.Millisecond)
	if _, ok := c.Get("data:user:1:dashboard"); ok {
		t.Fatal("expected expired key to miss")
	}

	removed := c.InvalidateUser(1)
	if removed != 1 {
		t.Fatalf("expected 1 remaining user:1 key removed, got %d", removed)
	}
	if _, ok := c.Get("data:user:2:dashboard"); !ok {
		t.Fatal("expected user:2 key to remain")
	}
}
