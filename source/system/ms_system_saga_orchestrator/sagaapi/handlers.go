package sagaapi

import (
	"net/http"
	"strings"
)

func (a *API) handleSaga(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSuffix(r.URL.Path, "/") != "/api/saga" {
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	switch r.Method {
	case http.MethodPost:
		a.handleSagaPost(w, r)
	case http.MethodGet:
		a.handleSagaGet(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (a *API) handleSagaGet(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !reSagaID.MatchString(id) {
		writeError(w, http.StatusBadRequest, "Invalid id")
		return
	}
	res, err := a.result(id, nil)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleSagaPost синхронно доводит сагу до конца, но всегда пишет журнал:
// закрытый браузер не обрывает цепочку.
func (a *API) handleSagaPost(w http.ResponseWriter, r *http.Request) {
	req, err := decodeSagaRequest(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sagaID := req.SagaID
	if sagaID == "" {
		sagaID, err = newSagaID()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot generate saga_id")
			return
		}
	}
	created, err := a.beginSaga(req, sagaID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !created {
		res, err := a.result(sagaID, nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusOK, newRunner(a, req, sagaID).run(r.Context()))
}
