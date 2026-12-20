package main

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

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

	if _, pending := a.currentRolePending(r); pending {
		http.Redirect(w, r, "/auth/select-role", http.StatusFound)
		return
	}

	target := "/auth/login?rd=" + url.QueryEscape(sanitizeRedirect(requested))
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	redirect := sanitizeRedirect(r.URL.Query().Get("rd"))
	a.clearRolePending(w)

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
