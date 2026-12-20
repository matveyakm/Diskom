package restController

import "testing"

func TestValidateBasisPair(t *testing.T) {
	tests := []struct {
		name     string
		id       int64
		endpoint string
		wantErr  bool
	}{
		{"root: both empty", 0, "", false},
		{"root: whitespace endpoint", 0, "   ", false},
		{"valid pair", 5, "appointment_document", false},
		{"valid pair with spaces", 5, "  appointment_document  ", false},
		{"broken: id only", 5, "", true},
		{"broken: id only, whitespace endpoint", 5, "  ", true},
		{"broken: endpoint only", 0, "appointment_document", true},
		{"broken: negative id", -1, "appointment_document", true},
	}
	for _, tt := range tests {
		err := validateBasisPair(tt.id, tt.endpoint)
		if (err != nil) != tt.wantErr {
			t.Fatalf("validateBasisPair(%d, %q) err = %v, wantErr %v", tt.id, tt.endpoint, err, tt.wantErr)
		}
	}
}
