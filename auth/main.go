package main

import (
	"log"
	"net/http"
	"time"
)

func main() {
	cfg := loadConfig()
	app := &App{
		cfg: cfg,
		client: &http.Client{
			Timeout: 20 * time.Second,
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/auth/verify", app.verify)
	mux.HandleFunc("/auth/login", app.login)
	mux.HandleFunc("/auth/callback", app.callback)
	mux.HandleFunc("/auth/mock-login", app.mockLogin)
	mux.HandleFunc("/auth/select-role", app.selectRole)
	mux.HandleFunc("/auth/switch-role", app.switchRole)
	mux.HandleFunc("/auth/email/login", app.emailLogin)
	mux.HandleFunc("/auth/email/verify", app.emailVerify)
	mux.HandleFunc("/auth/logout", app.logout)
	mux.HandleFunc("/auth/me", app.me)
	mux.HandleFunc("/auth/health", app.health)
	mux.HandleFunc("/auth/logged-out", app.loggedOut)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.noStore(mux),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("forward-auth listening on %s (%s)", cfg.Addr, cfg)
	log.Fatal(srv.ListenAndServe())
}
