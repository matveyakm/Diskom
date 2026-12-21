package sagaapi

import (
	"testing"
	"time"
)

func TestSagaRetention(t *testing.T) {
	t.Setenv(sagaRetentionEnv, "")
	d, err := sagaRetention()
	if err != nil || d != time.Hour {
		t.Fatalf("unset: got (%v, %v), want 1 hour", d, err)
	}

	t.Setenv(sagaRetentionEnv, " 7 ")
	d, err = sagaRetention()
	if err != nil || d != 7*time.Hour {
		t.Fatalf("hours env: got (%v, %v), want 7 hours", d, err)
	}

	for _, bad := range []string{"0", "-3", "abc", "1.5", "30h"} {
		t.Setenv(sagaRetentionEnv, bad)
		if _, err := sagaRetention(); err == nil {
			t.Fatalf("env %q accepted, want loud error", bad)
		}
	}
}
