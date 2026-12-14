// Package cache provides a small concurrency-safe LRU with TTL expiry.
package cache

import (
	"container/list"
	"sync"
	"sync/atomic"
	"time"
)

type entry[V any] struct {
	key       string
	value     V
	expiresAt time.Time
}

// Cache is a fixed-size LRU. The zero value is not usable; call New.
type Cache[V any] struct {
	mu     sync.Mutex
	ttl    time.Duration
	max    int
	ll     *list.List
	items  map[string]*list.Element
	hits   atomic.Int64
	misses atomic.Int64
}

func New[V any](max int, ttl time.Duration) *Cache[V] {
	if max < 1 {
		max = 1
	}
	return &Cache[V]{
		ttl:   ttl,
		max:   max,
		ll:    list.New(),
		items: make(map[string]*list.Element, max),
	}
}

func (c *Cache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		c.misses.Add(1)
		var zero V
		return zero, false
	}
	e := el.Value.(*entry[V])
	if time.Now().After(e.expiresAt) {
		c.removeLocked(el)
		c.misses.Add(1)
		var zero V
		return zero, false
	}
	c.ll.MoveToFront(el)
	c.hits.Add(1)
	return e.value, true
}

func (c *Cache[V]) Set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		e := el.Value.(*entry[V])
		e.value = value
		e.expiresAt = time.Now().Add(c.ttl)
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&entry[V]{key: key, value: value, expiresAt: time.Now().Add(c.ttl)})
	c.items[key] = el
	for c.ll.Len() > c.max {
		c.removeLocked(c.ll.Back())
	}
}

func (c *Cache[V]) removeLocked(el *list.Element) {
	if el == nil {
		return
	}
	e := el.Value.(*entry[V])
	delete(c.items, e.key)
	c.ll.Remove(el)
}

// Stats returns lifetime hit/miss counters and the live entry count.
func (c *Cache[V]) Stats() (hits, misses int64, entries int) {
	c.mu.Lock()
	entries = c.ll.Len()
	c.mu.Unlock()
	return c.hits.Load(), c.misses.Load(), entries
}
