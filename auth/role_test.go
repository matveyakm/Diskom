package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type roleBackendGroup struct {
	ID   int64
	Role int64
	Name string
}

func newRoleApp(t *testing.T, groups []roleBackendGroup) *App {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/role_group_data_ledger":
			data := make([]map[string]any, 0, len(groups))
			for i, group := range groups {
				data = append(data, map[string]any{
					"id":            i + 1,
					"id_role_group": group.ID,
					"id_role":       group.Role,
					"id_employee":   42,
					"balance":       1,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "/api/role_group_directory":
			data := make([]map[string]any, 0, len(groups))
			for _, group := range groups {
				data = append(data, map[string]any{
					"id": group.ID, "name": group.Name, "status": 1,
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	app := testApp()
	app.cfg.Provider = "email"
	app.cfg.RoleGroupLedgerURL = server.URL
	app.cfg.RoleGroupDirectoryURL = server.URL
	return app
}

func roleUser() User {
	return User{ID: "email:user@example.com", Name: "Иван Петров", Email: "user@example.com", EmployeeID: 42}
}

func cookieByName(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name && cookie.Value != "" {
			return cookie
		}
	}
	return nil
}

func TestCompleteLoginWithoutRolesDenies(t *testing.T) {
	app := newRoleApp(t, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)

	app.completeLogin(rec, req, roleUser(), "/profile")

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403", rec.Code)
	}
	if cookieByName(rec, sessionCookieName) != nil {
		t.Fatal("session cookie must not be set")
	}
}

func TestCompleteLoginWithOneRoleSelectsIt(t *testing.T) {
	app := newRoleApp(t, []roleBackendGroup{{ID: 5, Role: 7, Name: "Секретарь"}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)

	app.completeLogin(rec, req, roleUser(), "/profile")

	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/profile" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := cookieByName(rec, sessionCookieName)
	if cookie == nil {
		t.Fatal("session cookie not set")
	}
	var s session
	if err := app.unsign(cookie.Value, &s); err != nil {
		t.Fatal(err)
	}
	if s.User.RoleGroupID != 5 || s.User.RoleID != 7 || s.User.RoleGroupName != "Секретарь" {
		t.Fatalf("unexpected role in session: %+v", s.User)
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	verifyReq.AddCookie(cookie)
	verifyRec := httptest.NewRecorder()
	app.verify(verifyRec, verifyReq)
	if got := verifyRec.Header().Get("X-Forwarded-Role-Group-Id"); got != "5" {
		t.Fatalf("X-Forwarded-Role-Group-Id = %q", got)
	}
	if got := verifyRec.Header().Get("X-Forwarded-Role-Id"); got != "7" {
		t.Fatalf("X-Forwarded-Role-Id = %q", got)
	}
}

func TestRoleSelectionFlow(t *testing.T) {
	app := newRoleApp(t, []roleBackendGroup{
		{ID: 5, Role: 7, Name: "Секретарь"},
		{ID: 8, Role: 9, Name: "Председатель"},
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)

	app.completeLogin(rec, req, roleUser(), "/profile?tab=roles")

	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/auth/select-role" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	pendingCookie := cookieByName(rec, rolePendingCookieName)
	if pendingCookie == nil {
		t.Fatal("role pending cookie not set")
	}
	if cookieByName(rec, sessionCookieName) != nil {
		t.Fatal("session cookie must not be set before role selection")
	}

	pageRec := httptest.NewRecorder()
	pageReq := httptest.NewRequest(http.MethodGet, "/auth/select-role", nil)
	pageReq.AddCookie(pendingCookie)
	app.selectRole(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("selection page status=%d", pageRec.Code)
	}
	if !strings.Contains(pageRec.Body.String(), "Секретарь") || !strings.Contains(pageRec.Body.String(), "Председатель") {
		t.Fatal("selection page does not contain role names")
	}

	form := url.Values{"role_group": {"8"}, "rd": {"/profile?tab=roles"}}
	postRec := httptest.NewRecorder()
	postReq := httptest.NewRequest(http.MethodPost, "/auth/select-role", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.AddCookie(pendingCookie)
	app.selectRole(postRec, postReq)

	if postRec.Code != http.StatusFound || postRec.Header().Get("Location") != "/profile?tab=roles" {
		t.Fatalf("status=%d location=%q", postRec.Code, postRec.Header().Get("Location"))
	}
	sessionCookie := cookieByName(postRec, sessionCookieName)
	if sessionCookie == nil {
		t.Fatal("session cookie not set after role selection")
	}
	var s session
	if err := app.unsign(sessionCookie.Value, &s); err != nil {
		t.Fatal(err)
	}
	if s.User.RoleGroupID != 8 || s.User.RoleID != 9 || s.User.RoleGroupName != "Председатель" {
		t.Fatalf("unexpected selected role: %+v", s.User)
	}
}

func TestSwitchRole(t *testing.T) {
	app := newRoleApp(t, []roleBackendGroup{
		{ID: 5, Role: 7, Name: "Секретарь"},
		{ID: 8, Role: 9, Name: "Председатель"},
	})
	user := roleUser()
	user.RoleGroupID = 5
	user.RoleID = 7
	user.RoleGroupName = "Секретарь"

	sessionRec := httptest.NewRecorder()
	if err := app.setSession(sessionRec, user); err != nil {
		t.Fatal(err)
	}
	sessionCookie := cookieByName(sessionRec, sessionCookieName)

	pageRec := httptest.NewRecorder()
	pageReq := httptest.NewRequest(http.MethodGet, "/auth/switch-role?rd=/profile", nil)
	pageReq.AddCookie(sessionCookie)
	app.switchRole(pageRec, pageReq)
	if pageRec.Code != http.StatusOK {
		t.Fatalf("switch page status=%d", pageRec.Code)
	}
	if !strings.Contains(pageRec.Body.String(), `value="5" required checked`) {
		t.Fatal("current role is not selected")
	}

	form := url.Values{"role_group": {"8"}, "rd": {"/profile"}}
	postRec := httptest.NewRecorder()
	postReq := httptest.NewRequest(http.MethodPost, "/auth/switch-role?rd=/profile", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.AddCookie(sessionCookie)
	app.switchRole(postRec, postReq)

	if postRec.Code != http.StatusFound || postRec.Header().Get("Location") != "/profile" {
		t.Fatalf("status=%d location=%q", postRec.Code, postRec.Header().Get("Location"))
	}
	updated := cookieByName(postRec, sessionCookieName)
	if updated == nil {
		t.Fatal("session cookie not updated")
	}
	var s session
	if err := app.unsign(updated.Value, &s); err != nil {
		t.Fatal(err)
	}
	if s.User.RoleGroupID != 8 || s.User.RoleID != 9 || s.User.RoleGroupName != "Председатель" {
		t.Fatalf("unexpected switched role: %+v", s.User)
	}
	if time.Unix(s.ExpiresAt, 0).Before(time.Now()) {
		t.Fatal("session expired")
	}
}
