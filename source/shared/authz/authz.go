package authz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	PrivilegeBan    int64 = 0
	PrivilegeView   int64 = 1
	PrivilegeEdit   int64 = 2
	PrivilegeAccept int64 = 3
	PrivilegeDelete int64 = 4
)

var (
	errMissingIdentity = errors.New("missing forwarded identity")
	errEmployeeDenied  = errors.New("employee has no access")
)

type Error struct {
	Status int
	Err    error
}

var errForbidden = &Error{Status: http.StatusForbidden, Err: errors.New("forbidden")}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

type Config struct {
	Enabled                  bool
	TableName                string
	SystemObjectID           int64
	EmployeeDirectoryURL     string
	RoleGroupLedgerURL       string
	RolePrivilegeLedgerURL   string
	SystemObjectDirectoryURL string
	CacheTTL                 time.Duration
	RequestTimeout           time.Duration
	AdminEmployeeIDs         map[int64]struct{}
}

type Middleware struct {
	cfg    Config
	client *http.Client
	cache  sync.Map

	objectMu sync.Mutex
	objectID int64
}

type cacheKey struct {
	employeeID     int64
	roleGroupID    int64
	systemObjectID int64
}

type cacheEntry struct {
	privileges map[int64]struct{}
	expiresAt  time.Time
}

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

type listResponse[T any] struct {
	Data []T `json:"data"`
}

var sourceReadTables = map[string]struct{}{
	"employee_directory":         {},
	"role_group_data_ledger":     {},
	"role_group_directory":       {},
	"role_privilege_data_ledger": {},
	"system_object_directory":    {},
}

func New(cfg Config) *Middleware {
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 3 * time.Second
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = 5 * time.Minute
	}
	return &Middleware{
		cfg:      cfg,
		client:   &http.Client{Timeout: cfg.RequestTimeout},
		objectID: cfg.SystemObjectID,
	}
}

func (m *Middleware) Wrap(next http.Handler) http.Handler {
	if m == nil || !m.cfg.Enabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || m.isSourceRead(r.Method) {
			next.ServeHTTP(w, r)
			return
		}

		employeeID, err := m.employeeID(r.Context(), r)
		if err != nil {
			m.writeError(w, err)
			return
		}
		if m.isAdmin(employeeID) {
			next.ServeHTTP(w, r)
			return
		}

		roleGroupID, err := m.roleGroupID(r)
		if err != nil {
			m.writeError(w, err)
			return
		}

		systemObjectID, err := m.systemObjectID(r.Context())
		if err != nil {
			m.writeError(w, &Error{Status: http.StatusServiceUnavailable, Err: err})
			return
		}

		privileges, err := m.privileges(r.Context(), employeeID, roleGroupID, systemObjectID)
		if err != nil {
			m.writeError(w, err)
			return
		}

		required, ok := requiredPrivilege(r.Method)
		if !ok || !allows(privileges, required) {
			m.writeError(w, errForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Middleware) isSourceRead(method string) bool {
	if method != http.MethodGet && method != http.MethodHead {
		return false
	}
	_, ok := sourceReadTables[m.cfg.TableName]
	return ok
}

func (m *Middleware) isAdmin(employeeID int64) bool {
	_, ok := m.cfg.AdminEmployeeIDs[employeeID]
	return ok
}

func (m *Middleware) employeeID(ctx context.Context, r *http.Request) (int64, error) {
	if raw := strings.TrimSpace(r.Header.Get("X-Forwarded-Employee-Id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
		}
		return id, nil
	}

	email := strings.TrimSpace(r.Header.Get("X-Forwarded-Email"))
	if email != "" {
		return m.lookupEmployeeByEmail(ctx, email)
	}
	if vkID := strings.TrimSpace(r.Header.Get("X-Forwarded-Vk-Id")); vkID != "" {
		return m.lookupEmployeeByVKID(ctx, vkID)
	}
	return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
}

func (m *Middleware) roleGroupID(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("X-Forwarded-Role-Group-Id"))
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, &Error{Status: http.StatusUnauthorized, Err: errMissingIdentity}
	}
	return id, nil
}

