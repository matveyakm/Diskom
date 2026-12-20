package authz

import (
	"context"
	"net/http"
	"strconv"
	"strings"
)

type identityResolver interface {
	EmployeeID(ctx context.Context, r *http.Request) (int64, error)
	RoleGroupID(r *http.Request) (int64, error)
}

type headerIdentityResolver struct {
	repo accessRepository
}

func newHeaderIdentityResolver(repo accessRepository) *headerIdentityResolver {
	return &headerIdentityResolver{repo: repo}
}

func (i *headerIdentityResolver) EmployeeID(ctx context.Context, r *http.Request) (int64, error) {
	if raw := strings.TrimSpace(r.Header.Get("X-Forwarded-Employee-Id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
		}
		return id, nil
	}

	email := strings.TrimSpace(r.Header.Get("X-Forwarded-Email"))
	if email != "" {
		return i.repo.EmployeeByEmail(ctx, email)
	}
	if vkID := strings.TrimSpace(r.Header.Get("X-Forwarded-Vk-Id")); vkID != "" {
		return i.repo.EmployeeByVKID(ctx, vkID)
	}
	return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
}

func (i *headerIdentityResolver) RoleGroupID(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("X-Forwarded-Role-Group-Id"))
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
	}
	return id, nil
}
