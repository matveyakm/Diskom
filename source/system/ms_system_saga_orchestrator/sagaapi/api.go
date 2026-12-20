// Package sagaapi — HTTP-слой оркестратора Saga.
//
// Оркестратор исполняет конфиг шагов по данным (философия «поведение — в
// данных») и не знает конкретных сущностей конфигурации. Системные конвенции,
// которые он всё же разделяет (id_transaction, пара основания, шапка document,
// now()/CONCAT), перечислены в README и devlog/implementation/saga.md.
package sagaapi

import (
	"net/http"

	"shared/config"

	"gorm.io/gorm"
)

const (
	statusRunning     = "running"
	statusCompleted   = "completed"
	statusCompensated = "compensated"
	statusFailed      = "failed"

	stepPending            = "pending"
	stepDone               = "done"
	stepSkipped            = "skipped"
	stepFailed             = "failed"
	stepCompensated        = "compensated"
	stepCompensationFailed = "compensation_failed"

	// failureKindRecovery — сагу добила не шаговая ошибка, а recovery после
	// рестарта оркестратора; фронт показывает это отдельным текстом.
	failureKindRecovery = "recovery"
)

// Step — один шаг пайплайна. Те же поля, что и ProcessingStep во фронте,
// плюс compensate: откат описывается точно так же, как сам шаг.
type Step struct {
	Step          int                 `json:"Step"`
	StepLower     int                 `json:"step"`
	Method        string              `json:"method"`
	EndPoint      string              `json:"end_point"`
	Map           any                 `json:"map"`
	Fields        any                 `json:"fields"`
	Filter        any                 `json:"filter"`
	Query         map[string]any      `json:"query"`
	Merge         *bool               `json:"merge"`
	FK            []map[string]string `json:"FK"`
	Conditions    []map[string]any    `json:"conditions"`
	HideInPreview bool                `json:"hide_in_preview"`
	Compensate    *Step               `json:"compensate"`
}

func (s Step) stepNo() int {
	if s.Step != 0 {
		return s.Step
	}
	return s.StepLower
}

// FormField — описание поля формы для applyDefaults.
type FormField struct {
	Field    string `json:"field"`
	Default  any    `json:"default"`
	Readonly bool   `json:"readonly"`
}

// SagaRequest — сырой конфиг пайплайна и начальный контекст.
type SagaRequest struct {
	SagaID           string         `json:"saga_id"`
	Kind             string         `json:"kind"`
	Payload          map[string]any `json:"payload"`
	Fields           []FormField    `json:"fields"`
	Steps            []Step         `json:"steps"`
	DocumentEndpoint string         `json:"document_endpoint"`
	SystemObjectID   any            `json:"system_object_id"`
}

// StepResult — состояние шага в ответе.
type StepResult struct {
	StepNo   int    `json:"step_no"`
	Status   string `json:"status"`
	Response any    `json:"response,omitempty"`
}

// SagaResult — финальный ответ POST и содержимое GET.
type SagaResult struct {
	SagaID      string         `json:"saga_id"`
	Kind        string         `json:"kind"`
	Status      string         `json:"status"`
	Error       string         `json:"error,omitempty"`
	FailedStep  string         `json:"failed_step,omitempty"`
	FailureKind string         `json:"failure_kind,omitempty"`
	Context     map[string]any `json:"context,omitempty"`
	Steps       []StepResult   `json:"steps"`
}

// API — состояние HTTP-слоя: БД журнала саг и конфиг адресации сервисов.
type API struct {
	db     *gorm.DB
	cfg    *config.Config
	caller *stepCaller
}

func New(db *gorm.DB, cfg *config.Config) *API {
	return &API{db: db, cfg: cfg, caller: newStepCaller(cfg)}
}

func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/saga", a.handleSaga)
	mux.HandleFunc("/api/saga/", a.handleSaga)
}
