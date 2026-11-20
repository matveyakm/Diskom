package authz

import (
	"net/http"
	"testing"
)

func TestRequiredPrivilege(t *testing.T) {
	tests := []struct {
		method string
		want   int64
		ok     bool
	}{
		{http.MethodGet, PrivilegeView, true},
		{http.MethodHead, PrivilegeView, true},
		{http.MethodPost, PrivilegeEdit, true},
		{http.MethodPut, PrivilegeEdit, true},
		{http.MethodPatch, PrivilegeEdit, true},
		{http.MethodDelete, PrivilegeDelete, true},
		{http.MethodOptions, 0, false},
	}
	for _, test := range tests {
		got, ok := requiredPrivilege(test.method)
		if got != test.want || ok != test.ok {
			t.Fatalf("%s: got (%d,%v), want (%d,%v)", test.method, got, ok, test.want, test.ok)
		}
	}
}

func TestAllows(t *testing.T) {
	tests := []struct {
		name       string
		privileges privilegeSet
		required   int64
		want       bool
	}{
		{"view", privilegeSet{PrivilegeView: {}}, PrivilegeView, true},
		{"edit allows view", privilegeSet{PrivilegeEdit: {}}, PrivilegeView, true},
		{"accept allows edit", privilegeSet{PrivilegeAccept: {}}, PrivilegeEdit, true},
		{"view denies edit", privilegeSet{PrivilegeView: {}}, PrivilegeEdit, false},
		{"delete", privilegeSet{PrivilegeDelete: {}}, PrivilegeDelete, true},
		{"ban wins", privilegeSet{PrivilegeView: {}, PrivilegeBan: {}}, PrivilegeView, false},
		{"empty", privilegeSet{}, PrivilegeView, false},
	}
	for _, test := range tests {
		if got := allows(test.privileges, test.required); got != test.want {
			t.Fatalf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

func TestSourceReadAndAdminPolicy(t *testing.T) {
	if !isSourceRead("employee_directory", http.MethodGet) {
		t.Fatal("employee_directory GET must be a source read")
	}
	if !isSourceRead("role_group_directory", http.MethodHead) {
		t.Fatal("role_group_directory HEAD must be a source read")
	}
	if isSourceRead("employee_directory", http.MethodPost) {
		t.Fatal("employee_directory POST must not be a source read")
	}
	if isSourceRead("roles_directory", http.MethodGet) {
		t.Fatal("roles_directory must not be a source read")
	}
	if !isAdmin(map[int64]struct{}{1: {}}, 1) {
		t.Fatal("employee 1 must be admin")
	}
	if isAdmin(map[int64]struct{}{1: {}}, 2) {
		t.Fatal("employee 2 must not be admin")
	}
}
