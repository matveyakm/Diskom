package sagaapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"shared/httpx"
)

// sagaResultErrorStatus: отсутствие саги — 404, всё остальное (БД, сборка
// результата) — 500, чтобы сбой инфраструктуры не маскировался под «нет саги».
func sagaResultErrorStatus(err error) int {
	if errors.Is(err, errSagaNotFound) {
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}

func (a *API) handleSaga(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSuffix(r.URL.Path, "/") != "/api/saga" {
		httpx.WriteError(w, http.StatusNotFound, "Not found")
		return
	}
	switch r.Method {
	case http.MethodPost:
		a.handleSagaPost(w, r)
	case http.MethodGet:
		a.handleSagaGet(w, r)
	default:
		httpx.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (a *API) handleSagaGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !reSagaID.MatchString(id) {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid id")
		return
	}
	res, err := a.result(id, nil)
	if err != nil {
		httpx.WriteError(w, sagaResultErrorStatus(err), err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// handleSagaPost синхронно доводит сагу до конца, но всегда пишет журнал:
// закрытый браузер не обрывает цепочку.
func (a *API) handleSagaPost(w http.ResponseWriter, r *http.Request) {
	req, err := decodeSagaRequest(w, r)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	sagaID := req.SagaID
	if sagaID == "" {
		sagaID, err = newSagaID()
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, "cannot generate saga_id")
			return
		}
	}
	created, err := a.beginSaga(req, sagaID)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !created {
		res, err := a.result(sagaID, nil)
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	// Исполняем сагу на своём контексте: r.Context() отменяется при закрытии
	// браузера/разрыве соединения, а журнал обязан дойти до терминального
	// статуса и компенсации должны выполниться независимо от клиента.
	ctx, cancel := context.WithTimeout(context.Background(), sagaExecTimeout)
	defer cancel()
	httpx.WriteJSON(w, http.StatusOK, newRunner(a, req, sagaID).run(ctx))
}
