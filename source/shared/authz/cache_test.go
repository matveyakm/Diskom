package authz

import (
	"testing"
	"time"
)

func TestMemoryAccessCache(t *testing.T) {
	cache := newMemoryAccessCache()
	key := cacheKey{employeeID: 1, roleGroupID: 2, systemObjectID: 3}
	privileges := privilegeSet{PrivilegeView: {}}

	cache.Set(key, privileges, time.Minute)
	got, ok := cache.Get(key)
	if !ok || !allows(got, PrivilegeView) {
		t.Fatal("cached privileges were not returned")
	}

	other := cacheKey{employeeID: 1, roleGroupID: 4, systemObjectID: 3}
	if _, ok := cache.Get(other); ok {
		t.Fatal("different role group must use a separate cache entry")
	}

	cache.Set(key, privileges, -time.Millisecond)
	if _, ok := cache.Get(key); ok {
		t.Fatal("expired privileges must not be returned")
	}
}
