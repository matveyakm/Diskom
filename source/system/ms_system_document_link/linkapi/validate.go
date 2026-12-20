package linkapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"ms_system_document_link/model"
)

var (
	reEndpoint = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
)

func decodeLink(w http.ResponseWriter, r *http.Request) (model.Link, error) {
	var link model.Link
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&link); err != nil {
		return link, errors.New("Invalid request body")
	}
	return link, normalizeLink(&link)
}

func normalizeLink(link *model.Link) error {
	link.ParentEndpoint = strings.TrimSpace(link.ParentEndpoint)
	link.ChildEndpoint = strings.TrimSpace(link.ChildEndpoint)
	if link.ParentID <= 0 || link.ChildID <= 0 {
		return errors.New("parent_id and child_id must be positive")
	}
	if err := validateEndpoint(link.ParentEndpoint); err != nil {
		return fmt.Errorf("parent_endpoint: %w", err)
	}
	if err := validateEndpoint(link.ChildEndpoint); err != nil {
		return fmt.Errorf("child_endpoint: %w", err)
	}
	if link.ParentEndpoint == link.ChildEndpoint && link.ParentID == link.ChildID {
		return errors.New("document cannot be its own parent")
	}
	return nil
}

func validateEndpoint(endpoint string) error {
	if !reEndpoint.MatchString(endpoint) {
		return errors.New("invalid endpoint")
	}
	return nil
}

func parseID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
