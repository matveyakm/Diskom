package authz

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

type testBackend struct {
	employeeID   int64
	employeeMail string
	employeeVK   string
	roleID       int64
	groupRoles   map[int64]int64
	objectID     int64
	privileges   []int64

	roleCalls      atomic.Int64
	privilegeCalls atomic.Int64
	objectCalls    atomic.Int64
}

func (b *testBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/employee_directory":
		b.employee(w, r)
	case "/api/role_group_data_ledger":
		b.roleCalls.Add(1)
		b.employeeRole(w, r)
	case "/api/role_privilege_data_ledger":
		b.privilegeCalls.Add(1)
		data := make([]map[string]any, 0, len(b.privileges))
		for _, privilege := range b.privileges {
			data = append(data, map[string]any{
				"id_privilege":     privilege,
				"id_system_object": b.objectID,
				"balance":          1,
			})
		}
		writeJSON(w, map[string]any{"data": data})
	case "/api/system_object_directory":
		b.objectCalls.Add(1)
		writeJSON(w, map[string]any{"data": []map[string]any{{
			"id": b.objectID, "ref": "roles_directory", "status": 1,
		}}})
	default:
		http.NotFound(w, r)
	}
}

func (b *testBackend) employee(w http.ResponseWriter, r *http.Request) {
	if email := r.URL.Query().Get("e_mail__like"); email != "" {
		if email != b.employeeMail {
			writeJSON(w, map[string]any{"data": []any{}})
			return
		}
	}
	if vkID := r.URL.Query().Get("vk_id"); vkID != "" && vkID != b.employeeVK {
		writeJSON(w, map[string]any{"data": []any{}})
		return
	}
	writeJSON(w, map[string]any{"data": []map[string]any{{
		"id": b.employeeID, "email": b.employeeMail, "vk_id": b.employeeVK, "status": 1,
	}}})
}

func (b *testBackend) employeeRole(w http.ResponseWriter, r *http.Request) {
	if b.roleID <= 0 || r.URL.Query().Get("id_employee") != strconv.FormatInt(b.employeeID, 10) {
		writeJSON(w, map[string]any{"data": []any{}})
		return
	}

	groupID := int64(5)
	roleID := b.roleID
	if raw := r.URL.Query().Get("id_role_group"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeJSON(w, map[string]any{"data": []any{}})
			return
		}
		groupID = parsed
	}
	if b.groupRoles != nil {
		var ok bool
		roleID, ok = b.groupRoles[groupID]
		if !ok {
			writeJSON(w, map[string]any{"data": []any{}})
			return
		}
	}

	writeJSON(w, map[string]any{"data": []map[string]any{{
		"id": 1, "id_role": roleID, "id_employee": b.employeeID, "id_role_group": groupID, "balance": 1,
	}}})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func newTestMiddleware(t *testing.T, backend *testBackend, table string) *Middleware {
	t.Helper()
	server := httptest.NewServer(backend)
	t.Cleanup(server.Close)
	return New(Config{
		Enabled:                  true,
		TableName:                table,
		EmployeeDirectoryURL:     server.URL,
		RoleGroupLedgerURL:       server.URL,
		RolePrivilegeLedgerURL:   server.URL,
		SystemObjectDirectoryURL: server.URL,
		CacheTTL:                 time.Minute,
		RequestTimeout:           time.Second,
		AdminEmployeeIDs:         map[int64]struct{}{1: {}},
	})
}

func serve(t *testing.T, middleware *Middleware, method string, headers map[string]string) (int, bool) {
	t.Helper()
	called := false
	handler := middleware.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(method, "/api/test", nil)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder.Code, called
}

func baseBackend() *testBackend {
	return &testBackend{
		employeeID:   42,
		employeeMail: "user@example.com",
		employeeVK:   "12345",
		roleID:       7,
		objectID:     3,
		privileges:   []int64{PrivilegeView},
	}
}

func TestMissingIdentity(t *testing.T) {
	middleware := newTestMiddleware(t, baseBackend(), "roles_directory")
	status, called := serve(t, middleware, http.MethodGet, nil)
	if status != http.StatusUnauthorized || called {
		t.Fatalf("status=%d called=%v, want 401 false", status, called)
	}
}

func TestSourceReadBypassesAuthorization(t *testing.T) {
	middleware := newTestMiddleware(t, baseBackend(), "employee_directory")
	status, called := serve(t, middleware, http.MethodGet, nil)
	if status != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v, want 204 true", status, called)
	}
}

func TestAdminBypassesAuthorization(t *testing.T) {
	backend := baseBackend()
	middleware := newTestMiddleware(t, backend, "roles_directory")
	status, called := serve(t, middleware, http.MethodDelete, map[string]string{
		"X-Forwarded-Employee-Id": "1",
	})
	if status != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v, want 204 true", status, called)
	}
	if backend.objectCalls.Load() != 0 || backend.privilegeCalls.Load() != 0 {
		t.Fatalf("admin bypass called authorization backends")
	}
}

