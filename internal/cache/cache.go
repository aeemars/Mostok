// Package cache provides a thread-safe in-memory TTL cache with prefix invalidation.
package cache

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type entry struct {
	value     any
	expiresAt time.Time
}

// MemoryCache is a thread-safe in-memory TTL cache with prefix invalidation.
type MemoryCache struct {
	mu         sync.RWMutex
	items      map[string]entry
	maxEntries int
}

// New creates a new MemoryCache with the given capacity.
func New(maxEntries int) *MemoryCache {
	if maxEntries <= 0 {
		maxEntries = 10000
	}
	return &MemoryCache{
		items:      make(map[string]entry),
		maxEntries: maxEntries,
	}
}

// Get retrieves a non-expired value for key.
func (c *MemoryCache) Get(key string) (any, bool) {
	now := time.Now()
	c.mu.RLock()
	e, ok := c.items[key]
	c.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if now.After(e.expiresAt) {
		c.mu.Lock()
		delete(c.items, key)
		c.mu.Unlock()
		return nil, false
	}
	return e.value, true
}

// Set stores key with value and ttl.
func (c *MemoryCache) Set(key string, value any, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.items) >= c.maxEntries {
		for k, e := range c.items {
			if now.After(e.expiresAt) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= c.maxEntries {
			removed := 0
			for k := range c.items {
				delete(c.items, k)
				removed++
				if removed >= 100 {
					break
				}
			}
		}
	}

	c.items[key] = entry{
		value:     value,
		expiresAt: now.Add(ttl),
	}
}

// Delete removes a single key.
func (c *MemoryCache) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// DeleteByPrefix removes all keys starting with prefix and returns the count removed.
func (c *MemoryCache) DeleteByPrefix(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	count := 0
	for k := range c.items {
		if strings.HasPrefix(k, prefix) {
			delete(c.items, k)
			count++
		}
	}
	return count
}

// InvalidateUser removes all cached view payloads for a user.
func (c *MemoryCache) InvalidateUser(userID int64) int {
	return c.DeleteByPrefix(fmt.Sprintf("data:user:%d:", userID))
}

// InvalidateUserPortfolios invalidates user-level cached payloads after portfolio or holding mutations.
func (c *MemoryCache) InvalidateUserPortfolios(userID int64) int {
	return c.InvalidateUser(userID)
}
