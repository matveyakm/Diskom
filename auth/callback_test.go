package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newVKCallbackApp(t *testing.T, employeeHandler http.HandlerFunc) *App {
	t.Helper()

	vkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "vk-access-token",
				"user_id":      12345,
			})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{
					"user_id":    12345,
					"first_name": "Иван",
					"last_name":  "Петров",
					"email":      "ivan@example.com",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(vkSrv.Close)

	employeeSrv := httptest.NewServer(employeeHandler)
	t.Cleanup(employeeSrv.Close)

	app := testApp()
	app.cfg.Provider = "vk"
	app.cfg.EmployeeDirectoryURL = employeeSrv.URL
	app.cfg.VK = VKConfig{
		ClientID:    "client-id",
		RedirectURI: "https://app.example/auth/callback",
		TokenURL:    vkSrv.URL + "/token",
		UserInfoURL: vkSrv.URL + "/user",
	}
	return app
}

func vkCallbackRequest(t *testing.T, app *App) *http.Request {
	t.Helper()

	st := stateData{
		State:     "state-value",
		Verifier:  "verifier-value",
		Redirect:  "/table/7",
		ExpiresAt: time.Now().Add(time.Minute).Unix(),
	}
	rec := httptest.NewRecorder()
	if err := app.setState(rec, st); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/callback?state=state-value&code=auth-code&device_id=device-1", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req
}

func TestVKCallbackLinksEmployee(t *testing.T) {
	app := newVKCallbackApp(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":42,"name":"Иванов Иван","status":1,"vk_id":"12345"}]}`))
	})

	rec := httptest.NewRecorder()
	app.callback(rec, vkCallbackRequest(t, app))

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Location"); got != "/table/7" {
		t.Fatalf("Location = %q", got)
	}

	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("session cookie not set")
	}

	var s session
	if err := app.unsign(sessionCookie.Value, &s); err != nil {
		t.Fatal(err)
	}
	if s.User.EmployeeID != 42 {
		t.Errorf("EmployeeID = %d, want 42", s.User.EmployeeID)
	}
	if s.User.Name != "Иванов Иван" {
		t.Errorf("Name = %q, want directory name", s.User.Name)
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	verifyReq.Header.Set("X-Forwarded-Uri", "/api/test")
	verifyReq.AddCookie(sessionCookie)
	verifyRec := httptest.NewRecorder()
	app.verify(verifyRec, verifyReq)

	if verifyRec.Code != http.StatusOK {
		t.Fatalf("verify status = %d", verifyRec.Code)
	}
	if got := verifyRec.Header().Get("X-Forwarded-Employee-Id"); got != "42" {
		t.Fatalf("X-Forwarded-Employee-Id = %q", got)
	}
}

func TestVKCallbackRejectsUnlinkedEmployee(t *testing.T) {
	app := newVKCallbackApp(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	})

	rec := httptest.NewRecorder()
	app.callback(rec, vkCallbackRequest(t, app))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			t.Fatal("session cookie must not be set")
		}
	}
}

func TestVKCallbackDirectoryError(t *testing.T) {
	app := newVKCallbackApp(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})

	rec := httptest.NewRecorder()
	app.callback(rec, vkCallbackRequest(t, app))

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
}
