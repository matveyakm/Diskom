package main

import (
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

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
