package linkoutbox

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIsPermanentStatus(t *testing.T) {
	tests := []struct {
		status int
		want   bool
	}{
		{http.StatusBadRequest, true},
		{http.StatusRequestEntityTooLarge, true},
		{http.StatusUnsupportedMediaType, true},
		{http.StatusUnprocessableEntity, true},
		{http.StatusOK, false},
		{http.StatusUnauthorized, false},
		{http.StatusNotFound, false},
		{http.StatusTooManyRequests, false},
		{http.StatusInternalServerError, false},
		{http.StatusServiceUnavailable, false},
	}
	for _, tt := range tests {
		if got := isPermanentStatus(tt.status); got != tt.want {
			t.Fatalf("isPermanentStatus(%d) = %v, want %v", tt.status, got, tt.want)
		}
	}
}

func TestBackoffStaysWithinJitter(t *testing.T) {
	tests := []struct {
		attempts int
		base     time.Duration
	}{
		{0, 2 * time.Second}, // нормализуется в 1
		{1, 2 * time.Second},
		{3, 8 * time.Second},
		{10, 15 * time.Minute}, // 1024s упирается в cap
		{99, 15 * time.Minute}, // нормализуется в 10
	}
	for _, tt := range tests {
		got := backoff(tt.attempts)
		min := tt.base*8/10 - time.Millisecond
		max := tt.base*12/10 + time.Millisecond
		if got < min || got > max {
			t.Fatalf("backoff(%d) = %v, want within [%v, %v]", tt.attempts, got, min, max)
		}
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		in   string
		max  int
		want string
	}{
		{"", 5, ""},
		{"abc", 5, "abc"},
		{"abcde", 5, "abcde"},
		{"abcdef", 5, "abcde"},
	}
	for _, tt := range tests {
		if got := truncate(tt.in, tt.max); got != tt.want {
			t.Fatalf("truncate(%q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
		}
	}
}

func TestDecideFailure(t *testing.T) {
	now := time.Now()
	recent := now.Add(-time.Hour)
	old := now.Add(-13 * time.Hour)
	permanent := &deliveryError{status: http.StatusBadRequest, retryable: false}
	temporary := &deliveryError{status: http.StatusInternalServerError, retryable: true}

	tests := []struct {
		name      string
		first     *time.Time
		err       error
		retryable bool
		intoDLQ   bool
		setFirst  bool
	}{
		{"permanent, no first", nil, permanent, false, true, true},
		{"permanent, with first", &recent, permanent, false, true, false},
		{"temporary, first attempt", nil, temporary, true, false, true},
		{"temporary, within window", &recent, temporary, true, false, false},
		{"temporary, window expired", &old, temporary, true, true, false},
		{"plain network error", nil, errors.New("dial tcp: timeout"), true, false, true},
	}
	for _, tt := range tests {
		got := decideFailure(Event{FirstFailedAt: tt.first}, tt.err, now)
		if got.Retryable != tt.retryable || got.IntoDLQ != tt.intoDLQ || got.SetFirstFailed != tt.setFirst {
			t.Fatalf("decideFailure(%s) = %+v, want retryable=%v intoDLQ=%v setFirst=%v",
				tt.name, got, tt.retryable, tt.intoDLQ, tt.setFirst)
		}
	}
}

func TestSendEventPayloadAndRetryable(t *testing.T) {
	event := Event{
		ParentEndpoint: "appointment_document",
		ParentID:       1,
		ChildEndpoint:  "position_removal_document",
		ChildID:        2,
		IdUser:         7,
	}

	tests := []struct {
		status        int
		wantErr       bool
		wantRetryable bool
	}{
		{http.StatusOK, false, false},
		{http.StatusBadRequest, true, false},
		{http.StatusRequestEntityTooLarge, true, false},
		{http.StatusInternalServerError, true, true},
		{http.StatusServiceUnavailable, true, true},
	}
	for _, tt := range tests {
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != "/api/document_link" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Errorf("decode body: %v", err)
			}
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(`{"error":"test"}`))
		}))

		err := sendEvent(srv.Client(), srv.URL, event)
		srv.Close()

		if (err != nil) != tt.wantErr {
			t.Fatalf("status %d: err = %v, wantErr %v", tt.status, err, tt.wantErr)
		}
		if tt.wantErr {
			var de *deliveryError
			if !errors.As(err, &de) {
				t.Fatalf("status %d: expected *deliveryError, got %T", tt.status, err)
			}
			if de.retryable != tt.wantRetryable {
				t.Fatalf("status %d: retryable = %v, want %v", tt.status, de.retryable, tt.wantRetryable)
			}
		}
		if _, ok := gotBody["link_type"]; ok {
			t.Fatalf("payload must not contain link_type: %v", gotBody)
		}
		want := map[string]any{
			"parent_endpoint": "appointment_document",
			"parent_id":       float64(1),
			"child_endpoint":  "position_removal_document",
			"child_id":        float64(2),
			"id_user":         float64(7),
		}
		for k, v := range want {
			if gotBody[k] != v {
				t.Fatalf("status %d: payload[%q] = %v, want %v", tt.status, k, gotBody[k], v)
			}
		}
	}
}
