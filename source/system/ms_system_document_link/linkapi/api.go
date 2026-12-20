// Package linkapi — HTTP-слой технического индекса связей документов.
//
// Сервис намеренно не использует shared/app: у него свои роуты (/component,
// /batch, /tree) и своя семантика ответов, которые конфликтуют с generic CRUD.
// При этом код разложен по файлам пакета, а не свален в main.go.
package linkapi

import (
	"net/http"
	"time"

	"ms_system_document_link/model"
	"shared/config"

	"gorm.io/gorm"
)

// API — состояние HTTP-слоя: БД и конфиг для фоновой переигровки DLQ.
type API struct {
	db  *gorm.DB
	cfg *config.Config
}

func New(db *gorm.DB, cfg *config.Config) *API {
	return &API{db: db, cfg: cfg}
}

// RegisterRoutes вешает API на /api/document_link*.
func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/document_link", a.handleLink)
	mux.HandleFunc("/api/document_link/", a.handleLink)
}

// StartRetry — best-effort: при старте просим документные сервисы
// переиграть их failed-события outbox. Не блокирует старт link.
func (a *API) StartRetry() {
	go func() {
		// Даём серверу и сервисам подняться, затем просим переиграть ошибки.
		time.Sleep(5 * time.Second)
		a.retryAllServices()
	}()
}

type endpointID struct {
	Endpoint string `json:"endpoint"`
	ID       int64  `json:"id"`
}

type treeInfo struct {
	Id           int64  `json:"id"`
	RootEndpoint string `json:"root_endpoint"`
	RootID       int64  `json:"root_id"`
	Name         string `json:"name"`
}

type componentResponse struct {
	Root  endpointID   `json:"root"`
	Edges []model.Link `json:"edges"`
	Tree  *treeInfo    `json:"tree"`
}
