package authz

import (
	"net/http"
	"time"
)

type Middleware struct {
	cfg        Config
	identity   identityResolver
	repo       accessRepository
	authorizer *authorizer
}

func New(cfg Config) *Middleware {
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 3 * time.Second
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 5 * time.Minute
	}
	repo := newHTTPAccessRepository(cfg)
	return &Middleware{
		cfg:        cfg,
		identity:   newHeaderIdentityResolver(repo),
		repo:       repo,
		authorizer: newAuthorizer(repo, newMemoryAccessCache(), cfg.CacheTTL),
	}
}

func (m *Middleware) Wrap(next http.Handler) http.Handler {
	if m == nil || !m.cfg.Enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || isSourceRead(m.cfg.TableName, r.Method) {
			next.ServeHTTP(w, r)
			return
		}

		employeeID, err := m.identity.EmployeeID(r.Context(), r)
		if err != nil {
			writeError(w, err)
			return
		}
		if isAdmin(m.cfg.AdminEmployeeIDs, employeeID) {
			next.ServeHTTP(w, r)
			return
		}

		roleGroupID, err := m.identity.RoleGroupID(r)
		if err != nil {
			writeError(w, err)
			return
		}

		systemObjectID, err := m.repo.SystemObjectID(r.Context())
		if err != nil {
			writeError(w, &Error{Status: http.StatusServiceUnavailable, Err: err})
			return
		}

		privileges, err := m.authorizer.privileges(r.Context(), employeeID, roleGroupID, systemObjectID)
		if err != nil {
			writeError(w, err)
			return
		}

		required, ok := requiredPrivilege(r.Method)
		if !ok || !allows(privileges, required) {
			writeError(w, errForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
