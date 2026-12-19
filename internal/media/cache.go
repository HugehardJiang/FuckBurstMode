package media

import (
	"container/list"
	"sync"
)

// DefaultCacheBytes is the default 512 MB byte budget for the media LRU cache.
const DefaultCacheBytes int64 = 512 * 1024 * 1024

// CacheStats reports current occupancy and hit/eviction counters for LRUCache.
type CacheStats struct {
	Entries   int    `json:"entries"`
	UsedBytes int64  `json:"usedBytes"`
	MaxBytes  int64  `json:"maxBytes"`
	Hits      uint64 `json:"hits"`
	Misses    uint64 `json:"misses"`
	Evictions uint64 `json:"evictions"`
}

type cacheEntry struct {
	key  string
	data []byte
	size int64
}

// LRUCache is a thread-safe, byte-budgeted Least Recently Used cache for image byte slices.
// Callers must treat returned byte slices as immutable.
type LRUCache struct {
	mu        sync.Mutex
	maxBytes  int64
	usedBytes int64
	ll        *list.List
	items     map[string]*list.Element
	hits      uint64
	misses    uint64
	evictions uint64
}

// NewLRUCache creates an LRUCache with the given byte budget (defaults to 512MB if <= 0).
func NewLRUCache(maxBytes int64) *LRUCache {
	if maxBytes <= 0 {
		maxBytes = DefaultCacheBytes
	}
	return &LRUCache{
		maxBytes: maxBytes,
		ll:       list.New(),
		items:    make(map[string]*list.Element),
	}
}

// Get retrieves key from the cache, promoting it to most-recently-used on hit.
func (c *LRUCache) Get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	c.ll.MoveToFront(elem)
	c.hits++
	return elem.Value.(*cacheEntry).data, true
}

// Put inserts or updates key with data, evicting least-recently-used entries until
// usedBytes fits within maxBytes. Entries larger than maxBytes are not cached.
func (c *LRUCache) Put(key string, data []byte) {
	size := int64(len(data))

	c.mu.Lock()
	defer c.mu.Unlock()

	if size > c.maxBytes {
		return
	}

	if elem, ok := c.items[key]; ok {
		entry := elem.Value.(*cacheEntry)
		c.usedBytes -= entry.size
		entry.data = data
		entry.size = size
		c.usedBytes += size
		c.ll.MoveToFront(elem)
	} else {
		entry := &cacheEntry{
			key:  key,
			data: data,
			size: size,
		}
		elem := c.ll.PushFront(entry)
		c.items[key] = elem
		c.usedBytes += size
	}

	for c.usedBytes > c.maxBytes {
		tail := c.ll.Back()
		if tail == nil {
			break
		}
		c.removeElementLocked(tail)
		c.evictions++
	}
}

// Clear removes all entries and resets usedBytes to zero.
func (c *LRUCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ll.Init()
	c.items = make(map[string]*list.Element)
	c.usedBytes = 0
}

// Stats returns a snapshot of cache occupancy and performance counters.
func (c *LRUCache) Stats() CacheStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	return CacheStats{
		Entries:   c.ll.Len(),
		UsedBytes: c.usedBytes,
		MaxBytes:  c.maxBytes,
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
	}
}

func (c *LRUCache) removeElementLocked(elem *list.Element) {
	c.ll.Remove(elem)
	entry := elem.Value.(*cacheEntry)
	delete(c.items, entry.key)
	c.usedBytes -= entry.size
}
