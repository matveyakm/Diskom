// Package httpx — общие HTTP-хелперы для технических сервисов (link, saga).
// Формат ошибок единый: {"error": "..."} (как в shared/controller).
package httpx

import (
	"encoding/json"
	"net/http"
)

// WriteJSON пишет JSON-ответ с указанным статусом.
func WriteJSON(w http.ResponseWriter, statusCode int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(value)
}

// WriteError пишет ошибку в едином формате {"error": message}.
func WriteError(w http.ResponseWriter, statusCode int, message string) {
	WriteJSON(w, statusCode, map[string]string{"error": message})
}
