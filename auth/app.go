package main

import (
	"net/http"
	"time"
)

type App struct {
	cfg    Config
	client *http.Client

	emailCodes *emailCodeStore
}

func newApp(cfg Config) *App {
	return &App{
		cfg: cfg,
		client: &http.Client{
			Timeout: 20 * time.Second,
		},
		emailCodes: newEmailCodeStore(),
	}
}

func (a *App) emailStore() *emailCodeStore {
	if a.emailCodes == nil {
		a.emailCodes = newEmailCodeStore()
	}
	return a.emailCodes
}
