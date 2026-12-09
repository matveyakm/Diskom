package sagaapi

import "net/http"

// handleNotImplemented — честная заглушка фазы А: контракт POST/GET /api/saga
// зафиксирован, реализация — в фазе Б.
func (a *API) handleNotImplemented(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	_, _ = w.Write([]byte(`{"error":"saga api is not implemented yet (phase B)"}`))
}
