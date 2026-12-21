package sagaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shared/config"
)

const (
	stepTimeout = 2 * time.Second
	// Общий таймаут саги: 64 шага — защитный кап, живые пайплайны ≤7.
	// Ограничение нужно, чтобы сага не оставалась в running вечно.
	sagaExecTimeout = 2 * time.Minute
)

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
	// Имя контейнера берётся из первого сегмента: у файловых роутов
	// end_point вида "<ref>/files", но сервис один — api_ms_<ref>.
	ref := strings.SplitN(endpoint, "/", 2)[0]
	if endpoint == "document" {
		ref = documentRef
	}
	if !reRef.MatchString(ref) {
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

func paginationOf(resp any) (map[string]any, bool) {
	m, ok := resp.(map[string]any)
	if !ok {
		return nil, false
	}
	pg, ok := m["pagination"].(map[string]any)
	return pg, ok
}

const (
	snapshotPageSize = 100 // maxLimit в shared/controller/ParsePaginationParams
	maxSnapshotPages = 100 // кап на журнал и память: 10 000 строк
)

// snapshotRows снимает ВСЕ строки, которые удалит DELETE, до самого удаления.
// DELETE отдаёт 204 без тела, поэтому без снимка откат нечего восстанавливать.
// Бэкенд по умолчанию отдаёт 20 строк и режет limit на 100 — ходим по страницам
// и верим pagination, а не только числу строк в ответе (сервис мог limit
// проигнорировать). Ошибка или кап — честный отказ, а не тихое удаление.
func (c *stepCaller) snapshotRows(
	ctx context.Context, endpoint, documentRef string, params url.Values,
) ([]map[string]any, error) {
	out := make([]map[string]any, 0)
	for page := 0; page < maxSnapshotPages; page++ {
		pageParams := url.Values{}
		for k, v := range params {
			pageParams[k] = append([]string(nil), v...)
		}
		pageParams.Set("limit", strconv.Itoa(snapshotPageSize))
		pageParams.Set("offset", strconv.Itoa(page*snapshotPageSize))

		resp, err := c.call(ctx, http.MethodGet, endpoint, documentRef, pageParams, nil, 1)
		if err != nil {
			return nil, err
		}
		rows := extractRows(resp)
		out = append(out, rows...)

		// Без pagination endpoint отдаёт список целиком (пример — /files):
		// это одна страница, повторять GET нельзя (иначе дубли и кап).
		pg, hasPagination := paginationOf(resp)
		if !hasPagination {
			return out, nil
		}
		more := len(rows) == snapshotPageSize
		if total, ok := toFloat(pg["total_count"]); ok {
			more = float64(len(out)) < total
		}
		if hasNext, ok := pg["has_next"].(bool); ok {
			more = hasNext
		}
		if !more {
			return out, nil
		}
	}
	return nil, fmt.Errorf("snapshot of %s exceeds %d rows",
		endpoint, snapshotPageSize*maxSnapshotPages)
}

// stepError разделяет «что сказать пользователю» и «что оставить в журнале».
type stepError struct {
	Message string // короткое, уходит в ответе фронту и в saga.error
	Detail  string // URL, код, тело ответа — только в журнале шага
	Kind    string // "unavailable" | "rejected"
}

func (e *stepError) Error() string { return e.Message }

func detailOf(err error) string {
	if e, ok := err.(*stepError); ok {
		return e.Detail
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func kindOf(err error) string {
	if e, ok := err.(*stepError); ok {
		return e.Kind
	}
	return "unavailable"
}

// call делает один шаг. POST не ретраится: тело несёт id_transaction=saga_id,
// поэтому повторная доставка тем же ключом идемпотентна на приёмнике
// (shared/controller/idempotency.go), а неизвестный исход (таймаут)
// закрывается компенсацией упавшего шага по ?id_transaction=<saga_id>;
// не прошла — сага завершается failed + «incomplete rollback».
// (см. compensationPlanForFailure / rollbackOutcome).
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
			lastErr = &stepError{
				Message: fmt.Sprintf("service %s is unavailable", endpoint),
				Detail:  err.Error(),
				Kind:    "unavailable",
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = &stepError{
				Message: fmt.Sprintf("service %s returned an invalid response", endpoint),
				Detail:  readErr.Error(),
				Kind:    "rejected",
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			msg := strings.TrimSpace(string(data))
			if len(msg) > 4096 {
				msg = msg[:4096]
			}
			lastErr = &stepError{
				Message: fmt.Sprintf("service %s returned an error", endpoint),
				Detail:  fmt.Sprintf("%s %s: %d %s", method, endpoint, resp.StatusCode, msg),
				Kind:    "rejected",
			}
			if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 429 {
				return nil, lastErr
			}
			continue
		}
		var out any
		if len(data) > 0 {
			if err := json.Unmarshal(data, &out); err != nil {
				lastErr = &stepError{
					Message: fmt.Sprintf("service %s returned an invalid response", endpoint),
					Detail:  fmt.Sprintf("%s %s: invalid JSON: %v", method, endpoint, err),
					Kind:    "rejected",
				}
				continue
			}
		}
		return out, nil
	}
	return nil, lastErr
}
