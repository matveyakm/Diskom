package linkapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchDocumentRefsFiltersAndPaginates(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/system_object_directory" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		if page == "1" {
			_, _ = w.Write([]byte(`{
				"data":[
					{"ref":"appointment_document","id_group":2,"status":1},
					{"ref":"dir","id_group":1,"status":1},
					{"ref":"group1","is_group":true,"id_group":2,"status":1},
					{"ref":"dead","id_group":2,"status":0},
					{"ref":"#","id_group":2,"status":1},
					{"ref":"","id_group":2,"status":1},
					{"ref":"appointment_document","id_group":2,"status":1}
				],
				"pagination":{"has_next":true}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"data":[
				{"ref":"career_report","id_group":3,"status":1},
				{"ref":"ledger1","id_group":4,"status":1}
			],
			"pagination":{"has_next":false}
		}`))
	}))
	defer srv.Close()

	refs, err := fetchDocumentRefs(srv.URL)
	if err != nil {
		t.Fatalf("fetchDocumentRefs: %v", err)
	}
	if len(refs) != 2 || refs[0] != "appointment_document" || refs[1] != "career_report" {
		t.Fatalf("refs = %v, want [appointment_document career_report]", refs)
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("pages = %v, want [1 2]", pages)
	}
}

func TestFetchDocumentRefsErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"http 500", http.StatusInternalServerError, `{"error":"boom"}`},
		{"broken json", http.StatusOK, `not json`},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(tt.body))
		}))
		_, err := fetchDocumentRefs(srv.URL)
		srv.Close()
		if err == nil {
			t.Fatalf("%s: expected error", tt.name)
		}
	}
}

func TestFetchDocumentRefsEmptyMenu(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[],"pagination":{"has_next":false}}`))
	}))
	defer srv.Close()
	refs, err := fetchDocumentRefs(srv.URL)
	if err != nil {
		t.Fatalf("fetchDocumentRefs: %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("refs = %v, want empty", refs)
	}
}

func TestRetryService(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    int64
		wantErr string
	}{
		{"ok", http.StatusOK, `{"requeued":3}`, 3, ""},
		{"http 500", http.StatusInternalServerError, ``, 0, "status 500"},
		{"broken json", http.StatusOK, `not json`, 0, "invalid response"},
	}
	for _, tt := range tests {
		var gotPath, gotMethod, gotToken string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotMethod = r.URL.Path, r.Method
			gotToken = r.Header.Get("X-Internal-Token")
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(tt.body))
		}))

		got, err := retryService(srv.Client(), srv.URL+"/{ref}", "secret", "svc")
		srv.Close()

		if tt.wantErr == "" {
			if err != nil {
				t.Fatalf("%s: unexpected error %v", tt.name, err)
			}
			if got != tt.want {
				t.Fatalf("%s: requeued = %d, want %d", tt.name, got, tt.want)
			}
		} else {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("%s: err = %v, want containing %q", tt.name, err, tt.wantErr)
			}
		}
		if gotMethod != http.MethodPost || gotPath != "/svc/internal/outbox/retry" || gotToken != "secret" {
			t.Fatalf("%s: request = %s %s token=%q", tt.name, gotMethod, gotPath, gotToken)
		}
	}
}
