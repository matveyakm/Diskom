package sagaapi

import (
	"errors"
	"reflect"
	"testing"
)

func TestResolveValue(t *testing.T) {
	ctx := map[string]any{"id": float64(7), "name": "Иван", "empty": nil}
	cases := []struct {
		name string
		src  any
		want any
	}{
		{"literal when key missing", "id_transaction", "id_transaction"},
		{"existing key", "id", float64(7)},
		{"existing nil", "empty", nil},
		{"non-string literal", float64(2), float64(2)},
		{"CONCAT", map[string]any{"CONCAT": []any{"№", "id", "-", "name"}}, "№7-Иван"},
		{"object without CONCAT", map[string]any{"a": 1}, map[string]any{"a": 1}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := resolveValue(c.src, ctx); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestCheckConditions(t *testing.T) {
	ctx := map[string]any{"status": float64(1), "id": float64(42)}
	cases := []struct {
		name string
		cond []map[string]any
		want bool
	}{
		{"empty", nil, true},
		{"match", []map[string]any{{"status": float64(1)}}, true},
		{"string vs number loose eq", []map[string]any{{"status": "1"}}, true},
		{"mismatch", []map[string]any{{"status": float64(2)}}, false},
		{"missing key", []map[string]any{{"absent": float64(1)}}, false},
		{"every", []map[string]any{{"status": float64(1)}, {"id": float64(42)}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := checkConditions(c.cond, ctx); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestBuildBody(t *testing.T) {
	ctx := map[string]any{"id": float64(7), "note": "текст"}
	cases := []struct {
		name string
		step Step
		want map[string]any
	}{
		{"map object", Step{Map: map[string]any{"description": "note", "status": float64(1)}},
			map[string]any{"description": "текст", "status": float64(1)}},
		{"map array", Step{Map: []any{map[string]any{"description": "note"}}},
			map[string]any{"description": "текст"}},
		{"fields literals", Step{Fields: []any{map[string]any{"status": float64(2)}}},
			map[string]any{"id": float64(7), "note": "текст", "status": float64(2)}},
		// Канон Go (отличие от старого TS, бравшего первый ключ объекта):
		// многоключевые объекты применяют ВСЕ ключи; в живых конфигах таких нет.
		{"map array multi-key", Step{Map: []any{map[string]any{"a": float64(1), "b": float64(2)}}},
			map[string]any{"a": float64(1), "b": float64(2)}},
		{"fields object multi-key", Step{Fields: map[string]any{"x": float64(1), "y": float64(2)}},
			map[string]any{"id": float64(7), "note": "текст", "x": float64(1), "y": float64(2)}},
		{"fields array multi-key", Step{Fields: []any{map[string]any{"x": float64(1), "y": float64(2)}}},
			map[string]any{"id": float64(7), "note": "текст", "x": float64(1), "y": float64(2)}},
		{"no map uses context", Step{}, map[string]any{"id": float64(7), "note": "текст"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildBody(c.step, ctx); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %#v, want %#v", got, c.want)
			}
		})
	}
}

func TestApplyDefaults(t *testing.T) {
	fields := []FormField{
		{Field: "status", Default: float64(1)},
		{Field: "copy", Default: "id"},
		{Field: "dnumber", Default: "now()", Readonly: true},
		{Field: "null_def", Default: nil},
	}
	got := applyDefaults(map[string]any{"status": "", "id": float64(9), "null_def": ""},
		map[string]any{"id": float64(9)}, fields)
	if got["status"] != float64(1) || got["copy"] != float64(9) {
		t.Fatalf("defaults not applied: %#v", got)
	}
	if _, exists := got["dnumber"]; exists {
		t.Fatalf("readonly field must stay untouched: %#v", got)
	}
	// Отличие от старого TS: default:null игнорируется (в конфигах не встречается).
	if got["null_def"] != "" {
		t.Fatalf("nil default must not overwrite: %#v", got)
	}
}

func TestBuildCompensationPlan(t *testing.T) {
	cases := []struct {
		failedAt int
		want     []int
	}{
		{0, []int{}},
		{3, []int{2, 1, 0}},
		{5, []int{4, 3, 2, 1, 0}},
	}
	for _, c := range cases {
		if got := buildCompensationPlan(c.failedAt); !reflect.DeepEqual(got, c.want) {
			t.Fatalf("failedAt=%d: got %v, want %v", c.failedAt, got, c.want)
		}
	}
}

func TestCompensationPlanForFailure(t *testing.T) {
	post := Step{
		Step: 3, Method: "post", EndPoint: "organization_directory",
		Compensate: &Step{Method: "delete", EndPoint: "organization_directory", Filter: "id"},
	}
	get := Step{Step: 3, Method: "get", EndPoint: "organization_directory"}
	put := Step{
		Step: 3, Method: "put", EndPoint: "create_organization_document",
		Compensate: &Step{Method: "put", EndPoint: "create_organization_document", Filter: "id"},
	}
	del := Step{
		Step: 3, Method: "delete", EndPoint: "organization_data_ledger",
		Compensate: &Step{Method: "post", EndPoint: "organization_data_ledger"},
	}
	cases := []struct {
		name       string
		failedAt   int
		step       Step
		err        error
		want       []int
		incomplete bool
	}{
		{"rejected post", 2, post, &stepError{Kind: "rejected"}, []int{1, 0}, false},
		{"unavailable post with compensate", 2, post, &stepError{Kind: "unavailable"}, []int{2, 1, 0}, true},
		{"unavailable get has no side effect", 2, get, &stepError{Kind: "unavailable"}, []int{1, 0}, false},
		{"unavailable put with compensate", 2, put, &stepError{Kind: "unavailable"}, []int{2, 1, 0}, true},
		{"unavailable delete with compensate", 2, del, &stepError{Kind: "unavailable"}, []int{2, 1, 0}, true},
		{"plain network error", 2, post, errors.New("boom"), []int{2, 1, 0}, true},
		{"first step is the failed one", 0, post, &stepError{Kind: "unavailable"}, []int{0}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, incomplete := compensationPlanForFailure(c.failedAt, c.step, c.err)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
			if incomplete != c.incomplete {
				t.Fatalf("incomplete=%v, want %v", incomplete, c.incomplete)
			}
		})
	}
}

func TestShapeBody(t *testing.T) {
	const sagaID = "saga-abc"

	body := map[string]any{"name": "x"}
	shapeBody(body, Step{Method: "post"}, sagaID)
	if body["id_transaction"] != sagaID {
		t.Fatalf("post without key: got %#v, want saga id", body["id_transaction"])
	}

	body = map[string]any{"id_transaction": "   ", "name": "x"}
	shapeBody(body, Step{Method: "post", Map: map[string]any{"name": "name"}}, sagaID)
	if body["id_transaction"] != sagaID {
		t.Fatalf("post with blank key: got %#v, want saga id", body["id_transaction"])
	}

	// Ключ из map/ctx (например, старый id из GET-FK) перекрывается ключом
	// текущей саги — иначе компенсация по saga_id не найдёт созданную строку.
	body = map[string]any{"id_transaction": "old-saga"}
	shapeBody(body, Step{Method: "post", Map: []any{map[string]any{"id_transaction": "id_transaction"}}}, sagaID)
	if body["id_transaction"] != sagaID {
		t.Fatalf("post must always carry current saga id, got %#v", body["id_transaction"])
	}

	body = map[string]any{"id": float64(1), "status": float64(2), "id_transaction": sagaID}
	shapeBody(body, Step{Method: "put"}, sagaID)
	if _, exists := body["id_transaction"]; exists {
		t.Fatalf("put full-context must not overwrite key: %#v", body)
	}
	if body["id"] != float64(1) || body["status"] != float64(2) {
		t.Fatalf("put body fields must stay untouched: %#v", body)
	}

	body = map[string]any{"id_transaction": sagaID}
	shapeBody(body, Step{Method: "put", Map: []any{map[string]any{"id_transaction": "id_transaction"}}}, sagaID)
	if body["id_transaction"] != sagaID {
		t.Fatalf("put with explicit map must keep mapped key: %#v", body)
	}

	body = map[string]any{"id_transaction": "row-key"}
	shapeBody(body, Step{Method: "get"}, sagaID)
	if body["id_transaction"] != "row-key" {
		t.Fatalf("get must be untouched: %#v", body)
	}
}

func TestRollbackOutcome(t *testing.T) {
	cases := []struct {
		name       string
		complete   bool
		incomplete bool
		resolved   bool
		wantStatus string
		wantMsg    string
	}{
		{"all compensated", true, false, true, statusCompensated, "boom"},
		{"compensation failed", false, false, true, statusFailed, "incomplete rollback: boom"},
		{"unknown post unresolved", true, true, false, statusFailed, "incomplete rollback: boom"},
		{"unknown post resolved by key", true, true, true, statusCompensated, "boom"},
		{"resolved but other compensation failed", false, true, true, statusFailed, "incomplete rollback: boom"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, msg := rollbackOutcome(c.complete, c.incomplete, c.resolved, "boom")
			if status != c.wantStatus || msg != c.wantMsg {
				t.Fatalf("got (%q, %q), want (%q, %q)", status, msg, c.wantStatus, c.wantMsg)
			}
		})
	}
}

func TestBuildQueryAndFilter(t *testing.T) {
	ctx := map[string]any{"id": float64(7), "id_employee": float64(0), "status": float64(1)}
	cases := []struct {
		name       string
		step       Step
		wantSkip   bool
		wantParams map[string]string
	}{
		{"string filter", Step{Method: "get", Filter: "id"}, false, map[string]string{"id": "7"}},
		{"empty string filter is noop", Step{Method: "get", Filter: "absent"}, true, map[string]string{}},
		{"object filter with zero FK", Step{Method: "delete", Filter: map[string]any{"id": "id_employee"}}, true, map[string]string{}},
		{"query literals", Step{Method: "get", Query: map[string]any{"status": float64(2)}}, false, map[string]string{"status": "2"}},
		{"delete map to query", Step{Method: "delete", Map: []any{map[string]any{"id_document": "id"}}}, false, map[string]string{"id_document": "7"}},
		{"delete multi-key map uses all keys", Step{Method: "delete", Map: []any{map[string]any{"id_document": "id", "status": float64(1)}}}, false, map[string]string{"id_document": "7", "status": "1"}},
		{"post never skips", Step{Method: "post", Filter: "absent"}, false, map[string]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			params, _, skip := buildQueryAndFilter(c.step, ctx)
			if skip != c.wantSkip {
				t.Fatalf("skip=%v, want %v", skip, c.wantSkip)
			}
			got := map[string]string{}
			for k, v := range params {
				got[k] = v[0]
			}
			if !reflect.DeepEqual(got, c.wantParams) {
				t.Fatalf("got %#v, want %#v", got, c.wantParams)
			}
		})
	}
}

func TestFirstRecordOf(t *testing.T) {
	cases := []struct {
		name string
		resp any
		want map[string]any
	}{
		{"single", map[string]any{"id": float64(1)}, map[string]any{"id": float64(1)}},
		{"envelope", map[string]any{"data": []any{map[string]any{"id": float64(2)}}}, map[string]any{"id": float64(2)}},
		{"empty envelope", map[string]any{"data": []any{}}, nil},
		{"array", []any{map[string]any{"id": float64(3)}}, map[string]any{"id": float64(3)}},
		{"nil", nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := firstRecordOf(c.resp); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %#v, want %#v", got, c.want)
			}
		})
	}
}
