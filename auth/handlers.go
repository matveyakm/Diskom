package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type App struct {
	cfg    Config
	client *http.Client

	emailMu       sync.Mutex
	emailCodes    map[string]emailCodeRecord
	emailLastSent map[string]time.Time
}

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

func (a *App) noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Pragma", "no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (a *App) verify(w http.ResponseWriter, r *http.Request) {
	requested := forwardedURI(r)

	s, ok := a.currentSession(r)
	if ok {
		setAuthHeaders(w, s.User)
		w.WriteHeader(http.StatusOK)
		return
	}

	if strings.HasPrefix(requested, "/api/") || wantsJSON(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{
			"error":     "unauthorized",
			"login_url": "/auth/login?rd=" + url.QueryEscape(sanitizeRedirect(requested)),
		})
		return
	}

	target := "/auth/login?rd=" + url.QueryEscape(sanitizeRedirect(requested))
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	redirect := sanitizeRedirect(r.URL.Query().Get("rd"))

	state, err := randomToken(32)
	if err != nil {
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию входа.")
		return
	}

	if a.cfg.Provider == "mock" {
		st := stateData{State: state, Redirect: redirect, ExpiresAt: time.Now().Add(a.cfg.StateTTL).Unix()}
		if err := a.setState(w, st); err != nil {
			a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию входа.")
			return
		}
		a.renderMockLogin(w, st)
		return
	}

	if a.cfg.Provider == "email" {
		st := stateData{State: state, Redirect: redirect, ExpiresAt: time.Now().Add(a.cfg.StateTTL).Unix()}
		if err := a.setState(w, st); err != nil {
			a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию входа.")
			return
		}
		a.renderEmailLogin(w, st)
		return
	}

	verifier, err := randomToken(48)
	if err != nil {
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию входа.")
		return
	}
	st := stateData{
		State:     state,
		Verifier:  verifier,
		Redirect:  redirect,
		ExpiresAt: time.Now().Add(a.cfg.StateTTL).Unix(),
	}
	if err := a.setState(w, st); err != nil {
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию входа.")
		return
	}

	challenge := pkceChallenge(verifier)
	http.Redirect(w, r, a.vkLoginURL(state, challenge), http.StatusFound)
}

func (a *App) callback(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "vk" {
		a.renderError(w, http.StatusNotFound, "Вход через VK ID отключён.")
		return
	}

	q := r.URL.Query()
	if vkErr := q.Get("error"); vkErr != "" {
		desc := q.Get("error_description")
		if desc == "" {
			desc = vkErr
		}
		a.renderError(w, http.StatusBadRequest, "VK ID отклонил вход: "+desc)
		return
	}

	st, ok := a.currentState(r)
	a.clearState(w)
	if !ok {
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(q.Get("state"))) != 1 {
		a.renderError(w, http.StatusBadRequest, "Некорректный параметр state. Попробуйте войти снова.")
		return
	}

	code := q.Get("code")
	if code == "" {
		a.renderError(w, http.StatusBadRequest, "VK ID не вернул код авторизации.")
		return
	}

	accessToken, err := a.exchangeVKCode(r.Context(), code, q.Get("device_id"), st.Verifier)
	if err != nil {
		log.Printf("VK token exchange failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось завершить вход через VK ID. Попробуйте ещё раз.")
		return
	}

	user, err := a.fetchVKUser(r.Context(), accessToken)
	if err != nil {
		log.Printf("VK user_info failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось получить данные профиля VK ID. Попробуйте ещё раз.")
		return
	}

	if err := a.linkVKUser(r.Context(), &user); err != nil {
		if errors.Is(err, errEmployeeNotFound) {
			log.Printf("VK user %s is not linked to employee_directory", user.VKID)
			a.renderError(w, http.StatusForbidden, "Ваш VK ID не привязан к сотруднику. Обратитесь к администратору.")
			return
		}
		log.Printf("employee_directory lookup failed for VK user %s: %v", user.VKID, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	if err := a.setSession(w, user); err != nil {
		log.Printf("set session failed: %v", err)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию.")
		return
	}

	http.Redirect(w, r, sanitizeRedirect(st.Redirect), http.StatusFound)
}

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

	if err := a.setSession(w, user); err != nil {
		log.Printf("set session failed: %v", err)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию.")
		return
	}
	http.Redirect(w, r, sanitizeRedirect(st.Redirect), http.StatusFound)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	a.clearSession(w)
	a.clearState(w)
	http.Redirect(w, r, "/auth/logged-out", http.StatusFound)
}

func (a *App) me(w http.ResponseWriter, r *http.Request) {
	s, ok := a.currentSession(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":     s.User,
		"provider": a.cfg.Provider,
	})
}

func (a *App) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":   "healthy",
		"provider": a.cfg.Provider,
	})
}

func (a *App) loggedOut(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Выход — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%%;max-width:420px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;text-align:center;box-shadow:0 18px 50px rgba(0,0,0,.12)}
h1{font-size:22px;margin:0 0 8px}p{color:var(--muted);margin:0 0 20px}a{display:inline-block;border-radius:10px;padding:10px 16px;background:var(--accent);color:#fff;text-decoration:none;font-weight:600}
</style></head><body><main class="card"><h1>Вы вышли из системы</h1><p>Сессия завершена.</p><a href="/auth/login">Войти снова</a></main></body></html>`)
}

func (a *App) renderMockLogin(w http.ResponseWriter, st stateData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := mockLoginTemplate.Execute(w, mockLoginData{Users: a.cfg.MockUsers, State: st.State, Redirect: st.Redirect}); err != nil {
		log.Printf("render mock login: %v", err)
	}
}

func (a *App) renderError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Ошибка входа — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff}}
*{box-sizing:border-box}body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
h1{font-size:22px;margin:0 0 8px}p{color:var(--muted);margin:0 0 20px}a{display:inline-block;border-radius:10px;padding:10px 16px;background:var(--accent);color:#fff;text-decoration:none;font-weight:600}
</style></head><body><main class="card"><h1>Не удалось войти</h1><p>%s</p><a href="/auth/login">Попробовать снова</a></main></body></html>`, html.EscapeString(message))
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

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func forwardedURI(r *http.Request) string {
	for _, name := range []string{"X-Forwarded-Uri", "X-Forwarded-Path"} {
		if v := strings.TrimSpace(r.Header.Get(name)); v != "" {
			return v
		}
	}
	return r.URL.RequestURI()
}

func wantsJSON(r *http.Request) bool {
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "application/json") || strings.Contains(accept, "text/event-stream")
}

func setAuthHeaders(w http.ResponseWriter, u User) {
	h := w.Header()
	h.Set("X-Forwarded-User", headerValue(u.ID))
	h.Set("X-Forwarded-Email", headerValue(u.Email))
	if vkID := headerValue(u.VKID); vkID != "" {
		h.Set("X-Forwarded-Vk-Id", vkID)
	}
	if u.EmployeeID > 0 {
		h.Set("X-Forwarded-Employee-Id", fmt.Sprint(u.EmployeeID))
	}
}

func headerValue(s string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(s))
}

func sanitizeRedirect(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 4096 {
		return "/"
	}
	if strings.ContainsAny(raw, "\\\r\n") {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return u.RequestURI()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
