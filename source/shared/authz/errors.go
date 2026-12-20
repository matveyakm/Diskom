package authz

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
)

var (
	errMissingIdentity = errors.New("missing forwarded identity")
	errEmployeeDenied  = errors.New("employee has no access")
)

type Error struct {
	Status int
	Err    error
}

var errForbidden = &Error{Status: http.StatusForbidden, Err: errors.New("forbidden")}

func (e *Error) Error() string { return e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	message := "authorization failed"

	var authzErr *Error
	if errors.As(err, &authzErr) {
		status = authzErr.Status
		switch authzErr.Status {
		case http.StatusUnauthorized:
			message = "unauthorized"
		case http.StatusForbidden:
			message = "forbidden"
		case http.StatusServiceUnavailable:
			message = "authorization unavailable"
		}
	}
	if status == http.StatusServiceUnavailable {
		log.Printf("authz: %v", err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
