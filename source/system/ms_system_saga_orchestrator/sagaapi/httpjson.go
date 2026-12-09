package sagaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"shared/config"
)

const stepTimeout = 5 * time.Second

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

type stepCaller struct {
	client   *http.Client
	template string
}

func newStepCaller(cfg *config.Config) *stepCaller {
	t := ""
	if cfg != nil {
		t = strings.TrimSpace(cfg.Server.ServiceURLTemplate)
	}
	if t == "" {
		t = "http://api_ms_{ref}:8443"
	}
	return &stepCaller{client: &http.Client{Timeout: stepTimeout}, template: t}
}

// resolveRef строит адрес шага. В system_object_directory отдельного end_point
// нет: ref и есть endpoint. Исключение — шапка document, она живёт в БД
// сервиса своего вида (kind).
func resolveRef(endpoint, documentRef, template string) (string, error) {
	if !reEndpoint.MatchString(endpoint) {
		return "", fmt.Errorf("invalid endpoint %q", endpoint)
	}
	ref := endpoint
	if endpoint == "document" {
		ref = documentRef
	}
	if !reEndpoint.MatchString(ref) {
		return "", fmt.Errorf("cannot resolve ref for %q", endpoint)
	}
	if !strings.Contains(template, "{ref}") {
		return "", fmt.Errorf("SERVICE_URL_TEMPLATE has no {ref}")
	}
	return strings.ReplaceAll(template, "{ref}", ref) + "/api/" + endpoint, nil
}

// extractRows достаёт все строки из ответа списка ({data: [...]} или [...]).
func extractRows(resp any) []map[string]any {
	var raw []any
	switch v := resp.(type) {
	case []any:
		raw = v
	case map[string]any:
		if d, ok := v["data"].([]any); ok {
			raw = d
		}
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if rec, ok := item.(map[string]any); ok {
			out = append(out, rec)
		}
	}
	return out
}

// restoredRows достаёт снимок удалённых строк из журнала шага (для recovery).
func restoredRows(resp any) []map[string]any {
	m, ok := resp.(map[string]any)
	if !ok {
		return nil
	}
	return extractRows(m["deleted"])
}

// call делает один шаг. POST не ретраится: дубли созданий убираются
// компенсацией по id_transaction, а не повторной отправкой.
func (c *stepCaller) call(
	ctx context.Context, method, endpoint, documentRef string,
	params url.Values, body map[string]any, retries int,
) (any, error) {
	base, err := resolveRef(endpoint, documentRef, c.template)
	if err != nil {
		return nil, err
	}
	if len(params) > 0 {
		base += "?" + params.Encode()
	}

	var lastErr error
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1<<uint(attempt-1)) * time.Second):
			}
		}
		var reader io.Reader
		if method == http.MethodPost || method == http.MethodPut {
			raw, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			reader = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, base, reader)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := strings.TrimSpace(string(data))
			if len(msg) > 4096 {
				msg = msg[:4096]
			}
			lastErr = fmt.Errorf("%s %s: %d %s", method, endpoint, resp.StatusCode, msg)
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
				return nil, lastErr
			}
			continue
		}
		var out any
		if len(data) > 0 {
			_ = json.Unmarshal(data, &out)
		}
		return out, nil
	}
	return nil, lastErr
}
