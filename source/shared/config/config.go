package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type DBConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Name     string
}

type ServerConfig struct {
	Port      int
	TableName string
	// AppRef — endpoint/ref этого сервиса для рёбер document_link.
	AppRef string
	// LinkURL — адрес ms_system_document_link; пусто = outbox/link выключены.
	LinkURL string
	// InternalRetryToken — токен для POST /internal/outbox/retry.
	InternalRetryToken string
	// SystemObjectURL — адрес system_object_directory (для fan-out из link).
	SystemObjectURL string
	// ServiceURLTemplate — шаблон адреса сервиса, например http://api_ms_{ref}:8443.
	ServiceURLTemplate string
	// RetryConcurrency — сколько сервисов дергать параллельно при fan-out.
	RetryConcurrency int
}

type AuthzConfig struct {
	Enabled                  bool
	SystemObjectID           int64
	EmployeeDirectoryURL     string
	RoleGroupLedgerURL       string
	RolePrivilegeLedgerURL   string
	SystemObjectDirectoryURL string
	CacheTTL                 time.Duration
	RequestTimeout           time.Duration
	AdminEmployeeIDs         map[int64]struct{}
}

type Config struct {
	DB     DBConfig
	Server ServerConfig
	Authz  AuthzConfig
}

// FIX: sensitive — не логируем значение, только факт наличия
func getEnv(key string, sensitive bool) string {
	val, exists := os.LookupEnv(key)
	if !exists {
		fmt.Printf("WARNING: env variable %s is not set\n", key)
		return ""
	}
	if sensitive {
		fmt.Printf("OK: %s = [set]\n", key)
	} else {
		fmt.Printf("OK: %s = %s\n", key, val)
	}
	return val
}

func InitConfig() (*Config, error) {
	var cfg Config

	cfg.DB.Host = getEnv("DB_HOST", false)
	cfg.DB.Name = getEnv("DB_NAME", false)
	cfg.DB.User = getEnv("DB_USER", false)
	cfg.DB.Password = getEnv("DB_PASSWORD", true) // FIX: sensitive=true

	dbPort, err := strconv.Atoi(getEnv("DB_PORT", false))
	if err != nil {
		return nil, fmt.Errorf("DB_PORT is not a valid number: %w", err)
	}
	cfg.DB.Port = dbPort

	appPort, err := strconv.Atoi(getEnv("APP_PORT", false))
	if err != nil {
		return nil, fmt.Errorf("APP_PORT is not a valid number: %w", err)
	}
	cfg.Server.Port = appPort

	cfg.Server.TableName = getEnv("DB_TABLENAME", false)
	cfg.Authz = loadAuthzConfig()

	// Необязательные: без них сервис работает как раньше, без outbox.
	cfg.Server.AppRef = os.Getenv("APP_REF")
	cfg.Server.LinkURL = os.Getenv("DOCUMENT_LINK_URL")
	cfg.Server.InternalRetryToken = strings.TrimSpace(os.Getenv("INTERNAL_RETRY_TOKEN"))
	cfg.Server.SystemObjectURL = strings.TrimSpace(os.Getenv("SYSTEM_OBJECT_URL"))
	cfg.Server.ServiceURLTemplate = strings.TrimSpace(os.Getenv("SERVICE_URL_TEMPLATE"))
	cfg.Server.RetryConcurrency = 10
	if raw := strings.TrimSpace(os.Getenv("RETRY_CONCURRENCY")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			cfg.Server.RetryConcurrency = n
		}
	}

	return &cfg, nil
}

func loadAuthzConfig() AuthzConfig {
	return AuthzConfig{
		Enabled:                  envBool("AUTHZ_ENABLED", true),
		SystemObjectID:           envInt64("SYSTEM_OBJECT_ID", 0),
		EmployeeDirectoryURL:     envString("AUTHZ_EMPLOYEE_DIRECTORY_URL", "http://api_ms_employee_directory:8443"),
		RoleGroupLedgerURL:       envString("AUTHZ_ROLE_GROUP_LEDGER_URL", "http://api_ms_role_group_data_ledger:8443"),
		RolePrivilegeLedgerURL:   envString("AUTHZ_ROLE_PRIVILEGE_LEDGER_URL", "http://api_ms_role_privilege_data_ledger:8443"),
		SystemObjectDirectoryURL: envString("AUTHZ_SYSTEM_OBJECT_DIRECTORY_URL", "http://api_ms_system_object_directory:8443"),
		CacheTTL:                 envDuration("AUTHZ_CACHE_TTL", 5*time.Minute),
		RequestTimeout:           envDuration("AUTHZ_REQUEST_TIMEOUT", 3*time.Second),
		AdminEmployeeIDs:         envIDSet("AUTHZ_ADMIN_EMPLOYEE_IDS", "1"),
	}
}

func envString(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}

func envInt64(key string, fallback int64) int64 {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value, ok := os.LookupEnv(key)
	if !ok {
		return fallback
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func envIDSet(key, fallback string) map[int64]struct{} {
	value := envString(key, fallback)
	ids := make(map[int64]struct{})
	for _, part := range strings.Split(value, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && id > 0 {
			ids[id] = struct{}{}
		}
	}
	return ids
}
