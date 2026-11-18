package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestVKLoginURL(t *testing.T) {
	app := testApp()
	app.cfg.VK = VKConfig{
		ClientID:    "client-id",
		RedirectURI: "https://app.example/auth/callback",
		Scope:       "vkid.personal_info email",
		AuthURL:     "https://id.vk.com/authorize",
	}

	raw := app.vkLoginURL("state-value", "challenge-value")
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	checks := map[string]string{
		"response_type":         "code",
		"client_id":             "client-id",
		"redirect_uri":          "https://app.example/auth/callback",
		"scope":                 "vkid.personal_info email",
		"state":                 "state-value",
		"code_challenge":        "challenge-value",
		"code_challenge_method": "S256",
	}
	for key, want := range checks {
		if got := q.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestVKExchangeAndUser(t *testing.T) {
	var tokenForm, userForm url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			tokenForm = r.PostForm
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "vk-access-token",
				"user_id":      12345,
			})
		case "/user":
			userForm = r.PostForm
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{
					"user_id":    12345,
					"first_name": "Иван",
					"last_name":  "Петров",
					"email":      "ivan@example.com",
					"avatar":     "https://example.com/avatar.png",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.VK = VKConfig{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		ServiceToken: "service-token",
		RedirectURI:  "https://app.example/auth/callback",
		TokenURL:     srv.URL + "/token",
		UserInfoURL:  srv.URL + "/user",
	}

	accessToken, err := app.exchangeVKCode(context.Background(), "auth-code", "device-1", "verifier-1")
	if err != nil {
		t.Fatal(err)
	}
	if accessToken != "vk-access-token" {
		t.Fatalf("accessToken = %q", accessToken)
	}

	for key, want := range map[string]string{
		"grant_type":    "authorization_code",
		"code":          "auth-code",
		"device_id":     "device-1",
		"code_verifier": "verifier-1",
		"redirect_uri":  "https://app.example/auth/callback",
		"client_id":     "client-id",
		"client_secret": "client-secret",
		"service_token": "service-token",
	} {
		if got := tokenForm.Get(key); got != want {
			t.Errorf("token form %s = %q, want %q", key, got, want)
		}
	}

	user, err := app.fetchVKUser(context.Background(), accessToken)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "vk:12345" || user.VKID != "12345" {
		t.Errorf("unexpected user id: %+v", user)
	}
	if user.Name != "Иван Петров" || user.Email != "ivan@example.com" {
		t.Errorf("unexpected user profile: %+v", user)
	}
	if userForm.Get("access_token") != accessToken || userForm.Get("client_id") != "client-id" {
		t.Errorf("unexpected user_info form: %v", userForm)
	}
}

func TestVKErrorResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":             "invalid_grant",
			"error_description": "code expired",
		})
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.VK = VKConfig{
		ClientID:    "client-id",
		RedirectURI: "https://app.example/auth/callback",
		TokenURL:    srv.URL,
	}

	if _, err := app.exchangeVKCode(context.Background(), "code", "device", "verifier"); err == nil {
		t.Fatal("expected an error")
	}
}
