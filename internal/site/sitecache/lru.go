// Package sitecache is what a replica holds to answer site requests without
// asking the database or the object store (#2965): values bounded by bytes and
// evicted one at a time, and lookups held until something they read changes.
package sitecache

import (
	"container/list"
	"sync"
)

// entryOverhead is what one entry costs beside its value: its list element,
// its map slot and its key's header.
const entryOverhead = 160

// LRU holds values up to a number of bytes, the least recently read evicted
// one at a time. A value over the limit is not held.
type LRU struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List
	used    int64
	limit   int64
}

type lruEntry struct {
	key   string
	value any
	size  int64
}

// NewLRU holds at most limit bytes.
func NewLRU(limit int64) *LRU {
	return &LRU{entries: map[string]*list.Element{}, order: list.New(), limit: limit}
}

// Get is the value held under key.
func (c *LRU) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	e, _ := el.Value.(*lruEntry)
	return e.value, true
}

// Put holds value, size bytes of it, in place of what key held.
func (c *LRU) Put(key string, value any, size int64) {
	size += int64(len(key)) + entryOverhead
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drop(key)
	if size > c.limit {
		return
	}
	c.entries[key] = c.order.PushFront(&lruEntry{key: key, value: value, size: size})
	c.used += size
	for c.used > c.limit {
		last, _ := c.order.Back().Value.(*lruEntry)
		c.drop(last.key)
	}
}

// Remove forgets key.
func (c *LRU) Remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.drop(key)
}

func (c *LRU) drop(key string) {
	el, ok := c.entries[key]
	if !ok {
		return
	}
	e, _ := el.Value.(*lruEntry)
	c.order.Remove(el)
	delete(c.entries, key)
	c.used -= e.size
}

// Clear forgets everything.
func (c *LRU) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries, c.order, c.used = map[string]*list.Element{}, list.New(), 0
}

// Used is the bytes held, and Len how many values.
func (c *LRU) Used() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}

// Len is how many values are held.
func (c *LRU) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
