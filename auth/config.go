package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr                  string
	Provider              string
	BaseURL               string
	EmployeeDirectoryURL  string
	RoleGroupLedgerURL    string
	RoleGroupDirectoryURL string
	SessionSecret         []byte
	SessionTTL            time.Duration
	StateTTL              time.Duration
	CookieSecure          bool
	CookieDomain          string
	VK                    VKConfig
	Email                 EmailConfig
	MockUsers             []User
}

type EmailConfig struct {
	LinkTTL         time.Duration
	ResendInterval  time.Duration
	Subject         string
	From            string
	DevLog          bool
	SMTPHost        string
	SMTPPort        int
	SMTPUsername    string
	SMTPPassword    string
	SMTPTLS         bool
	SMTPImplicitTLS bool
}

type VKConfig struct {
	ClientID     string
	ClientSecret string
	ServiceToken string
	RedirectURI  string
	Scope        string
	AuthURL      string
	TokenURL     string
	UserInfoURL  string
}

func loadConfig() Config {
	cfg := Config{
		Addr:                  env("AUTH_ADDR", ":8080"),
		Provider:              strings.ToLower(env("AUTH_PROVIDER", "mock")),
		BaseURL:               strings.TrimRight(env("AUTH_BASE_URL", "https://discom.spbgu.localhost:8443"), "/"),
		EmployeeDirectoryURL:  strings.TrimRight(env("AUTH_EMPLOYEE_DIRECTORY_URL", "http://api_ms_employee_directory:8443"), "/"),
		RoleGroupLedgerURL:    strings.TrimRight(env("AUTH_ROLE_GROUP_LEDGER_URL", "http://api_ms_role_group_data_ledger:8443"), "/"),
		RoleGroupDirectoryURL: strings.TrimRight(env("AUTH_ROLE_GROUP_DIRECTORY_URL", "http://api_ms_role_group_directory:8443"), "/"),
		SessionTTL:            envDuration("AUTH_SESSION_TTL", 8*time.Hour),
		StateTTL:              envDuration("AUTH_STATE_TTL", 10*time.Minute),
		CookieSecure:          envBool("AUTH_COOKIE_SECURE", true),
		CookieDomain:          os.Getenv("AUTH_COOKIE_DOMAIN"),
		VK: VKConfig{
			ClientID:     os.Getenv("VK_CLIENT_ID"),
			ClientSecret: os.Getenv("VK_CLIENT_SECRET"),
			ServiceToken: os.Getenv("VK_SERVICE_TOKEN"),
			RedirectURI:  os.Getenv("VK_REDIRECT_URI"),
			Scope:        env("VK_SCOPE", "vkid.personal_info email"),
			AuthURL:      env("VK_AUTH_URL", "https://id.vk.com/authorize"),
			TokenURL:     env("VK_TOKEN_URL", "https://id.vk.com/oauth2/auth"),
			UserInfoURL:  env("VK_USERINFO_URL", "https://id.vk.com/oauth2/user_info"),
		},
		Email: EmailConfig{
			LinkTTL:         envDuration("AUTH_EMAIL_LINK_TTL", 10*time.Minute),
			ResendInterval:  envDuration("AUTH_EMAIL_RESEND_INTERVAL", time.Minute),
			Subject:         env("AUTH_EMAIL_SUBJECT", "Вход в Дисциплинарную комиссию"),
			From:            strings.TrimSpace(os.Getenv("AUTH_SMTP_FROM")),
			DevLog:          envBool("AUTH_EMAIL_DEV_LOG", false),
			SMTPHost:        strings.TrimSpace(os.Getenv("AUTH_SMTP_HOST")),
			SMTPPort:        envInt("AUTH_SMTP_PORT", 587),
			SMTPUsername:    os.Getenv("AUTH_SMTP_USERNAME"),
			SMTPPassword:    os.Getenv("AUTH_SMTP_PASSWORD"),
			SMTPTLS:         envBool("AUTH_SMTP_TLS", true),
			SMTPImplicitTLS: envBool("AUTH_SMTP_IMPLICIT_TLS", false),
		},
	}

	if cfg.Provider != "mock" && cfg.Provider != "vk" && cfg.Provider != "email" {
		log.Fatalf("AUTH_PROVIDER must be mock, vk or email, got %q", cfg.Provider)
	}

	secret := os.Getenv("AUTH_SECRET")
	if secret == "" {
		if cfg.Provider == "vk" || cfg.Provider == "email" {
			log.Fatalf("AUTH_SECRET is required when AUTH_PROVIDER=%s", cfg.Provider)
		}
		var err error
		secret, err = randomToken(48)
		if err != nil {
			log.Fatalf("generate ephemeral AUTH_SECRET: %v", err)
		}
		log.Print("WARNING: AUTH_SECRET is empty, using an ephemeral secret; sessions will not survive a restart")
	}
	cfg.SessionSecret = []byte(secret)

	if cfg.VK.RedirectURI == "" {
		cfg.VK.RedirectURI = cfg.BaseURL + "/auth/callback"
	}

	if cfg.Provider == "vk" && cfg.VK.ClientID == "" {
		log.Fatal("VK_CLIENT_ID is required when AUTH_PROVIDER=vk")
	}

	for name, value := range map[string]string{
		"AUTH_EMPLOYEE_DIRECTORY_URL":   cfg.EmployeeDirectoryURL,
		"AUTH_ROLE_GROUP_LEDGER_URL":    cfg.RoleGroupLedgerURL,
		"AUTH_ROLE_GROUP_DIRECTORY_URL": cfg.RoleGroupDirectoryURL,
	} {
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			log.Fatalf("%s must be an absolute http(s) URL, got %q", name, value)
		}
	}

	if cfg.Provider == "email" {
		if cfg.Email.From == "" {
			cfg.Email.From = "no-reply@discom.local"
		}
		if cfg.Email.SMTPPort < 1 || cfg.Email.SMTPPort > 65535 {
			log.Fatalf("AUTH_SMTP_PORT must be between 1 and 65535, got %d", cfg.Email.SMTPPort)
		}
		if !cfg.Email.DevLog && cfg.Email.SMTPHost == "" {
			log.Fatal("AUTH_SMTP_HOST is required when AUTH_PROVIDER=email unless AUTH_EMAIL_DEV_LOG=true")
		}
	}

	cfg.MockUsers = loadMockUsers()
	if cfg.Provider == "mock" {
		log.Print("WARNING: AUTH_PROVIDER=mock is for local development only; never enable it in production")
	}

	return cfg
}

