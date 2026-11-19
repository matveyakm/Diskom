package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
)

const (
	sessionCookieName     = "discom_session"
	stateCookieName       = "discom_state"
	rolePendingCookieName = "discom_role_pending"
)

type User struct {
	ID            string `json:"id"`
	VKID          string `json:"vk_id,omitempty"`
	Name          string `json:"name"`
	Email         string `json:"email,omitempty"`
	Avatar        string `json:"avatar,omitempty"`
	EmployeeID    int64  `json:"employee_id,omitempty"`
	Job           string `json:"job,omitempty"`
	RoleGroupID   int64  `json:"role_group_id,omitempty"`
	RoleID        int64  `json:"role_id,omitempty"`
	RoleGroupName string `json:"role_group_name,omitempty"`
}

type session struct {
	User      User  `json:"user"`
	ExpiresAt int64 `json:"exp"`
}

type stateData struct {
	State     string `json:"state"`
	Verifier  string `json:"verifier"`
	Redirect  string `json:"rd"`
	ExpiresAt int64  `json:"exp"`
}

type rolePending struct {
	User      User   `json:"user"`
	Redirect  string `json:"rd"`
	ExpiresAt int64  `json:"exp"`
}

var errInvalidSignedValue = errors.New("invalid signed value")

func (a *App) sign(v any) (string, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, a.cfg.SessionSecret)
	_, _ = mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + signature, nil
}

func (a *App) unsign(value string, v any) error {
	encoded, signature, ok := strings.Cut(value, ".")
	if !ok || encoded == "" || signature == "" {
		return errInvalidSignedValue
	}
	got, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return errInvalidSignedValue
	}
	mac := hmac.New(sha256.New, a.cfg.SessionSecret)
	_, _ = mac.Write([]byte(encoded))
	if !hmac.Equal(got, mac.Sum(nil)) {
		return errInvalidSignedValue
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return errInvalidSignedValue
	}
	if err := json.Unmarshal(payload, v); err != nil {
		return errInvalidSignedValue
	}
	return nil
}

func (a *App) setSession(w http.ResponseWriter, user User) error {
	s := session{User: user, ExpiresAt: time.Now().Add(a.cfg.SessionTTL).Unix()}
	value, err := a.sign(s)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(s.ExpiresAt, 0),
		MaxAge:   int(a.cfg.SessionTTL.Seconds()),
	})
	return nil
}

func (a *App) currentSession(r *http.Request) (*session, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	var s session
	if err := a.unsign(cookie.Value, &s); err != nil {
		return nil, false
	}
	if s.ExpiresAt <= time.Now().Unix() || s.User.ID == "" {
		return nil, false
	}
	return &s, true
}

func (a *App) setState(w http.ResponseWriter, state stateData) error {
	value, err := a.sign(state)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    value,
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(state.ExpiresAt, 0),
		MaxAge:   int(a.cfg.StateTTL.Seconds()),
	})
	return nil
}

func (a *App) currentState(r *http.Request) (*stateData, bool) {
	cookie, err := r.Cookie(stateCookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	var s stateData
	if err := a.unsign(cookie.Value, &s); err != nil {
		log.Printf("state cookie signature/decoding failed: %v", err)
		return nil, false
	}
	if s.ExpiresAt <= time.Now().Unix() || s.State == "" {
		return nil, false
	}
	return &s, true
}

func (a *App) clearState(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    "",
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func (a *App) setRolePending(w http.ResponseWriter, pending rolePending) error {
	value, err := a.sign(pending)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     rolePendingCookieName,
		Value:    value,
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(pending.ExpiresAt, 0),
		MaxAge:   int(a.cfg.StateTTL.Seconds()),
	})
	return nil
}

func (a *App) currentRolePending(r *http.Request) (*rolePending, bool) {
	cookie, err := r.Cookie(rolePendingCookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	var p rolePending
	if err := a.unsign(cookie.Value, &p); err != nil {
		return nil, false
	}
	if p.ExpiresAt <= time.Now().Unix() || p.User.ID == "" || p.User.EmployeeID <= 0 {
		return nil, false
	}
	return &p, true
}

func (a *App) clearRolePending(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     rolePendingCookieName,
		Value:    "",
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func (a *App) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Domain:   a.cfg.CookieDomain,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
