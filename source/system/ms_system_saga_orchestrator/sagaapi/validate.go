package sagaapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

var (
	// reRef — имя сервиса (первый сегмент end_point), без путей.
	reRef = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
	// reEndpoint — end_point шага: файловые роуты ходят как "<ref>/files"
	// (shared/app регистрирует /api/<ref>/files), поэтому один сегмент пути
	// разрешён. Больше одного сегмента и мусор в пути — запрещены.
	reEndpoint = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}(/[A-Za-z][A-Za-z0-9_]{0,63})?$`)
	reSagaID   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

const (
	maxSteps    = 64
	maxSagaBody = 256 << 10
)

var allowedMethods = map[string]bool{
	"get": true, "post": true, "put": true, "delete": true,
}

func decodeSagaRequest(w http.ResponseWriter, r *http.Request) (SagaRequest, error) {
	var req SagaRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSagaBody))
	if err := dec.Decode(&req); err != nil {
		return req, errors.New("Invalid request body")
	}
	return req, validateSagaRequest(&req)
}

func newSagaID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// validateSagaRequest — fail-closed на своём синтаксисе конфига.
func validateSagaRequest(req *SagaRequest) error {
	req.Kind = strings.TrimSpace(req.Kind)
	if !reRef.MatchString(req.Kind) {
		return errors.New("invalid kind")
	}
	if req.SagaID != "" && !reSagaID.MatchString(req.SagaID) {
		return errors.New("invalid saga_id")
	}
	if len(req.Steps) == 0 {
		return errors.New("no steps")
	}
	if len(req.Steps) > maxSteps {
		return fmt.Errorf("too many steps (max %d)", maxSteps)
	}
	if req.DocumentEndpoint != "" && !reRef.MatchString(req.DocumentEndpoint) {
		return errors.New("invalid document_endpoint")
	}
	seenSteps := make(map[int]bool, len(req.Steps))
	postEndpoints := make(map[string]bool)
	for i := range req.Steps {
		s := &req.Steps[i]
		no := s.stepNo()
		if no <= 0 {
			return fmt.Errorf("step %d: invalid step number", i+1)
		}
		if seenSteps[no] {
			return fmt.Errorf("duplicate step number %d", no)
		}
		seenSteps[no] = true
		s.Method = strings.ToLower(strings.TrimSpace(s.Method))
		if s.Method == "" {
			s.Method = "get"
		}
		if !allowedMethods[s.Method] {
			return fmt.Errorf("step %d: invalid method", i+1)
		}
		s.EndPoint = strings.TrimSpace(s.EndPoint)
		if !reEndpoint.MatchString(s.EndPoint) {
			return fmt.Errorf("step %d: invalid end_point", i+1)
		}
		if err := validateCompensate(s.Compensate); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		if s.Method == "post" {
			// Ключ идемпотентности один на сагу (id_transaction = saga_id):
			// два POST в один endpoint означали бы «повтор» вместо новой строки.
			if postEndpoints[s.EndPoint] {
				return fmt.Errorf("step %d: duplicate POST end_point %s", i+1, s.EndPoint)
			}
			postEndpoints[s.EndPoint] = true
		}
	}
	return nil
}

func validateCompensate(c *Step) error {
	if c == nil {
		return nil
	}
	if c.Compensate != nil {
		return errors.New("nested compensate is not allowed")
	}
	c.Method = strings.ToLower(strings.TrimSpace(c.Method))
	if c.Method == "" {
		c.Method = "get"
	}
	if !allowedMethods[c.Method] {
		return errors.New("compensate: invalid method")
	}
	c.EndPoint = strings.TrimSpace(c.EndPoint)
	if !reEndpoint.MatchString(c.EndPoint) {
		return errors.New("compensate: invalid end_point")
	}
	return nil
}
