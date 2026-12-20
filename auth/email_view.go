package main

import (
	"log"
	"net/http"
)

func (a *App) renderEmailLogin(w http.ResponseWriter, st stateData) {
	a.renderEmailLoginStatus(w, st, "", http.StatusOK)
}

func (a *App) renderEmailLoginError(w http.ResponseWriter, st stateData, message string) {
	a.renderEmailLoginStatus(w, st, message, http.StatusBadRequest)
}

func (a *App) renderEmailLoginStatus(w http.ResponseWriter, st stateData, message string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := emailLoginTemplate.Execute(w, emailLoginData{State: st.State, Error: message}); err != nil {
		log.Printf("render email login: %v", err)
	}
}

func (a *App) renderEmailSent(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := emailSentTemplate.Execute(w, nil); err != nil {
		log.Printf("render email sent: %v", err)
	}
}

func (a *App) renderEmailCode(w http.ResponseWriter, state, challenge, email, message string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	data := emailCodeData{
		State:     state,
		Challenge: challenge,
		Email:     email,
		Error:     message,
	}
	if err := emailCodeTemplate.Execute(w, data); err != nil {
		log.Printf("render email code: %v", err)
	}
}