func loadMockUsers() []User {
	raw := strings.TrimSpace(os.Getenv("AUTH_MOCK_USERS"))
	if raw == "" {
		return []User{{
			ID:    "chair",
			Name:  "Тестовый Председатель",
			Email: "chair@discom.local",
			Job:   "Председатель",
		}}
	}

	var users []User
	if err := json.Unmarshal([]byte(raw), &users); err != nil {
		log.Fatalf("AUTH_MOCK_USERS must be a JSON array: %v", err)
	}
	if len(users) == 0 {
		log.Fatal("AUTH_MOCK_USERS must contain at least one user")
	}
	for i := range users {
		users[i].ID = strings.TrimSpace(users[i].ID)
		users[i].Name = strings.TrimSpace(users[i].Name)
		if users[i].ID == "" {
			log.Fatalf("AUTH_MOCK_USERS[%d].id is empty", i)
		}
		if users[i].Name == "" {
			users[i].Name = users[i].ID
		}
		if !strings.HasPrefix(users[i].ID, "mock:") {
			users[i].ID = "mock:" + users[i].ID
		}
	}
	return users
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Fatalf("%s must be a positive duration (for example 8h): %v", key, err)
	}
	return d
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		log.Fatalf("%s must be an integer: %v", key, err)
	}
	return v
}

func envBool(key string, fallback bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		log.Fatalf("%s must be true or false", key)
	}
	return v
}

func (c Config) String() string {
	return fmt.Sprintf("provider=%s addr=%s redirect_uri=%s employee_directory=%s role_group_ledger=%s role_group_directory=%s", c.Provider, c.Addr, c.VK.RedirectURI, c.EmployeeDirectoryURL, c.RoleGroupLedgerURL, c.RoleGroupDirectoryURL)
}
