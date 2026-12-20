package main

import (
	"fmt"
	"net/http"
)

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	a.clearSession(w)
	a.clearState(w)
	a.clearRolePending(w)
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
