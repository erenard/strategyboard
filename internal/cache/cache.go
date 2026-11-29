// Package cache replaces play.cache.Cache for the two pages that memoise their queries.
//
// openttd.Scores.show() caches "playerScores_<period>_<page>" for 5s and openttd.Openttd.index() caches
// "lastMonthPlayerScores", "lastPlayedGames" and the five "best<Scenario>Games" lists for 5s. Play's
// Cache is an in-memory map with an expiry per entry, so the Go version is the same thing: an entry is
// live until its deadline, and an expired entry reads as absent.
//
// Play's Cache also stores the value by Class, so a Get(key, List.class) of a non-list returns null.
// Nothing here needs that typing: the callers only ever store and read slices.
package cache

import (
	"sync"
	"time"
)

// TTL is the expiry every entry gets. Both callers pass "5s".
const TTL = 5 * time.Second

// Cache is a bounded map of expiring values. It is safe for concurrent use.
type Cache struct {
	// Now is the clock, injectable for tests. Defaults to time.Now.
	Now func() time.Time

	mu      sync.Mutex
	entries map[string]entry
}

type entry struct {
	value    any
	expires  time.Time
}

// New builds an empty cache.
func New() *Cache {
	return &Cache{Now: time.Now, entries: map[string]entry{}}
}

func (c *Cache) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// Get returns the live value for key, or nil when it is absent or expired. Reading an expired entry
// drops it, as Play's Cache does.
func (c *Cache) Get(key string) any {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	e, ok := c.entries[key]
	if !ok {
		return nil
	}
	if !now.Before(e.expires) {
		delete(c.entries, key)
		return nil
	}
	return e.value
}

// Set stores value under key for TTL.
func (c *Cache) Set(key string, value any, ttl time.Duration) {
	if ttl <= 0 {
		ttl = TTL
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = entry{value: value, expires: c.now().Add(ttl)}
}

// Clear empties the cache, Play's Cache.clear().
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]entry{}
}
