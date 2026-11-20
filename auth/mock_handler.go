package main

import (
	"crypto/subtle"
	"html/template"
	"log"
	"net/http"
	"strings"
)

type mockLoginData struct {
	Users    []User
	State    string
	Redirect string
}

var mockLoginTemplate = template.Must(template.New("mock-login").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Вход — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
.user{display:flex;gap:12px;align-items:flex-start;padding:12px;border:1px solid var(--line);border-radius:12px;margin-bottom:10px;cursor:pointer}
.user:has(input:checked){border-color:var(--accent);box-shadow:0 0 0 2px color-mix(in srgb,var(--accent) 22%,transparent)}
.user input{margin-top:3px;accent-color:var(--accent)}
.user strong{display:block;font-size:14px}
.user span{display:block;font-size:12px;color:var(--muted)}
button{width:100%;margin-top:12px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.note{margin-top:16px;font-size:12px;color:var(--muted)}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Вход в систему</h1>
<p>Локальный режим входа (mock). Выберите тестового пользователя.</p>
<form method="post" action="/auth/mock-login">
<input type="hidden" name="state" value="{{.State}}">
{{range .Users}}
<label class="user">
<input type="radio" name="user" value="{{.ID}}" required>
<span><strong>{{.Name}}</strong>{{if .Job}}<span>{{.Job}}</span>{{end}}{{if .Email}}<span>{{.Email}}</span>{{end}}</span>
</label>
{{end}}
<button type="submit">Войти</button>
</form>
<div class="note">После входа вы будете перенаправлены на запрошенную страницу.</div>
</main>
</body>
</html>
`))

func (a *App) mockLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "mock" {
		a.renderError(w, http.StatusNotFound, "Локальный вход отключён.")
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderError(w, http.StatusBadRequest, "Некорректная форма входа.")
		return
	}

	st, ok := a.currentState(r)
	a.clearState(w)
	if !ok {
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(r.FormValue("state"))) != 1 {
		a.renderError(w, http.StatusBadRequest, "Некорректная сессия входа. Попробуйте войти снова.")
		return
	}

	user, ok := a.findMockUser(r.FormValue("user"))
	if !ok {
		a.renderError(w, http.StatusBadRequest, "Пользователь не найден.")
		return
	}

	a.completeLogin(w, r, user, st.Redirect)
}

func (a *App) renderMockLogin(w http.ResponseWriter, st stateData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := mockLoginTemplate.Execute(w, mockLoginData{Users: a.cfg.MockUsers, State: st.State, Redirect: st.Redirect}); err != nil {
		log.Printf("render mock login: %v", err)
	}
}

func (a *App) findMockUser(id string) (User, bool) {
	id = strings.TrimSpace(id)
	for _, u := range a.cfg.MockUsers {
		if u.ID == id || strings.TrimPrefix(u.ID, "mock:") == id {
			return u, true
		}
	}
	return User{}, false
}
