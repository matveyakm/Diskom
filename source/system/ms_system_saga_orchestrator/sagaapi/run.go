package sagaapi

import (
	"fmt"
	"log"
	"net/http"
	"time"

	"shared/config"
	"shared/sys"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Run — точка входа сервиса: config → пул БД → HTTP-роуты → graceful shutdown.
// Вся связка живёт в sagaapi/, main.go остаётся тонким.
func Run() {
	cfg, err := config.InitConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	retention, err := sagaRetention()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		cfg.DB.Host, cfg.DB.Port, cfg.DB.User, cfg.DB.Password, cfg.DB.Name,
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("db pool: %v", err)
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	api := New(db, cfg)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Service is running"))
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	})
	api.RegisterRoutes(mux)

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("saga_orchestrator listening on :%d", cfg.Server.Port)
	api.StartRecovery()
	api.StartCleanup(retention)
	sys.CreateSysHandlers(server)
}
