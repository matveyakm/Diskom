package authz

import (
	"sync"
	"time"
)

type cacheKey struct {
	employeeID     int64
	roleGroupID    int64
	systemObjectID int64
}

type cacheEntry struct {
	privileges privilegeSet
	expiresAt  time.Time
}

type accessCache interface {
	Get(key cacheKey) (privilegeSet, bool)
	Set(key cacheKey, privileges privilegeSet, ttl time.Duration)
}

type memoryAccessCache struct {
	values sync.Map
}

func newMemoryAccessCache() *memoryAccessCache {
	return &memoryAccessCache{}
}

func (c *memoryAccessCache) Get(key cacheKey) (privilegeSet, bool) {
	cached, ok := c.values.Load(key)
	if !ok {
		return nil, false
	}
	entry := cached.(cacheEntry)
	if time.Now().Before(entry.expiresAt) {
		return entry.privileges, true
	}
	c.values.Delete(key)
	return nil, false
}

func (c *memoryAccessCache) Set(key cacheKey, privileges privilegeSet, ttl time.Duration) {
	c.values.Store(key, cacheEntry{
		privileges: privileges,
		expiresAt:  time.Now().Add(ttl),
	})
}
