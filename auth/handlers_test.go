package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func testApp() *App {
	return &App{
		cfg: Config{
			Provider:      "mock",
			SessionSecret: []byte("test-secret-test-secret-test-secret"),
			SessionTTL:    time.Hour,
			StateTTL:      5 * time.Minute,
			CookieSecure:  true,
			MockUsers: []User{
				{ID: "mock:chair", Name: "Председатель", Email: "chair@test.local", Job: "Председатель"},
			},
		},
		client: &http.Client{Timeout: 2 * time.Second},
	}
}

func requestWithSession(t *testing.T, app *App, method, target string, body io.Reader) *http.Request {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := app.setSession(rec, app.cfg.MockUsers[0]); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, target, body)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req
}

func TestSanitizeRedirect(t *testing.T) {
	cases := map[string]string{
		"":                       "/",
		"/table/1":               "/table/1",
		"/table/1?x=2":           "/table/1?x=2",
		"https://evil.example/":  "/",
		"//evil.example/":        "/",
		"javascript:alert(1)":    "/",
		"/\\evil":                "/",
		"/ok\r\nSet-Cookie: x=1": "/",
		"https://good.example/x": "/",
	}
	for in, want := range cases {
		if got := sanitizeRedirect(in); got != want {
			t.Errorf("sanitizeRedirect(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVerifyRedirectsAnonymousHTML(t *testing.T) {
	app := testApp()
	req := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	req.Header.Set("X-Forwarded-Uri", "/table/1?x=2")
	rec := httptest.NewRecorder()

	app.verify(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	want := "/auth/login?rd=" + url.QueryEscape("/table/1?x=2")
	if got := rec.Header().Get("Location"); got != want {
		t.Fatalf("Location = %q, want %q", got, want)
	}
}

func TestVerifyReturns401ForAPI(t *testing.T) {
	app := testApp()
	req := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	req.Header.Set("X-Forwarded-Uri", "/api/employee_directory/employees")
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()

	app.verify(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "unauthorized" {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestVerifyAuthenticated(t *testing.T) {
	app := testApp()
	req := requestWithSession(t, app, http.MethodGet, "/auth/verify", nil)
	req.Header.Set("X-Forwarded-Uri", "/table/1")
	rec := httptest.NewRecorder()

	app.verify(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("X-Forwarded-User"); got != "mock:chair" {
		t.Fatalf("X-Forwarded-User = %q", got)
	}
	if got := rec.Header().Get("X-Forwarded-Email"); got != "chair@test.local" {
		t.Fatalf("X-Forwarded-Email = %q", got)
	}
}

func TestVerifySetsVKHeader(t *testing.T) {
	app := testApp()
	app.cfg.MockUsers[0].VKID = "12345"
	req := requestWithSession(t, app, http.MethodGet, "/auth/verify", nil)
	req.Header.Set("X-Forwarded-Uri", "/api/test")
	rec := httptest.NewRecorder()

	app.verify(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("X-Forwarded-Vk-Id"); got != "12345" {
		t.Fatalf("X-Forwarded-Vk-Id = %q", got)
	}
}

func TestMockLoginFlow(t *testing.T) {
	app := testApp()

	loginReq := httptest.NewRequest(http.MethodGet, "/auth/login?rd=/table/7", nil)
	loginRec := httptest.NewRecorder()
	app.login(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login status = %d", loginRec.Code)
	}
	var stateCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == stateCookieName {
			stateCookie = c
		}
	}
	if stateCookie == nil {
		t.Fatal("state cookie not set")
	}
	m := regexp.MustCompile(`name="state" value="([^"]+)"`).FindStringSubmatch(loginRec.Body.String())
	if len(m) != 2 {
		t.Fatalf("state not found in login page")
	}

	form := url.Values{"state": {m[1]}, "user": {"mock:chair"}}
	postReq := httptest.NewRequest(http.MethodPost, "/auth/mock-login", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.AddCookie(stateCookie)
	postRec := httptest.NewRecorder()
	app.mockLogin(postRec, postReq)

	if postRec.Code != http.StatusFound {
		t.Fatalf("mock login status = %d, body=%s", postRec.Code, postRec.Body.String())
	}
	if got := postRec.Header().Get("Location"); got != "/table/7" {
		t.Fatalf("redirect = %q", got)
	}
	var sessionCookie *http.Cookie
	for _, c := range postRec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("session cookie not set")
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	verifyReq.Header.Set("X-Forwarded-Uri", "/api/test")
	verifyReq.AddCookie(sessionCookie)
	verifyRec := httptest.NewRecorder()
	app.verify(verifyRec, verifyReq)
	if verifyRec.Code != http.StatusOK {
		t.Fatalf("verify status = %d", verifyRec.Code)
	}
}
