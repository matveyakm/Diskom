package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"shared/authz"
	"shared/config"
	restController "shared/controller"
	"shared/linkoutbox"
	"shared/sys"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type App[T any] struct {
	ORM        *gorm.DB
	Mux        *http.ServeMux
	Cfg        *config.Config
	Repository *restController.CRUDRepository[T]
	Authz      *authz.Middleware
	// Files — вторая таблица сервиса (файловые приложения сущностей,
	// см. controller/files.go). Одна на БД, одинаковая везде.
	Files *restController.FileHandler
	// Files — вторая таблица сервиса (файловые приложения сущностей,
	// см. controller/files.go). Одна на БД, одинаковая везде.
	Files *restController.FileHandler
}

func (a *App[T]) CreateConnection() {
	cfg, err := config.InitConfig()
	if err != nil {
		panic(fmt.Errorf("config error: %w", err))
	}
	a.Cfg = cfg

	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		cfg.DB.Host, cfg.DB.Port, cfg.DB.User, cfg.DB.Password, cfg.DB.Name,
	)

	// FIX: убрано дублирование — только один customLogger
	customLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             100 * time.Millisecond,
			LogLevel:                  logger.Warn, // FIX: Warn вместо Info — меньше шума
			IgnoreRecordNotFoundError: true,
			Colorful:                  true,
		},
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		PrepareStmt: true,
		Logger:      customLogger,
	})
	if err != nil {
		panic(fmt.Errorf("database connection error: %w", err))
	}

	// FIX: проверяем ошибку от db.DB()
	sqlDB, err := db.DB()
	if err != nil {
		panic(fmt.Errorf("failed to get sql.DB: %w", err))
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	a.ORM = db
	a.Repository = restController.NewCRUDRepository[T](a.ORM, a.Cfg.Server.TableName)
	a.Authz = authz.New(authz.Config{
		Enabled:                  cfg.Authz.Enabled,
		TableName:                cfg.Server.TableName,
		SystemObjectID:           cfg.Authz.SystemObjectID,
		EmployeeDirectoryURL:     cfg.Authz.EmployeeDirectoryURL,
		RoleGroupLedgerURL:       cfg.Authz.RoleGroupLedgerURL,
		RolePrivilegeLedgerURL:   cfg.Authz.RolePrivilegeLedgerURL,
		SystemObjectDirectoryURL: cfg.Authz.SystemObjectDirectoryURL,
		CacheTTL:                 cfg.Authz.CacheTTL,
		RequestTimeout:           cfg.Authz.RequestTimeout,
		AdminEmployeeIDs:         cfg.Authz.AdminEmployeeIDs,
	})
	a.Repository.AppRef = a.Cfg.Server.AppRef
	a.Repository.LinkOutboxEnabled = a.Cfg.Server.LinkURL != "" && a.Cfg.Server.AppRef != ""
	// Таблица files — во всех БД одинаково (AutoMigrate покрывает и
	// существующие volume: initdb-скрипты для них уже не выполнятся).
	// Отдельного DDL в db.sh нет осознанно: схема одна, владеет shared.
	if err := restController.EnsureFileTable(a.ORM); err != nil {
		panic(fmt.Errorf("files table migrate error: %w", err))
	}
	if a.Repository.LinkOutboxEnabled {
		if err := linkoutbox.Ensure(a.ORM); err != nil {
			panic(fmt.Errorf("link outbox migrate error: %w", err))
		}
		go linkoutbox.Run(context.Background(), a.ORM, a.Cfg.Server.LinkURL)
	}
	a.Files = restController.NewFileHandler(a.ORM, a.Cfg.Server.TableName)
	a.Repository.AppRef = a.Cfg.Server.AppRef
	a.Repository.LinkOutboxEnabled = a.Cfg.Server.LinkURL != "" && a.Cfg.Server.AppRef != ""
	// Таблица files — во всех БД одинаково (AutoMigrate покрывает и
	// существующие volume: initdb-скрипты для них уже не выполнятся).
	// Отдельного DDL в db.sh нет осознанно: схема одна, владеет shared.
	if err := restController.EnsureFileTable(a.ORM); err != nil {
		panic(fmt.Errorf("files table migrate error: %w", err))
	}
	if a.Repository.LinkOutboxEnabled {
		if err := linkoutbox.Ensure(a.ORM); err != nil {
			panic(fmt.Errorf("link outbox migrate error: %w", err))
		}
		go linkoutbox.Run(context.Background(), a.ORM, a.Cfg.Server.LinkURL)
	}
	a.Files = restController.NewFileHandler(a.ORM, a.Cfg.Server.TableName)
}

func (a *App[T]) CreateRoutes() {
	mux := http.NewServeMux()
	basePath := "/api/" + a.Cfg.Server.TableName

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("Service is running"))
	})
	handler := http.Handler(http.HandlerFunc(a.Repository.HandleRequest))
	if a.Authz != nil {
		handler = a.Authz.Wrap(handler)
	}
	mux.Handle(basePath, handler)
	// Файлы — на двух путях: /api/files (прямой доступ по IP контейнера)
	// и /api/<ref>/files (через traefik: PathPrefix префикс НЕ срезает,
	// сервис видит полный путь; пайплайны ходят как end_point "<ref>/files").
	mux.HandleFunc("/api/files", a.Files.HandleRequest)
	mux.HandleFunc("/api/"+a.Cfg.Server.TableName+"/files", a.Files.HandleRequest)
	// Внутренний endpoint: link при старте просит сервис переиграть ошибки.
	if a.Repository.LinkOutboxEnabled {
		if token := a.Cfg.Server.InternalRetryToken; token != "" {
			mux.HandleFunc("/internal/outbox/retry", linkoutbox.RetryHandler(a.ORM, token))
		} else {
			log.Printf("[linkoutbox] INTERNAL_RETRY_TOKEN is empty: retry endpoint disabled")
		}
	}
	// Фоновая чистка файлов-сирот (лёгкий тикер; планировщика в стенде нет).
	a.Files.StartFileGC()
	mux.HandleFunc(basePath, a.Repository.HandleRequest)
	// Файлы — на двух путях: /api/files (прямой доступ по IP контейнера)
	// и /api/<ref>/files (через traefik: PathPrefix префикс НЕ срезает,
	// сервис видит полный путь; пайплайны ходят как end_point "<ref>/files").
	mux.HandleFunc("/api/files", a.Files.HandleRequest)
	mux.HandleFunc("/api/"+a.Cfg.Server.TableName+"/files", a.Files.HandleRequest)
	// Внутренний endpoint: link при старте просит сервис переиграть ошибки.
	if a.Repository.LinkOutboxEnabled {
		if token := a.Cfg.Server.InternalRetryToken; token != "" {
			mux.HandleFunc("/internal/outbox/retry", linkoutbox.RetryHandler(a.ORM, token))
		} else {
			log.Printf("[linkoutbox] INTERNAL_RETRY_TOKEN is empty: retry endpoint disabled")
		}
	}
	// Фоновая чистка файлов-сирот (лёгкий тикер; планировщика в стенде нет).
	a.Files.StartFileGC()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"healthy"}`))
	})

	a.Mux = mux
	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", a.Cfg.Server.Port),
		Handler:      mux,
		ReadTimeout:  30 * time.Second, // FIX: добавлены таймауты
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	fmt.Printf("Server starting on %s, endpoint: %s\n", server.Addr, basePath)
	sys.CreateSysHandlers(server)
}
