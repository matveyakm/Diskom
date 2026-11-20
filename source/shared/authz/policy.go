package authz

import "net/http"

const (
	PrivilegeBan    int64 = 0
	PrivilegeView   int64 = 1
	PrivilegeEdit   int64 = 2
	PrivilegeAccept int64 = 3
	PrivilegeDelete int64 = 4
)

type privilegeSet map[int64]struct{}

var sourceReadTables = map[string]struct{}{
	"employee_directory":         {},
	"role_group_data_ledger":     {},
	"role_group_directory":       {},
	"role_privilege_data_ledger": {},
	"system_object_directory":    {},
}

func isSourceRead(table, method string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	_, ok := sourceReadTables[table]
	return ok
}

func isAdmin(admins map[int64]struct{}, employeeID int64) bool {
	_, ok := admins[employeeID]
	return ok
}

func requiredPrivilege(method string) (int64, bool) {
	switch method {
	case http.MethodGet, http.MethodHead:
		return PrivilegeView, true
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return PrivilegeEdit, true
	case http.MethodDelete:
		return PrivilegeDelete, true
	default:
		return 0, false
	}
}

func allows(privileges privilegeSet, required int64) bool {
	if hasBan(privileges) {
		return false
	}
	switch required {
	case PrivilegeView:
		return hasAny(privileges, PrivilegeView, PrivilegeEdit, PrivilegeAccept, PrivilegeDelete)
	case PrivilegeEdit:
		return hasAny(privileges, PrivilegeEdit, PrivilegeAccept)
	case PrivilegeDelete:
		return hasAny(privileges, PrivilegeDelete)
	default:
		return false
	}
}

func hasBan(privileges privilegeSet) bool {
	_, ok := privileges[PrivilegeBan]
	return ok
}

func hasAny(privileges privilegeSet, values ...int64) bool {
	for _, value := range values {
		if _, ok := privileges[value]; ok {
			return true
		}
	}
	return false
}
