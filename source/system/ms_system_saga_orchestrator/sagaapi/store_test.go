package sagaapi

import "testing"

func TestPickFailedStep(t *testing.T) {
	cases := []struct {
		name  string
		steps []stepRow
		want  string
	}{
		{"empty", nil, ""},
		{"no failures", []stepRow{{EndPoint: "a", Status: stepDone}, {EndPoint: "b", Status: stepPending}}, ""},
		{"failed step", []stepRow{{EndPoint: "a", Status: stepDone}, {EndPoint: "b", Status: stepFailed}}, "b"},
		{"failed wins over compensation", []stepRow{
			{EndPoint: "a", Status: stepCompensationFailed}, {EndPoint: "b", Status: stepFailed},
		}, "b"},
		{"compensation fallback", []stepRow{{EndPoint: "a", Status: stepCompensationFailed}}, "a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pickFailedStep(c.steps); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestDecodeSagaContext(t *testing.T) {
	if m := decodeSagaContext(`{"id": 7, "name": "x"}`); m["id"] != float64(7) || m["name"] != "x" {
		t.Fatalf("decoded: %#v", m)
	}
	for _, raw := range []string{"", "  ", "{}", "null", "not-json"} {
		if m := decodeSagaContext(raw); m != nil {
			t.Fatalf("%q: want nil, got %#v", raw, m)
		}
	}
}
