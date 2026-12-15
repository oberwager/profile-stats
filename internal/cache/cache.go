package cache

import (
	"sync"
	"time"
)

type entry struct {
	data    []byte
	expires time.Time
}

type Cache struct {
	mu      sync.Mutex
	entries map[string]entry
}

func New() *Cache {
	return &Cache{entries: make(map[string]entry)}
}

// Get returns cached bytes and their expiry if not expired.
func (c *Cache) Get(key string) ([]byte, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || time.Now().After(e.expires) {
		return nil, time.Time{}, false
	}
	return e.data, e.expires, true
}

// Set stores bytes with a TTL and returns when they expire.
func (c *Cache) Set(key string, data []byte, ttl time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	expires := time.Now().Add(ttl)
	c.entries[key] = entry{
		data:    data,
		expires: expires,
	}
	return expires
}