func (m *Middleware) lookupEmployeeByEmail(ctx context.Context, email string) (int64, error) {
	params := url.Values{}
	params.Set("e_mail__like", email)
	params.Set("status", "1")
	params.Set("limit", "100")

	entries, err := getList[employeeDirectoryEntry](ctx, m.client, m.endpoint(m.cfg.EmployeeDirectoryURL, "employee_directory"), params)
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

func (m *Middleware) lookupEmployeeByVKID(ctx context.Context, vkID string) (int64, error) {
	params := url.Values{}
	params.Set("vk_id", vkID)
	params.Set("status", "1")
	params.Set("limit", "2")

	entries, err := getList[employeeDirectoryEntry](ctx, m.client, m.endpoint(m.cfg.EmployeeDirectoryURL, "employee_directory"), params)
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

func (m *Middleware) systemObjectID(ctx context.Context) (int64, error) {
	m.objectMu.Lock()
	defer m.objectMu.Unlock()
	if m.objectID > 0 {
		return m.objectID, nil
	}

	params := url.Values{}
	params.Set("ref", m.cfg.TableName)
	params.Set("status", "1")
	params.Set("limit", "2")

	entries, err := getList[systemObjectEntry](ctx, m.client, m.endpoint(m.cfg.SystemObjectDirectoryURL, "system_object_directory"), params)
	if err != nil {
		return 0, fmt.Errorf("resolve system object %q: %w", m.cfg.TableName, err)
	}

	var matches []systemObjectEntry
	for _, entry := range entries {
		if entry.Ref == m.cfg.TableName && entry.Status == 1 {
			matches = append(matches, entry)
		}
	}
	if len(matches) != 1 || matches[0].ID <= 0 {
		return 0, fmt.Errorf("system object %q is not uniquely defined", m.cfg.TableName)
	}
	m.objectID = matches[0].ID
	return m.objectID, nil
}

func (m *Middleware) privileges(ctx context.Context, employeeID, roleGroupID, systemObjectID int64) (map[int64]struct{}, error) {
	key := cacheKey{employeeID: employeeID, roleGroupID: roleGroupID, systemObjectID: systemObjectID}
	if cached, ok := m.cache.Load(key); ok {
		entry := cached.(cacheEntry)
		if time.Now().Before(entry.expiresAt) {
			return entry.privileges, nil
		}
		m.cache.Delete(key)
	}

	role, err := m.employeeRole(ctx, employeeID, roleGroupID)
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	params.Set("id_role", strconv.FormatInt(role, 10))
	params.Set("id_system_object", strconv.FormatInt(systemObjectID, 10))
	params.Set("balance__gt", "0")
	params.Set("limit", "100")

	entries, err := getList[rolePrivilegeLedgerEntry](ctx, m.client, m.endpoint(m.cfg.RolePrivilegeLedgerURL, "role_privilege_data_ledger"), params)
	if err != nil {
		return nil, &Error{Status: http.StatusServiceUnavailable, Err: err}
	}

	privileges := make(map[int64]struct{}, len(entries))
	for _, entry := range entries {
		if entry.Balance > 0 {
			privileges[entry.IDPrivilege] = struct{}{}
		}
	}
	if len(privileges) == 0 || hasBan(privileges) {
		return nil, &Error{Status: http.StatusForbidden, Err: errForbidden}
	}

	m.cache.Store(key, cacheEntry{privileges: privileges, expiresAt: time.Now().Add(m.cfg.CacheTTL)})
	return privileges, nil
}

func (m *Middleware) employeeRole(ctx context.Context, employeeID, roleGroupID int64) (int64, error) {
	params := url.Values{}
	params.Set("id_employee", strconv.FormatInt(employeeID, 10))
	params.Set("balance__gt", "0")
	params.Set("sort", "id")
	params.Set("order", "desc")
	params.Set("limit", "1")
	if roleGroupID > 0 {
		params.Set("id_role_group", strconv.FormatInt(roleGroupID, 10))
	}

	entries, err := getList[roleGroupLedgerEntry](ctx, m.client, m.endpoint(m.cfg.RoleGroupLedgerURL, "role_group_data_ledger"), params)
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

func (m *Middleware) endpoint(baseURL, table string) string {
	return strings.TrimRight(baseURL, "/") + "/api/" + table
}

func (m *Middleware) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := "authorization failed"

	var authzErr *Error
	if errors.As(err, &authzErr) {
		status = authzErr.Status
		switch authzErr.Status {
		case http.StatusUnauthorized:
			message = "unauthorized"
		case http.StatusForbidden:
			message = "forbidden"
		case http.StatusServiceUnavailable:
			message = "authorization unavailable"
		}
	}
	if status == http.StatusServiceUnavailable {
		log.Printf("authz: %v", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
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

func allows(privileges map[int64]struct{}, required int64) bool {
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

func hasBan(privileges map[int64]struct{}) bool {
	_, ok := privileges[PrivilegeBan]
	return ok
}

func hasAny(privileges map[int64]struct{}, values ...int64) bool {
	for _, value := range values {
		if _, ok := privileges[value]; ok {
			return true
		}
	}
	return false
}

func getList[T any](ctx context.Context, client *http.Client, endpoint string, params url.Values) ([]T, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse URL %q: %w", endpoint, err)
	}
	q := u.Query()
	for key, values := range params {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "discom-shared-authz/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s returned HTTP %d: %s", endpoint, resp.StatusCode, truncate(string(body), 300))
	}

	var result listResponse[T]
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decode %s response: %w: %s", endpoint, err, truncate(string(body), 300))
	}
	return result.Data, nil
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
