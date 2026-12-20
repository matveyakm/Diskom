package restController

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestForwardedHTTPClient(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	base := &http.Client{Timeout: time.Second}
	incoming := http.Header{}
	incoming.Set("X-Forwarded-Employee-Id", "42")
	incoming.Set("X-Forwarded-Role-Group-Id", "7")
	incoming.Set("X-Other", "skip")
	client := forwardedHTTPClient(base, incoming)
	if client == base {
		t.Fatal("client with forwarded headers must be a copy")
	}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()
	if got.Get("X-Forwarded-Employee-Id") != "42" {
		t.Fatalf("employee header = %q", got.Get("X-Forwarded-Employee-Id"))
	}
	if got.Get("X-Forwarded-Role-Group-Id") != "7" {
		t.Fatalf("role group header = %q", got.Get("X-Forwarded-Role-Group-Id"))
	}
	if got.Get("X-Other") != "" {
		t.Fatalf("unexpected forwarded header: %q", got.Get("X-Other"))
	}
	if forwardedHTTPClient(base, http.Header{}) != base {
		t.Fatal("client without forwarded headers must be reused")
	}
}
