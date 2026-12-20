package sagaapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const template = "http://api_ms_{ref}:8443"

func TestResolveRef(t *testing.T) {
	cases := []struct {
		name        string
		endpoint    string
		documentRef string
		want        string
		wantErr     bool
	}{
		{"ordinary endpoint", "organization_directory", "", "http://api_ms_organization_directory:8443/api/organization_directory", false},
		{"document uses kind", "document", "create_organization_document", "http://api_ms_create_organization_document:8443/api/document", false},
		{"files path", "symbolism_document/files", "", "http://api_ms_symbolism_document:8443/api/symbolism_document/files", false},
		{"document without kind", "document", "", "", true},
		{"bad endpoint", "1bad", "", "", true},
		{"bad template", "organization_directory", "", "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tpl := template
			if c.name == "bad template" {
				tpl = "http://api_ms_static:8443"
			}
			got, err := resolveRef(c.endpoint, c.documentRef, tpl)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestExtractRows(t *testing.T) {
	cases := []struct {
		name string
		resp any
		want int
	}{
		{"envelope", map[string]any{"data": []any{map[string]any{"id": float64(1)}, map[string]any{"id": float64(2)}}}, 2},
		{"bare array", []any{map[string]any{"id": float64(1)}}, 1},
		{"empty", map[string]any{"data": []any{}}, 0},
		{"nil", nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := len(extractRows(c.resp)); got != c.want {
				t.Fatalf("got %d rows, want %d", got, c.want)
			}
		})
	}
}

func TestRestoredRows(t *testing.T) {
	rows := []any{map[string]any{"id": float64(7), "ddate": "2026-12-09"}}
	got := restoredRows(map[string]any{"deleted": rows})
	if len(got) != 1 || got[0]["id"] != float64(7) {
		t.Fatalf("snapshot not restored: %#v", got)
	}
	if len(restoredRows(nil)) != 0 || len(restoredRows(map[string]any{})) != 0 {
		t.Fatal("expected no rows for empty snapshot")
	}
}

func TestStepCallerDefaultsTemplate(t *testing.T) {
	c := newStepCaller(nil)
	if !strings.Contains(c.template, "{ref}") {
		t.Fatalf("default template lost: %q", c.template)
	}
}

// testCaller — stepCaller на тестовом сервере: URL подставляется в {ref},
// resolving даёт <srv.URL>/some_endpoint/api/some_endpoint.
func testCaller(srv *httptest.Server) *stepCaller {
	return &stepCaller{client: srv.Client(), template: srv.URL + "/{ref}"}
}

func writeRows(w http.ResponseWriter, rows []any, pagination map[string]any) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"data": rows, "pagination": pagination,
	})
}

func TestCallRejectsInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data": [ this is not json`))
	}))
	defer srv.Close()

	_, err := testCaller(srv).call(context.Background(), http.MethodGet, "some_endpoint", "", nil, nil, 0)
	if err == nil {
		t.Fatal("expected error for invalid JSON response")
	}
	e, ok := err.(*stepError)
	if !ok || e.Kind != "rejected" {
		t.Fatalf("want rejected stepError, got %#v", err)
	}
}

func TestSnapshotRowsPaginates(t *testing.T) {
	const total = 150 // больше дефолтных 20 и больше одной страницы
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id_document") != "7" {
			http.Error(w, "filter lost", http.StatusInternalServerError)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		end := offset + limit
		if end > total {
			end = total
		}
		rows := make([]any, 0, end-offset)
		for i := offset; i < end; i++ {
			rows = append(rows, map[string]any{"id": float64(i + 1)})
		}
		writeRows(w, rows, map[string]any{"total_count": total, "has_next": end < total})
	}))
	defer srv.Close()

	rows, err := testCaller(srv).snapshotRows(context.Background(), "some_endpoint", "",
		url.Values{"id_document": {"7"}})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(rows) != total {
		t.Fatalf("got %d rows, want %d", len(rows), total)
	}
	for i, row := range rows {
		if row["id"] != float64(i+1) {
			t.Fatalf("row %d: got %#v", i, row["id"])
		}
	}
}

func TestSnapshotRowsUsesHasNext(t *testing.T) {
	// Сервер игнорирует limit/offset, отдаёт по одной строке и честно говорит
	// has_next: считаться по числу строк нельзя.
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeRows(w, []any{map[string]any{"id": float64(calls)}},
			map[string]any{"has_next": calls < 3})
	}))
	defer srv.Close()

	rows, err := testCaller(srv).snapshotRows(context.Background(), "some_endpoint", "", nil)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("got %d rows, want 3 (calls=%d)", len(rows), calls)
	}
}

func TestSnapshotRowsStopsOnCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rows := make([]any, snapshotPageSize)
		for i := range rows {
			rows[i] = map[string]any{"id": float64(i)}
		}
		writeRows(w, rows, map[string]any{"has_next": true, "total_count": 1000000})
	}))
	defer srv.Close()

	if _, err := testCaller(srv).snapshotRows(context.Background(), "some_endpoint", "", nil); err == nil {
		t.Fatal("expected cap error on never-ending pages")
	}
}

func TestSnapshotRowsSinglePageWithoutPagination(t *testing.T) {
	// /files отдаёт {data:[...]} без pagination и игнорирует limit/offset:
	// это одна страница, даже если строк ровно snapshotPageSize.
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		rows := make([]any, snapshotPageSize)
		for i := range rows {
			rows[i] = map[string]any{"id": float64(i)}
		}
		writeRows(w, rows, nil)
	}))
	defer srv.Close()

	rows, err := testCaller(srv).snapshotRows(context.Background(), "some_endpoint", "", nil)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if len(rows) != snapshotPageSize {
		t.Fatalf("got %d rows, want %d", len(rows), snapshotPageSize)
	}
}

func TestSnapshotRowsPropagatesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := testCaller(srv).snapshotRows(context.Background(), "some_endpoint", "", nil); err == nil {
		t.Fatal("expected error on failed snapshot GET")
	}
}
