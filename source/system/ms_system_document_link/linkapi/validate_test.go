package linkapi

import (
	"strings"
	"testing"

	"ms_system_document_link/model"
)

func TestValidateEndpoint(t *testing.T) {
	tests := []struct {
		in      string
		wantErr bool
	}{
		{"", true},
		{"a", false},
		{"A", false},
		{"appointment_document", false},
		{"a1_", false},
		{strings.Repeat("a", 64), false},
		{strings.Repeat("a", 65), true},
		{"1abc", true},
		{"a-b", true},
		{"a.b", true},
		{"a b", true},
		{"_abc", true},
	}
	for _, tt := range tests {
		if err := validateEndpoint(tt.in); (err != nil) != tt.wantErr {
			t.Fatalf("validateEndpoint(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
		}
	}
}

func TestParseID(t *testing.T) {
	tests := []struct {
		in     string
		want   int64
		wantOK bool
	}{
		{"1", 1, true},
		{" 42 ", 42, true},
		{"0", 0, false},
		{"-1", 0, false},
		{"", 0, false},
		{"abc", 0, false},
		{"1.5", 0, false},
	}
	for _, tt := range tests {
		got, ok := parseID(tt.in)
		if got != tt.want || ok != tt.wantOK {
			t.Fatalf("parseID(%q) = (%d, %v), want (%d, %v)", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestNormalizeLink(t *testing.T) {
	tests := []struct {
		name       string
		link       model.Link
		wantErr    string
		wantParent string
		wantChild  string
	}{
		{
			name:       "valid",
			link:       model.Link{ParentEndpoint: "a", ParentID: 1, ChildEndpoint: "b", ChildID: 2},
			wantParent: "a", wantChild: "b",
		},
		{
			name:       "trims spaces",
			link:       model.Link{ParentEndpoint: "  a  ", ParentID: 1, ChildEndpoint: "  b  ", ChildID: 2},
			wantParent: "a", wantChild: "b",
		},
		{
			name:    "zero parent id",
			link:    model.Link{ParentEndpoint: "a", ParentID: 0, ChildEndpoint: "b", ChildID: 2},
			wantErr: "must be positive",
		},
		{
			name:    "negative child id",
			link:    model.Link{ParentEndpoint: "a", ParentID: 1, ChildEndpoint: "b", ChildID: -3},
			wantErr: "must be positive",
		},
		{
			name:    "bad parent endpoint",
			link:    model.Link{ParentEndpoint: "1bad", ParentID: 1, ChildEndpoint: "b", ChildID: 2},
			wantErr: "parent_endpoint",
		},
		{
			name:    "bad child endpoint",
			link:    model.Link{ParentEndpoint: "a", ParentID: 1, ChildEndpoint: "b-c", ChildID: 2},
			wantErr: "child_endpoint",
		},
		{
			name:    "self parent",
			link:    model.Link{ParentEndpoint: "a", ParentID: 1, ChildEndpoint: "a", ChildID: 1},
			wantErr: "its own parent",
		},
	}
	for _, tt := range tests {
		link := tt.link
		err := normalizeLink(&link)
		if tt.wantErr == "" {
			if err != nil {
				t.Fatalf("normalizeLink(%s): unexpected error %v", tt.name, err)
			}
		} else {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("normalizeLink(%s): err = %v, want containing %q", tt.name, err, tt.wantErr)
			}
			continue
		}
		if link.ParentEndpoint != tt.wantParent || link.ChildEndpoint != tt.wantChild {
			t.Fatalf("normalizeLink(%s): endpoints = (%q, %q), want (%q, %q)",
				tt.name, link.ParentEndpoint, link.ChildEndpoint, tt.wantParent, tt.wantChild)
		}
	}
}
