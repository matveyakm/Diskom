package authz

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type fakeAccessRepository struct {
	roleID         int64
	roleErr        error
	privileges     privilegeSet
	privilegeErr   error
	roleCalls      int
	privilegeCalls int
}

func (f *fakeAccessRepository) EmployeeByEmail(context.Context, string) (int64, error) {
	return 0, errors.New("unexpected call")
}

func (f *fakeAccessRepository) EmployeeByVKID(context.Context, string) (int64, error) {
	return 0, errors.New("unexpected call")
}

func (f *fakeAccessRepository) SystemObjectID(context.Context) (int64, error) {
	return 0, errors.New("unexpected call")
}

func (f *fakeAccessRepository) EmployeeRole(context.Context, int64, int64) (int64, error) {
	f.roleCalls++
	return f.roleID, f.roleErr
}

func (f *fakeAccessRepository) Privileges(context.Context, int64, int64) (privilegeSet, error) {
	f.privilegeCalls++
	return f.privileges, f.privilegeErr
}

func TestAuthorizerUsesCachedPrivileges(t *testing.T) {
	repo := &fakeAccessRepository{roleErr: errors.New("must not be called")}
	cache := newMemoryAccessCache()
	key := cacheKey{employeeID: 1, roleGroupID: 2, systemObjectID: 3}
	cache.Set(key, privilegeSet{PrivilegeView: {}}, time.Minute)

	authorizer := newAuthorizer(repo, cache, time.Minute)
	got, err := authorizer.privileges(context.Background(), 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !allows(got, PrivilegeView) {
		t.Fatal("cached view privilege was not returned")
	}
	if repo.roleCalls != 0 || repo.privilegeCalls != 0 {
		t.Fatalf("cache hit called repository: role=%d privileges=%d", repo.roleCalls, repo.privilegeCalls)
	}
}

func TestAuthorizerCachesLoadedPrivileges(t *testing.T) {
	repo := &fakeAccessRepository{roleID: 7, privileges: privilegeSet{PrivilegeEdit: {}}}
	authorizer := newAuthorizer(repo, newMemoryAccessCache(), time.Minute)

	for i := 0; i < 2; i++ {
		got, err := authorizer.privileges(context.Background(), 1, 2, 3)
		if err != nil {
			t.Fatal(err)
		}
		if !allows(got, PrivilegeEdit) {
			t.Fatal("edit privilege was not returned")
		}
	}
	if repo.roleCalls != 1 || repo.privilegeCalls != 1 {
		t.Fatalf("repository calls: role=%d privileges=%d, want 1/1", repo.roleCalls, repo.privilegeCalls)
	}
}

func TestAuthorizerDeniesEmptyOrBannedPrivileges(t *testing.T) {
	tests := []struct {
		name       string
		privileges privilegeSet
	}{
		{"empty", privilegeSet{}},
		{"banned", privilegeSet{PrivilegeView: {}, PrivilegeBan: {}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &fakeAccessRepository{roleID: 7, privileges: test.privileges}
			authorizer := newAuthorizer(repo, newMemoryAccessCache(), time.Minute)
			_, err := authorizer.privileges(context.Background(), 1, 2, 3)
			var authzErr *Error
			if !errors.As(err, &authzErr) || authzErr.Status != http.StatusForbidden {
				t.Fatalf("got %v, want 403 authorization error", err)
			}
		})
	}
}
