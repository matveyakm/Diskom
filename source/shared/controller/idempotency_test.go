package restController

import "testing"

func TestIdempotencyColumn(t *testing.T) {
	t.Setenv(idempotencyEnvName, "")
	if col, err := idempotencyColumn(); err != nil || col != "" {
		t.Fatalf("unset env: got (%q, %v), want disabled", col, err)
	}

	t.Setenv(idempotencyEnvName, "  id_transaction  ")
	if col, err := idempotencyColumn(); err != nil || col != "id_transaction" {
		t.Fatalf("valid env: got (%q, %v)", col, err)
	}

	// Имя колонки — не хардкод: подходит любой валидный идентификатор.
	t.Setenv(idempotencyEnvName, "op_key")
	if col, err := idempotencyColumn(); err != nil || col != "op_key" {
		t.Fatalf("custom env: got (%q, %v)", col, err)
	}

	for _, bad := range []string{"1bad", "id; DROP TABLE x", "id transaction", "id-name"} {
		t.Setenv(idempotencyEnvName, bad)
		if _, err := idempotencyColumn(); err == nil {
			t.Fatalf("env %q accepted, want loud error", bad)
		}
	}
}

type idemRow struct {
	IdTransaction string `json:"id_transaction"`
	OpKey         string `json:"op_key"`
	Other         int    `json:"other"`
}

func TestIdempotencyKey(t *testing.T) {
	good := []struct {
		name string
		row  any
		col  string
		want string
	}{
		{"string key", idemRow{IdTransaction: "saga-1"}, "id_transaction", "saga-1"},
		{"trimmed key", idemRow{IdTransaction: "  saga-2  "}, "id_transaction", "saga-2"},
		{"pointer entity", &idemRow{IdTransaction: "saga-3"}, "id_transaction", "saga-3"},
		{"custom column", idemRow{OpKey: "op-7"}, "op_key", "op-7"},
	}
	for _, c := range good {
		got, ok := idempotencyKey(c.row, c.col)
		if !ok || got != c.want {
			t.Fatalf("%s: got (%q, %v), want (%q, true)", c.name, got, ok, c.want)
		}
	}

	bad := []struct {
		name string
		row  any
		col  string
	}{
		{"empty", idemRow{}, "id_transaction"},
		{"blank", idemRow{IdTransaction: "   "}, "id_transaction"},
		{"missing column", idemRow{Other: 1}, "id_transaction"},
		{"non-string in another column", idemRow{Other: 5}, "other"},
		{"not an entity", "plain string", "id_transaction"},
		{"unmarshalable", make(chan int), "id_transaction"},
	}
	for _, c := range bad {
		if got, ok := idempotencyKey(c.row, c.col); ok {
			t.Fatalf("%s: got (%q, true), want no key", c.name, got)
		}
	}
}
