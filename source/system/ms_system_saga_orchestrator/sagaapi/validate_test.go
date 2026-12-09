package sagaapi

import (
	"strings"
	"testing"
)

func validRequest() SagaRequest {
	return SagaRequest{
		Kind:             "onAcceptance",
		DocumentEndpoint: "create_organization_document",
		Steps: []Step{
			{Step: 1, Method: "get", EndPoint: "create_organization_document", Filter: "id"},
			{Step: 2, Method: "post", EndPoint: "organization_directory"},
		},
	}
}

func TestValidateSagaRequest(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*SagaRequest)
		wantErr string
	}{
		{"valid", func(*SagaRequest) {}, ""},
		{"empty kind", func(r *SagaRequest) { r.Kind = "" }, "invalid kind"},
		{"bad kind", func(r *SagaRequest) { r.Kind = "1bad" }, "invalid kind"},
		{"no steps", func(r *SagaRequest) { r.Steps = nil }, "no steps"},
		{"too many steps", func(r *SagaRequest) {
			r.Steps = make([]Step, maxSteps+1)
			for i := range r.Steps {
				r.Steps[i] = Step{Step: i + 1, Method: "get", EndPoint: "document"}
			}
		}, "too many steps"},
		{"bad method", func(r *SagaRequest) { r.Steps[0].Method = "patch" }, "invalid method"},
		{"bad endpoint", func(r *SagaRequest) { r.Steps[0].EndPoint = "1bad" }, "invalid end_point"},
		{"bad saga_id", func(r *SagaRequest) { r.SagaID = "bad id!" }, "invalid saga_id"},
		{"bad document_endpoint", func(r *SagaRequest) { r.DocumentEndpoint = "1bad" }, "invalid document_endpoint"},
		{"default method get", func(r *SagaRequest) { r.Steps[0].Method = "" }, ""},
		{"nested compensate", func(r *SagaRequest) {
			r.Steps[0].Compensate = &Step{Method: "delete", EndPoint: "document", Compensate: &Step{}}
		}, "nested compensate"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := validRequest()
			c.mutate(&req)
			err := validateSagaRequest(&req)
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("got %v, want containing %q", err, c.wantErr)
			}
		})
	}
}

func TestValidateSagaRequestNormalizesMethod(t *testing.T) {
	req := validRequest()
	req.Steps[0].Method = "POST"
	if err := validateSagaRequest(&req); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if req.Steps[0].Method != "post" {
		t.Fatalf("method not normalized: %q", req.Steps[0].Method)
	}
}
