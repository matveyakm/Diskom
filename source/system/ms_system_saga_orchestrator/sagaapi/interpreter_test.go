package sagaapi

import (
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
	}
	got := applyDefaults(map[string]any{"status": "", "id": float64(9)}, map[string]any{"id": float64(9)}, fields)
	if got["status"] != float64(1) || got["copy"] != float64(9) {
		t.Fatalf("defaults not applied: %#v", got)
	}
	if _, exists := got["dnumber"]; exists {
		t.Fatalf("readonly field must stay untouched: %#v", got)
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
