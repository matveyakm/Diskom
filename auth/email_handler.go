package main

import (
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

func (a *App) emailLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "email" {
		a.renderError(w, http.StatusNotFound, "Вход по email отключён.")
		return
	}
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderError(w, http.StatusBadRequest, "Некорректная форма входа.")
		return
	}

	st, ok := a.currentState(r)
	if !ok {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(r.FormValue("state"))) != 1 {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Некорректная сессия входа. Попробуйте войти снова.")
		return
	}

	email := normalizeEmail(r.FormValue("email"))
	if !validEmail(email) {
		a.renderEmailLoginError(w, *st, "Введите корректный email.")
		return
	}
	if _, err := a.lookupEmployeeByEmail(r.Context(), email); err != nil {
		if errors.Is(err, errEmployeeNotFound) {
			a.clearState(w)
			a.renderEmailSent(w)
			return
		}
		log.Printf("employee_directory email lookup failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	if !a.emailStore().canSend(email, a.cfg.Email.ResendInterval) {
		a.clearState(w)
		a.renderEmailSent(w)
		return
	}

	issued, err := a.issueEmailCode(email, st.Redirect)
	if err != nil {
		log.Printf("create email login code failed: %v", err)
		a.clearState(w)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать код входа.")
		return
	}
	if err := a.sendEmail(r.Context(), email, issued.Code); err != nil {
		a.emailStore().delete(issued.Nonce)
		log.Printf("send email login code failed: %v", err)
		a.clearState(w)
		a.renderError(w, http.StatusBadGateway, "Не удалось отправить письмо. Попробуйте позже.")
		return
	}
	a.emailStore().markSent(email)
	a.renderEmailCode(w, st.State, issued.Token, email, "", http.StatusOK)
}

func (a *App) emailVerify(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "email" {
		a.renderError(w, http.StatusNotFound, "Вход по email отключён.")
		return
	}
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderError(w, http.StatusBadRequest, "Некорректная форма входа.")
		return
	}

	st, ok := a.currentState(r)
	if !ok {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(r.FormValue("state"))) != 1 {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Некорректная сессия входа. Попробуйте войти снова.")
		return
	}

	challengeToken := strings.TrimSpace(r.FormValue("challenge"))
	var ch emailChallenge
	if challengeToken == "" || a.unsign(challengeToken, &ch) != nil {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	ch.Email = normalizeEmail(ch.Email)
	if ch.ExpiresAt <= time.Now().Unix() || ch.Nonce == "" || !validEmail(ch.Email) {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Код истёк. Запросите новый код.")
		return
	}

	code := strings.TrimSpace(r.FormValue("code"))
	if !validEmailCode(code) {
		a.renderEmailCode(w, st.State, challengeToken, ch.Email, "Введите 6-значный код из письма.", http.StatusBadRequest)
		return
	}

	entry, err := a.lookupEmployeeByEmail(r.Context(), ch.Email)
	if err != nil {
		a.clearState(w)
		if errors.Is(err, errEmployeeNotFound) {
			log.Printf("email user %s is not linked to employee_directory", ch.Email)
			a.renderError(w, http.StatusForbidden, "Ваш email не привязан к сотруднику. Обратитесь к администратору.")
			return
		}
		log.Printf("employee_directory email lookup failed for %s: %v", ch.Email, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	if !a.emailStore().consume(ch.Nonce, code) {
		a.renderEmailCode(w, st.State, challengeToken, ch.Email, "Неверный или истёкший код. Запросите новый код.", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = ch.Email
	}
	user := User{
		ID:         "email:" + ch.Email,
		Name:       name,
		Email:      ch.Email,
		EmployeeID: entry.ID,
	}
	a.clearState(w)
	a.completeLogin(w, r, user, ch.Redirect)
}

func (a *App) issueEmailCode(email, redirect string) (issuedEmailCode, error) {
	nonce, err := randomToken(24)
	if err != nil {
		return issuedEmailCode{}, err
	}
	code, err := newEmailCode()
	if err != nil {
		return issuedEmailCode{}, err
	}
	ttl := a.cfg.Email.LinkTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	expires := time.Now().Add(ttl)
	token, err := a.sign(emailChallenge{
		Email:     normalizeEmail(email),
		Redirect:  sanitizeRedirect(redirect),
		Nonce:     nonce,
		ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return issuedEmailCode{}, err
	}

	a.emailStore().put(nonce, code, expires)

	return issuedEmailCode{Token: token, Code: code, Nonce: nonce}, nil
}
