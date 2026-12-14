package cache

import (
	"testing"
	"time"
)

func TestLRUEvictsLeastRecentlyUsed(t *testing.T) {
	c := New[string](2, time.Minute)
	c.Set("a", "1")
	c.Set("b", "2")
	if _, ok := c.Get("a"); !ok { // a becomes most recently used
		t.Fatal("expected a")
	}
	c.Set("c", "3") // evicts b
	if _, ok := c.Get("b"); ok {
		t.Fatal("b should have been evicted")
	}
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Fatalf("a = %q, %v", v, ok)
	}
}

func TestTTLExpiry(t *testing.T) {
	c := New[int](4, 20*time.Millisecond)
	c.Set("x", 7)
	time.Sleep(40 * time.Millisecond)
	if _, ok := c.Get("x"); ok {
		t.Fatal("entry should have expired")
	}
	hits, misses, entries := c.Stats()
	if hits != 0 || misses != 1 || entries != 0 {
		t.Fatalf("stats = %d/%d/%d", hits, misses, entries)
	}
}
