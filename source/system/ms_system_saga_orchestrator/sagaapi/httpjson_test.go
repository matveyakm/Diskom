package sagaapi

import (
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

func TestStepCallerDefaultsTemplate(t *testing.T) {
	c := newStepCaller(nil)
	if !strings.Contains(c.template, "{ref}") {
		t.Fatalf("default template lost: %q", c.template)
	}
}
