package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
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

type Config struct {
	DB     DBConfig
	Server ServerConfig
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
