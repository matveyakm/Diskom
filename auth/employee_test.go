package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLookupEmployeeByVKID(t *testing.T) {
	type capturedRequest struct {
		path  string
		query url.Values
	}
	requests := make(chan capturedRequest, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- capturedRequest{path: r.URL.Path, query: r.URL.Query()}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"id":      42,
				"dnumber": "СК-0000000042",
				"name":    "Иванов Иван",
				"status":  1,
				"vk_id":   "12345",
			}},
		})
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	entry, err := app.lookupEmployeeByVKID(context.Background(), " 12345 ")
	if err != nil {
		t.Fatal(err)
	}
	got := <-requests
	if got.path != "/api/employee_directory" {
		t.Errorf("path = %q", got.path)
	}
	for key, want := range map[string]string{
		"vk_id":  "12345",
		"status": "1",
		"limit":  "2",
	} {
		if value := got.query.Get(key); value != want {
			t.Errorf("query %s = %q, want %q", key, value, want)
		}
	}
	if entry.ID != 42 || entry.Name != "Иванов Иван" || entry.VKID != "12345" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestLookupEmployeeByVKIDNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	if _, err := app.lookupEmployeeByVKID(context.Background(), "12345"); !errors.Is(err, errEmployeeNotFound) {
		t.Fatalf("error = %v, want errEmployeeNotFound", err)
	}
}

func TestLookupEmployeeByVKIDDuplicate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"A","status":1,"vk_id":"12345"},{"id":2,"name":"B","status":1,"vk_id":"12345"}]}`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	_, err := app.lookupEmployeeByVKID(context.Background(), "12345")
	if err == nil || !strings.Contains(err.Error(), "matched 2 employees") {
		t.Fatalf("error = %v, want duplicate error", err)
	}
}

func TestLookupEmployeeByVKIDHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	_, err := app.lookupEmployeeByVKID(context.Background(), "12345")
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("error = %v, want HTTP 500", err)
	}
}

func TestLookupEmployeeByVKIDInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	if _, err := app.lookupEmployeeByVKID(context.Background(), "12345"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLinkVKUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":42,"name":"Иванов Иван","status":1,"vk_id":"12345"}]}`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL
	user := User{
		ID:     "vk:12345",
		VKID:   "12345",
		Name:   "Иван Петров",
		Email:  "ivan@example.com",
		Avatar: "https://example.com/avatar.png",
	}

	if err := app.linkVKUser(context.Background(), &user); err != nil {
		t.Fatal(err)
	}
	if user.EmployeeID != 42 {
		t.Errorf("EmployeeID = %d, want 42", user.EmployeeID)
	}
	if user.Name != "Иванов Иван" {
		t.Errorf("Name = %q, want employee directory name", user.Name)
	}
	if user.Email != "ivan@example.com" || user.Avatar != "https://example.com/avatar.png" || user.VKID != "12345" {
		t.Errorf("VK profile fields changed: %+v", user)
	}
}
