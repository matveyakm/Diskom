package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type roleGroupLedgerResponse struct {
	Data []roleGroupLedgerEntry `json:"data"`
}

type roleGroupLedgerEntry struct {
	ID          int64 `json:"id"`
	IDRoleGroup int64 `json:"id_role_group"`
	IDRole      int64 `json:"id_role"`
	IDEmployee  int64 `json:"id_employee"`
	Balance     int64 `json:"balance"`
}

type roleGroupDirectoryResponse struct {
	Data []roleGroupDirectoryEntry `json:"data"`
}

type roleGroupDirectoryEntry struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status int16  `json:"status"`
}

type employeeRoleGroup struct {
	ID     int64
	RoleID int64
	Name   string
}

type roleSelectionData struct {
	Mode       string
	Action     string
	Title      string
	Subtitle   string
	UserName   string
	Roles      []employeeRoleGroup
	SelectedID int64
	Redirect   string
	Error      string
}

var roleSelectionTemplate = template.Must(template.New("role-selection").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8;--danger:#c62828}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff;--danger:#ff6b6b}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
.error{margin:0 0 16px;padding:10px 12px;border-radius:10px;background:color-mix(in srgb,var(--danger) 12%,transparent);color:var(--danger);font-size:14px}
.role{display:flex;gap:12px;align-items:flex-start;padding:14px;border:1px solid var(--line);border-radius:12px;margin-bottom:10px;cursor:pointer}
.role:has(input:checked){border-color:var(--accent);box-shadow:0 0 0 2px color-mix(in srgb,var(--accent) 22%,transparent)}
.role input{margin-top:3px;accent-color:var(--accent)}
.role strong{display:block;font-size:14px;overflow-wrap:anywhere}
button{width:100%;margin-top:12px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.back{display:block;margin-top:16px;text-align:center;color:var(--muted);font-size:13px;text-decoration:none}
.back:hover{color:var(--text)}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>{{.Title}}</h1>
<p>{{.Subtitle}}</p>
{{if .Error}}<div class="error">{{.Error}}</div>{{end}}
<form method="post" action="{{.Action}}">
<input type="hidden" name="rd" value="{{.Redirect}}">
{{range .Roles}}
<label class="role">
<input type="radio" name="role_group" value="{{.ID}}" required {{if eq .ID $.SelectedID}}checked{{end}}>
<span><strong>{{.Name}}</strong></span>
</label>
{{end}}
<button type="submit">Продолжить</button>
</form>
{{if eq .Mode "switch"}}<a class="back" href="{{.Redirect}}">Вернуться назад</a>{{end}}
</main>
</body>
</html>
`))

func (a *App) employeeRoleGroups(ctx context.Context, employeeID int64) ([]employeeRoleGroup, error) {
	if employeeID <= 0 {
		return nil, nil
	}
	if strings.TrimSpace(a.cfg.RoleGroupLedgerURL) == "" {
		return nil, nil
	}

	params := url.Values{}
	params.Set("id_employee", strconv.FormatInt(employeeID, 10))
	params.Set("balance__gt", "0")
	params.Set("sort", "id")
	params.Set("order", "desc")
	params.Set("limit", "200")

	endpoint := strings.TrimRight(a.cfg.RoleGroupLedgerURL, "/") + "/api/role_group_data_ledger"
	var result roleGroupLedgerResponse
	if err := a.queryJSON(ctx, endpoint, params, &result); err != nil {
		return nil, err
	}

	seen := make(map[int64]struct{}, len(result.Data))
	groups := make([]employeeRoleGroup, 0, len(result.Data))
	for _, entry := range result.Data {
		if entry.Balance <= 0 || entry.IDRoleGroup <= 0 || entry.IDRole <= 0 {
			continue
		}
		if _, ok := seen[entry.IDRoleGroup]; ok {
			continue
		}
		seen[entry.IDRoleGroup] = struct{}{}
		groups = append(groups, employeeRoleGroup{ID: entry.IDRoleGroup, RoleID: entry.IDRole})
	}
	if len(groups) == 0 {
		return groups, nil
	}

	names, err := a.roleGroupNames(ctx, groups)
	if err != nil {
		log.Printf("role_group_directory lookup failed: %v", err)
	}
	for i := range groups {
		groups[i].Name = strings.TrimSpace(names[groups[i].ID])
		if groups[i].Name == "" {
			groups[i].Name = fmt.Sprintf("Ролевая группа #%d", groups[i].ID)
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Name == groups[j].Name {
			return groups[i].ID < groups[j].ID
		}
		return groups[i].Name < groups[j].Name
	})
	return groups, nil
}

func (a *App) roleGroupNames(ctx context.Context, groups []employeeRoleGroup) (map[int64]string, error) {
	names := make(map[int64]string, len(groups))
	if strings.TrimSpace(a.cfg.RoleGroupDirectoryURL) == "" || len(groups) == 0 {
		return names, nil
	}

	ids := make([]string, 0, len(groups))
	for _, group := range groups {
		ids = append(ids, strconv.FormatInt(group.ID, 10))
	}
	params := url.Values{}
	params.Set("ids", strings.Join(ids, ","))
	params.Set("status", "1")
	params.Set("limit", "200")

	endpoint := strings.TrimRight(a.cfg.RoleGroupDirectoryURL, "/") + "/api/role_group_directory"
	var result roleGroupDirectoryResponse
	if err := a.queryJSON(ctx, endpoint, params, &result); err != nil {
		return names, err
	}
	for _, entry := range result.Data {
		if entry.Status != 1 || entry.ID <= 0 {
			continue
		}
		if name := strings.TrimSpace(entry.Name); name != "" {
			names[entry.ID] = name
		}
	}
	return names, nil
}

func (a *App) queryJSON(ctx context.Context, endpoint string, params url.Values, result any) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("parse URL %q: %w", endpoint, err)
	}
	q := u.Query()
	for key, values := range params {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	u.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "discom-forward-auth/1.0")

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d: %s", endpoint, resp.StatusCode, truncateString(string(body), 300))
	}
	if err := json.Unmarshal(body, result); err != nil {
		return fmt.Errorf("decode %s response: %w: %s", endpoint, err, truncateString(string(body), 300))
	}
	return nil
}

func (a *App) completeLogin(w http.ResponseWriter, r *http.Request, user User, redirect string) {
	redirect = sanitizeRedirect(redirect)

	if user.EmployeeID <= 0 {
		if a.cfg.Provider == "mock" {
			a.finishLogin(w, r, user, redirect)
			return
		}
		a.renderError(w, http.StatusForbidden, "Сотрудник не привязан к учётной записи. Обратитесь к администратору.")
		return
	}

	if strings.TrimSpace(a.cfg.RoleGroupLedgerURL) == "" {
		a.finishLogin(w, r, user, redirect)
		return
	}

	groups, err := a.employeeRoleGroups(r.Context(), user.EmployeeID)
	if err != nil {
		log.Printf("role lookup failed for employee %d: %v", user.EmployeeID, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить ролевые группы. Попробуйте позже.")
		return
	}
	switch len(groups) {
	case 0:
		log.Printf("employee %d has no active role group", user.EmployeeID)
		a.renderError(w, http.StatusForbidden, "У вас нет активной ролевой группы. Обратитесь к администратору.")
		return
	case 1:
		user.RoleGroupID = groups[0].ID
		user.RoleID = groups[0].RoleID
		user.RoleGroupName = groups[0].Name
		a.finishLogin(w, r, user, redirect)
		return
	default:
		pending := rolePending{
			User:      user,
			Redirect:  redirect,
			ExpiresAt: time.Now().Add(a.cfg.StateTTL).Unix(),
		}
		if err := a.setRolePending(w, pending); err != nil {
			log.Printf("set role pending cookie failed: %v", err)
			a.renderError(w, http.StatusInternalServerError, "Не удалось сохранить выбор роли.")
			return
		}
		http.Redirect(w, r, "/auth/select-role", http.StatusFound)
	}
}

func (a *App) finishLogin(w http.ResponseWriter, r *http.Request, user User, redirect string) {
	if err := a.setSession(w, user); err != nil {
		log.Printf("set session failed: %v", err)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию.")
		return
	}
	http.Redirect(w, r, sanitizeRedirect(redirect), http.StatusFound)
}

func (a *App) selectRole(w http.ResponseWriter, r *http.Request) {
	pending, ok := a.currentRolePending(r)
	if !ok {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}

	groups, err := a.employeeRoleGroups(r.Context(), pending.User.EmployeeID)
	if err != nil {
		log.Printf("role lookup failed for employee %d: %v", pending.User.EmployeeID, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить ролевые группы. Попробуйте позже.")
		return
	}
	if len(groups) == 0 {
		a.clearRolePending(w)
		a.renderError(w, http.StatusForbidden, "У вас нет активной ролевой группы. Обратитесь к администратору.")
		return
	}
	if len(groups) == 1 {
		a.applyRoleGroup(w, r, pending.User, groups[0], pending.Redirect)
		return
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			a.renderRoleSelection(w, http.StatusBadRequest, roleSelectionData{
				Mode: "select", Action: "/auth/select-role", Title: "Выбор роли",
				Subtitle: "Выберите ролевую группу, под которой хотите работать.",
				UserName: pending.User.Name, Roles: groups, Redirect: pending.Redirect,
				Error: "Некорректная форма выбора роли.",
			})
			return
		}
		id, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("role_group")), 10, 64)
		group, ok := findRoleGroup(groups, id)
		if !ok {
			a.renderRoleSelection(w, http.StatusBadRequest, roleSelectionData{
				Mode: "select", Action: "/auth/select-role", Title: "Выбор роли",
				Subtitle: "Выберите ролевую группу, под которой хотите работать.",
				UserName: pending.User.Name, Roles: groups, Redirect: pending.Redirect,
				Error: "Выберите доступную ролевую группу.",
			})
			return
		}
		a.applyRoleGroup(w, r, pending.User, group, pending.Redirect)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, POST")
		a.renderError(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}

	a.renderRoleSelection(w, http.StatusOK, roleSelectionData{
		Mode: "select", Action: "/auth/select-role", Title: "Выбор роли",
		Subtitle: "Выберите ролевую группу, под которой хотите работать.",
		UserName: pending.User.Name, Roles: groups, Redirect: pending.Redirect,
	})
}

func (a *App) switchRole(w http.ResponseWriter, r *http.Request) {
	s, ok := a.currentSession(r)
	if !ok {
		redirect := sanitizeRedirect(r.URL.Query().Get("rd"))
		http.Redirect(w, r, "/auth/login?rd="+url.QueryEscape(redirect), http.StatusFound)
		return
	}

	redirect := sanitizeRedirect(r.URL.Query().Get("rd"))
	if redirect == "/" {
		redirect = "/profile"
	}
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		redirect = sanitizeRedirect(r.FormValue("rd"))
		if redirect == "/" {
			redirect = "/profile"
		}
	}

	groups, err := a.employeeRoleGroups(r.Context(), s.User.EmployeeID)
	if err != nil {
		log.Printf("role lookup failed for employee %d: %v", s.User.EmployeeID, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить ролевые группы. Попробуйте позже.")
		return
	}
	if len(groups) == 0 {
		a.clearSession(w)
		a.renderError(w, http.StatusForbidden, "У вас нет активной ролевой группы. Обратитесь к администратору.")
		return
	}
	if len(groups) == 1 {
		a.applyRoleGroup(w, r, s.User, groups[0], redirect)
		return
	}

	if r.Method == http.MethodPost {
		if err := r.ParseForm(); err != nil {
			a.renderRoleSelection(w, http.StatusBadRequest, roleSelectionData{
				Mode: "switch", Action: "/auth/switch-role", Title: "Смена роли",
				Subtitle: "Выберите ролевую группу, под которой хотите работать.",
				UserName: s.User.Name, Roles: groups, SelectedID: s.User.RoleGroupID, Redirect: redirect,
				Error: "Некорректная форма выбора роли.",
			})
			return
		}
		id, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("role_group")), 10, 64)
		group, ok := findRoleGroup(groups, id)
		if !ok {
			a.renderRoleSelection(w, http.StatusBadRequest, roleSelectionData{
				Mode: "switch", Action: "/auth/switch-role", Title: "Смена роли",
				Subtitle: "Выберите ролевую группу, под которой хотите работать.",
				UserName: s.User.Name, Roles: groups, SelectedID: s.User.RoleGroupID, Redirect: redirect,
				Error: "Выберите доступную ролевую группу.",
			})
			return
		}
		a.applyRoleGroup(w, r, s.User, group, redirect)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, POST")
		a.renderError(w, http.StatusMethodNotAllowed, "Метод не поддерживается.")
		return
	}

	a.renderRoleSelection(w, http.StatusOK, roleSelectionData{
		Mode: "switch", Action: "/auth/switch-role", Title: "Смена роли",
		Subtitle: "Выберите ролевую группу, под которой хотите работать.",
		UserName: s.User.Name, Roles: groups, SelectedID: s.User.RoleGroupID, Redirect: redirect,
	})
}

func (a *App) applyRoleGroup(w http.ResponseWriter, r *http.Request, user User, group employeeRoleGroup, redirect string) {
	user.RoleGroupID = group.ID
	user.RoleID = group.RoleID
	user.RoleGroupName = group.Name
	a.clearRolePending(w)
	if err := a.setSession(w, user); err != nil {
		log.Printf("set session failed: %v", err)
		a.renderError(w, http.StatusInternalServerError, "Не удалось сохранить выбранную роль.")
		return
	}
	http.Redirect(w, r, sanitizeRedirect(redirect), http.StatusFound)
}

func (a *App) renderRoleSelection(w http.ResponseWriter, status int, data roleSelectionData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := roleSelectionTemplate.Execute(w, data); err != nil {
		log.Printf("render role selection: %v", err)
	}
}

func findRoleGroup(groups []employeeRoleGroup, id int64) (employeeRoleGroup, bool) {
	for _, group := range groups {
		if group.ID == id {
			return group, true
		}
	}
	return employeeRoleGroup{}, false
}

func truncateString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