func TestViewAllowed(t *testing.T) {
	middleware := newTestMiddleware(t, baseBackend(), "roles_directory")
	status, called := serve(t, middleware, http.MethodGet, map[string]string{
		"X-Forwarded-Employee-Id": "42",
	})
	if status != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v, want 204 true", status, called)
	}
}

func TestEditDeniedWithViewOnly(t *testing.T) {
	middleware := newTestMiddleware(t, baseBackend(), "roles_directory")
	status, called := serve(t, middleware, http.MethodPut, map[string]string{
		"X-Forwarded-Employee-Id": "42",
	})
	if status != http.StatusForbidden || called {
		t.Fatalf("status=%d called=%v, want 403 false", status, called)
	}
}

func TestDeleteAllowed(t *testing.T) {
	backend := baseBackend()
	backend.privileges = []int64{PrivilegeDelete}
	middleware := newTestMiddleware(t, backend, "roles_directory")
	status, called := serve(t, middleware, http.MethodDelete, map[string]string{
		"X-Forwarded-Employee-Id": "42",
	})
	if status != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v, want 204 true", status, called)
	}
}

func TestBanOverridesOtherPrivileges(t *testing.T) {
	backend := baseBackend()
	backend.privileges = []int64{PrivilegeView, PrivilegeBan}
	middleware := newTestMiddleware(t, backend, "roles_directory")
	status, called := serve(t, middleware, http.MethodGet, map[string]string{
		"X-Forwarded-Employee-Id": "42",
	})
	if status != http.StatusForbidden || called {
		t.Fatalf("status=%d called=%v, want 403 false", status, called)
	}
}

func TestEmailAndVKLoginFallbacks(t *testing.T) {
	tests := []struct {
		name    string
		headers map[string]string
	}{
		{name: "email", headers: map[string]string{"X-Forwarded-Email": "user@example.com"}},
		{name: "vk", headers: map[string]string{"X-Forwarded-Vk-Id": "12345"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			middleware := newTestMiddleware(t, baseBackend(), "roles_directory")
			status, called := serve(t, middleware, http.MethodGet, test.headers)
			if status != http.StatusNoContent || !called {
				t.Fatalf("status=%d called=%v, want 204 true", status, called)
			}
		})
	}
}

func TestPrivilegesAreCached(t *testing.T) {
	backend := baseBackend()
	middleware := newTestMiddleware(t, backend, "roles_directory")
	headers := map[string]string{"X-Forwarded-Employee-Id": "42"}
	if status, called := serve(t, middleware, http.MethodGet, headers); status != http.StatusNoContent || !called {
		t.Fatalf("first request status=%d called=%v", status, called)
	}
	backend.roleCalls.Store(0)
	backend.privilegeCalls.Store(0)
	backend.objectCalls.Store(0)
	if status, called := serve(t, middleware, http.MethodGet, headers); status != http.StatusNoContent || !called {
		t.Fatalf("second request status=%d called=%v", status, called)
	}
	if backend.roleCalls.Load() != 0 || backend.privilegeCalls.Load() != 0 || backend.objectCalls.Load() != 0 {
		t.Fatalf("cached request called backends: role=%d privilege=%d object=%d",
			backend.roleCalls.Load(), backend.privilegeCalls.Load(), backend.objectCalls.Load())
	}
}

func TestSelectedRoleGroupUsesSeparateCache(t *testing.T) {
	backend := baseBackend()
	backend.groupRoles = map[int64]int64{5: 7, 8: 9}
	backend.privileges = []int64{PrivilegeView}
	middleware := newTestMiddleware(t, backend, "roles_directory")

	headers := map[string]string{
		"X-Forwarded-Employee-Id":   "42",
		"X-Forwarded-Role-Group-Id": "5",
	}
	if status, called := serve(t, middleware, http.MethodGet, headers); status != http.StatusNoContent || !called {
		t.Fatalf("first request status=%d called=%v", status, called)
	}

	backend.privileges = []int64{PrivilegeEdit}
	headers["X-Forwarded-Role-Group-Id"] = "8"
	if status, called := serve(t, middleware, http.MethodPut, headers); status != http.StatusNoContent || !called {
		t.Fatalf("second role status=%d called=%v, want separate cache entry", status, called)
	}
}

func TestSelectedRoleGroupMustBelongToEmployee(t *testing.T) {
	backend := baseBackend()
	backend.groupRoles = map[int64]int64{5: 7}
	middleware := newTestMiddleware(t, backend, "roles_directory")

	status, called := serve(t, middleware, http.MethodGet, map[string]string{
		"X-Forwarded-Employee-Id":   "42",
		"X-Forwarded-Role-Group-Id": "8",
	})
	if status != http.StatusForbidden || called {
		t.Fatalf("status=%d called=%v, want 403 false", status, called)
	}
}

func TestRoleGroupDirectorySourceReadBypassesAuthorization(t *testing.T) {
	middleware := newTestMiddleware(t, baseBackend(), "role_group_directory")
	status, called := serve(t, middleware, http.MethodGet, nil)
	if status != http.StatusNoContent || !called {
		t.Fatalf("status=%d called=%v, want 204 true", status, called)
	}
}
