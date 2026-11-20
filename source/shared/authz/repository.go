package authz

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

type employeeDirectoryEntry struct {
	ID     int64  `json:"id"`
	Email  string `json:"email"`
	Status int16  `json:"status"`
	VKID   string `json:"vk_id"`
}

type systemObjectEntry struct {
	ID     int64  `json:"id"`
	Ref    string `json:"ref"`
	Status int16  `json:"status"`
}

type roleGroupLedgerEntry struct {
	ID          int64 `json:"id"`
	IDRoleGroup int64 `json:"id_role_group"`
	IDRole      int64 `json:"id_role"`
	IDEmployee  int64 `json:"id_employee"`
	Balance     int64 `json:"balance"`
}

type rolePrivilegeLedgerEntry struct {
	IDPrivilege    int64 `json:"id_privilege"`
	IDSystemObject int64 `json:"id_system_object"`
	Balance        int64 `json:"balance"`
}

type accessRepository interface {
	EmployeeByEmail(ctx context.Context, email string) (int64, error)
	EmployeeByVKID(ctx context.Context, vkID string) (int64, error)
	SystemObjectID(ctx context.Context) (int64, error)
	EmployeeRole(ctx context.Context, employeeID, roleGroupID int64) (int64, error)
	Privileges(ctx context.Context, roleID, systemObjectID int64) (privilegeSet, error)
}

type httpAccessRepository struct {
	cfg    Config
	client *http.Client

	objectMu sync.Mutex
	objectID int64
}

func newHTTPAccessRepository(cfg Config) *httpAccessRepository {
	return &httpAccessRepository{
		cfg:      cfg,
		client:   &http.Client{Timeout: cfg.RequestTimeout},
		objectID: cfg.SystemObjectID,
	}
}

func (r *httpAccessRepository) EmployeeByEmail(ctx context.Context, email string) (int64, error) {
	params := url.Values{}
	params.Set("e_mail__like", email)
	params.Set("status", "1")
	params.Set("limit", "100")

	entries, err := getList[employeeDirectoryEntry](ctx, r.client, endpoint(r.cfg.EmployeeDirectoryURL, "employee_directory"), params)
	if err != nil {
		return 0, &Error{Status: http.StatusServiceUnavailable, Err: err}
	}

	var matches []employeeDirectoryEntry
	for _, entry := range entries {
		if strings.EqualFold(strings.TrimSpace(entry.Email), email) {
			matches = append(matches, entry)
		}
	}
	if len(matches) != 1 {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	entry := matches[0]
	if entry.ID <= 0 || entry.Status != 1 {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	return entry.ID, nil
}

func (r *httpAccessRepository) EmployeeByVKID(ctx context.Context, vkID string) (int64, error) {
	params := url.Values{}
	params.Set("vk_id", vkID)
	params.Set("status", "1")
	params.Set("limit", "2")

	entries, err := getList[employeeDirectoryEntry](ctx, r.client, endpoint(r.cfg.EmployeeDirectoryURL, "employee_directory"), params)
	if err != nil {
		return 0, &Error{Status: http.StatusServiceUnavailable, Err: err}
	}
	if len(entries) != 1 {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	entry := entries[0]
	if entry.ID <= 0 || entry.Status != 1 || strings.TrimSpace(entry.VKID) != vkID {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	return entry.ID, nil
}

func (r *httpAccessRepository) SystemObjectID(ctx context.Context) (int64, error) {
	r.objectMu.Lock()
	defer r.objectMu.Unlock()
	if r.objectID > 0 {
		return r.objectID, nil
	}

	params := url.Values{}
	params.Set("ref", r.cfg.TableName)
	params.Set("status", "1")
	params.Set("limit", "2")

	entries, err := getList[systemObjectEntry](ctx, r.client, endpoint(r.cfg.SystemObjectDirectoryURL, "system_object_directory"), params)
	if err != nil {
		return 0, fmt.Errorf("resolve system object %q: %w", r.cfg.TableName, err)
	}

	var matches []systemObjectEntry
	for _, entry := range entries {
		if entry.Ref == r.cfg.TableName && entry.Status == 1 {
			matches = append(matches, entry)
		}
	}
	if len(matches) != 1 || matches[0].ID <= 0 {
		return 0, fmt.Errorf("system object %q is not uniquely defined", r.cfg.TableName)
	}
	r.objectID = matches[0].ID
	return r.objectID, nil
}

func (r *httpAccessRepository) EmployeeRole(ctx context.Context, employeeID, roleGroupID int64) (int64, error) {
	params := url.Values{}
	params.Set("id_employee", strconv.FormatInt(employeeID, 10))
	params.Set("balance__gt", "0")
	params.Set("sort", "id")
	params.Set("order", "desc")
	params.Set("limit", "1")
	if roleGroupID > 0 {
		params.Set("id_role_group", strconv.FormatInt(roleGroupID, 10))
	}

	entries, err := getList[roleGroupLedgerEntry](ctx, r.client, endpoint(r.cfg.RoleGroupLedgerURL, "role_group_data_ledger"), params)
	if err != nil {
		return 0, &Error{Status: http.StatusServiceUnavailable, Err: err}
	}
	if len(entries) == 0 || entries[0].IDRole <= 0 {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	if roleGroupID > 0 && entries[0].IDRoleGroup != roleGroupID {
		return 0, &Error{Status: http.StatusForbidden, Err: errEmployeeDenied}
	}
	return entries[0].IDRole, nil
}

func (r *httpAccessRepository) Privileges(ctx context.Context, roleID, systemObjectID int64) (privilegeSet, error) {
	params := url.Values{}
	params.Set("id_role", strconv.FormatInt(roleID, 10))
	params.Set("id_system_object", strconv.FormatInt(systemObjectID, 10))
	params.Set("balance__gt", "0")
	params.Set("limit", "100")

	entries, err := getList[rolePrivilegeLedgerEntry](ctx, r.client, endpoint(r.cfg.RolePrivilegeLedgerURL, "role_privilege_data_ledger"), params)
	if err != nil {
		return nil, &Error{Status: http.StatusServiceUnavailable, Err: err}
	}

	privileges := make(privilegeSet, len(entries))
	for _, entry := range entries {
		if entry.Balance > 0 {
			privileges[entry.IDPrivilege] = struct{}{}
		}
	}
	return privileges, nil
}
