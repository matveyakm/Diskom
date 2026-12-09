// Package sagaapi — HTTP-слой оркестратора Saga.
//
// Каркас (фаза А): здесь только связка состояния. Журнал, интерпретатор
// пайплайна и компенсации появляются в фазе Б.
package sagaapi

import (
	"net/http"

	"shared/config"

	"gorm.io/gorm"
)

// API — состояние HTTP-слоя: БД журнала саг и конфиг адресации сервисов.
type API struct {
	db  *gorm.DB
	cfg *config.Config
}

func New(db *gorm.DB, cfg *config.Config) *API {
	return &API{db: db, cfg: cfg}
}

// RegisterRoutes вешает API на /api/saga*. Пока заглушка 501.
func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/saga", a.handleNotImplemented)
	mux.HandleFunc("/api/saga/", a.handleNotImplemented)
}
