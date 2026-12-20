package authz

import (
	"context"
	"net/http"
	"time"
)

type authorizer struct {
	repo  accessRepository
	cache accessCache
	ttl   time.Duration
}

func newAuthorizer(repo accessRepository, cache accessCache, ttl time.Duration) *authorizer {
	return &authorizer{
		repo:  repo,
		cache: cache,
		ttl:   ttl,
	}
}

func (a *authorizer) privileges(ctx context.Context, employeeID, roleGroupID, systemObjectID int64) (privilegeSet, error) {
	key := cacheKey{employeeID: employeeID, roleGroupID: roleGroupID, systemObjectID: systemObjectID}
	if cached, ok := a.cache.Get(key); ok {
		return cached, nil
	}

	role, err := a.repo.EmployeeRole(ctx, employeeID, roleGroupID)
	if err != nil {
		return nil, err
	}

	privileges, err := a.repo.Privileges(ctx, role, systemObjectID)
	if err != nil {
		return nil, err
	}
	if len(privileges) == 0 || hasBan(privileges) {
		return nil, &Error{Status: http.StatusForbidden, Err: errForbidden}
	}

	a.cache.Set(key, privileges, a.ttl)
	return privileges, nil
}
