package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ms_document_link/model"
	"shared/config"
	"shared/sys"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	reEndpoint = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)
)

type api struct {
	db *gorm.DB
}

type endpointID struct {
	Endpoint string `json:"endpoint"`
	ID       int64  `json:"id"`
}

type componentResponse struct {
	Root  endpointID   `json:"root"`
	Edges []model.Link `json:"edges"`
}

func main() {
	cfg, err := config.InitConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		cfg.DB.Host, cfg.DB.Port, cfg.DB.User, cfg.DB.Password, cfg.DB.Name,
	)
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("db connect: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("db pool: %v", err)
	}
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	a := &api{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Service is running"))
	})
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	})
	mux.HandleFunc("/api/document_link", a.handleLink)
	mux.HandleFunc("/api/document_link/", a.handleLink)

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("document_link listening on :%d", cfg.Server.Port)
	go func() {
		// Даём серверу и сервисам подняться, затем просим переиграть ошибки.
		time.Sleep(5 * time.Second)
		retryAllServices(cfg)
	}()
	sys.CreateSysHandlers(server)
}

type menuItem struct {
	Ref     string `json:"ref"`
	IsGroup bool   `json:"is_group"`
	IDGroup int    `json:"id_group"`
	Status  int    `json:"status"`
}

type menuPage struct {
	Data       []menuItem `json:"data"`
	Pagination struct {
		HasNext bool `json:"has_next"`
	} `json:"pagination"`
}

// retryAllServices — best-effort: просим каждый документный сервис
// переиграть его failed-события outbox. Не блокирует старт link.
func retryAllServices(cfg *config.Config) {
	base := strings.TrimRight(strings.TrimSpace(cfg.Server.SystemObjectURL), "/")
	template := strings.TrimSpace(cfg.Server.ServiceURLTemplate)
	token := strings.TrimSpace(cfg.Server.InternalRetryToken)
	if base == "" || template == "" || token == "" {
		log.Printf("[link-retry] skipped: SYSTEM_OBJECT_URL/SERVICE_URL_TEMPLATE/INTERNAL_RETRY_TOKEN not set")
		return
	}

	var refs []string
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		refs, err = fetchDocumentRefs(base)
		if err == nil {
			break
		}
		log.Printf("[link-retry] menu attempt %d: %v", attempt, err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Printf("[link-retry] menu unavailable: %v", err)
		return
	}
	if len(refs) == 0 {
		log.Printf("[link-retry] no document services")
		return
	}

	concurrency := cfg.Server.RetryConcurrency
	if concurrency < 1 {
		concurrency = 10
	}
	client := &http.Client{Timeout: 5 * time.Second}
	pending := refs

	// Два прохода: второй — для сервисов, которые ещё не успели подняться.
	for pass := 1; pass <= 2 && len(pending) > 0; pass++ {
		if pass > 1 {
			time.Sleep(10 * time.Second)
		}
		sem := make(chan struct{}, concurrency)
		var wg sync.WaitGroup
		var mu sync.Mutex
		ok, failed := 0, 0
		requeued := int64(0)
		failedRefs := make([]string, 0)

		for _, ref := range pending {
			ref := ref
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				n, retryErr := retryService(client, template, token, ref)
				mu.Lock()
				defer mu.Unlock()
				if retryErr != nil {
					log.Printf("[link-retry] %s: %v", ref, retryErr)
					failed++
					failedRefs = append(failedRefs, ref)
					return
				}
				ok++
				requeued += n
			}()
		}
		wg.Wait()
		log.Printf("[link-retry] pass=%d services=%d ok=%d failed=%d requeued=%d",
			pass, len(pending), ok, failed, requeued)
		pending = failedRefs
	}
}

func retryService(client *http.Client, template, token, ref string) (int64, error) {
	svc := strings.TrimRight(strings.ReplaceAll(template, "{ref}", ref), "/")
	req, err := http.NewRequest(http.MethodPost, svc+"/internal/outbox/retry", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Internal-Token", token)

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var body struct {
		Requeued int64 `json:"requeued"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&body); err != nil {
		return 0, fmt.Errorf("invalid response: %w", err)
	}
	return body.Requeued, nil
}

func fetchDocumentRefs(base string) ([]string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	seen := make(map[string]bool)
	refs := make([]string, 0)
	for page := 1; page <= 100; page++ {
		url := fmt.Sprintf("%s/api/system_object_directory?limit=100&page=%d", base, page)
		resp, err := client.Get(url)
		if err != nil {
			return nil, err
		}
		var body menuPage
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("system_object status %d", resp.StatusCode)
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		for _, item := range body.Data {
			if item.IsGroup || item.Status == 0 || item.Ref == "" || item.Ref == "#" {
				continue
			}
			if item.IDGroup != 2 && item.IDGroup != 3 {
				continue
			}
			if seen[item.Ref] {
				continue
			}
			seen[item.Ref] = true
			refs = append(refs, item.Ref)
		}
		if !body.Pagination.HasNext || len(body.Data) == 0 {
			break
		}
	}
	return refs, nil
}

func (a *api) handleLink(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/api/document_link/batch":
		a.handleBatch(w, r)
	case path == "/api/document_link/component":
		a.handleComponent(w, r)
	case path == "/api/document_link":
		switch r.Method {
		case http.MethodGet:
			a.handleList(w, r)
		case http.MethodPost:
			a.handleUpsert(w, r)
		case http.MethodDelete:
			a.handleDelete(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		}
	default:
		writeError(w, http.StatusNotFound, "Not found")
	}
}

func (a *api) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	parentEndpoint := strings.TrimSpace(q.Get("parent_endpoint"))
	childEndpoint := strings.TrimSpace(q.Get("child_endpoint"))

	var links []model.Link
	var err error
	switch {
	case parentEndpoint != "":
		parentID, ok := parseID(q.Get("parent_id"))
		if !ok {
			writeError(w, http.StatusBadRequest, "Invalid parent_id")
			return
		}
		if err = validateEndpoint(parentEndpoint); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = a.db.Where(
			"parent_endpoint = ? AND parent_id = ?",
			parentEndpoint, parentID,
		).Order("child_endpoint, child_id").Find(&links).Error
	case childEndpoint != "":
		childID, ok := parseID(q.Get("child_id"))
		if !ok {
			writeError(w, http.StatusBadRequest, "Invalid child_id")
			return
		}
		if err = validateEndpoint(childEndpoint); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = a.db.Where(
			"child_endpoint = ? AND child_id = ?",
			childEndpoint, childID,
		).Find(&links).Error
	default:
		writeError(w, http.StatusBadRequest, "parent_endpoint or child_endpoint is required")
		return
	}
	if err != nil {
		log.Printf("list links: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to list links")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": links})
}

func (a *api) handleUpsert(w http.ResponseWriter, r *http.Request) {
	link, err := decodeLink(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.upsert(&link); err != nil {
		log.Printf("upsert link: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to save link")
		return
	}
	writeJSON(w, http.StatusCreated, link)
}

func (a *api) handleBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var links []model.Link
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	if err := decoder.Decode(&links); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if len(links) > 500 {
		writeError(w, http.StatusBadRequest, "Too many links in batch")
		return
	}

	saved := 0
	failed := make([]string, 0)
	for i := range links {
		if err := a.upsert(&links[i]); err != nil {
			log.Printf("batch link %d: %v", i, err)
			failed = append(failed, fmt.Sprintf("%d: %v", i, err))
			continue
		}
		saved++
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": saved, "failed": failed})
}

func (a *api) handleDelete(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	childEndpoint := strings.TrimSpace(q.Get("child_endpoint"))
	childID, ok := parseID(q.Get("child_id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid child_id")
		return
	}
	if err := validateEndpoint(childEndpoint); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.db.Where(
		"child_endpoint = ? AND child_id = ?",
		childEndpoint, childID,
	).Delete(&model.Link{}).Error; err != nil {
		log.Printf("delete link: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to delete link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleComponent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	q := r.URL.Query()
	endpoint := strings.TrimSpace(q.Get("endpoint"))
	if err := validateEndpoint(endpoint); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, ok := parseID(q.Get("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid id")
		return
	}

	root, err := a.findRoot(endpoint, id)
	if err != nil {
		log.Printf("find root: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to find root")
		return
	}
	edges, err := a.findDescendants(root)
	if err != nil {
		log.Printf("find descendants: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to load component")
		return
	}
	writeJSON(w, http.StatusOK, componentResponse{Root: root, Edges: edges})
}

func (a *api) findRoot(endpoint string, id int64) (endpointID, error) {
	var row struct {
		ParentEndpoint string `gorm:"column:parent_endpoint"`
		ParentID       int64  `gorm:"column:parent_id"`
	}
	err := a.db.Raw(`
		WITH RECURSIVE up AS (
			SELECT parent_endpoint, parent_id, child_endpoint, child_id
			FROM document_link
			WHERE child_endpoint = ? AND child_id = ?
			UNION
			SELECT l.parent_endpoint, l.parent_id, l.child_endpoint, l.child_id
			FROM document_link l
			JOIN up u
			  ON l.child_endpoint = u.parent_endpoint
			 AND l.child_id = u.parent_id
		)
		SELECT parent_endpoint, parent_id
		FROM up
		WHERE NOT EXISTS (
			SELECT 1 FROM document_link l2
			WHERE l2.child_endpoint = up.parent_endpoint
			  AND l2.child_id = up.parent_id
		)
		LIMIT 1
	`, endpoint, id).Scan(&row).Error
	if err != nil {
		return endpointID{}, err
	}
	if row.ParentEndpoint == "" {
		return endpointID{Endpoint: endpoint, ID: id}, nil
	}
	return endpointID{Endpoint: row.ParentEndpoint, ID: row.ParentID}, nil
}

func (a *api) findDescendants(root endpointID) ([]model.Link, error) {
	edges := make([]model.Link, 0)
	err := a.db.Raw(`
		WITH RECURSIVE down AS (
			SELECT id, parent_endpoint, parent_id, child_endpoint, child_id,
			       created_at, id_user
			FROM document_link
			WHERE parent_endpoint = ? AND parent_id = ?
			UNION
			SELECT l.id, l.parent_endpoint, l.parent_id, l.child_endpoint, l.child_id,
			       l.created_at, l.id_user
			FROM document_link l
			JOIN down d
			  ON l.parent_endpoint = d.child_endpoint
			 AND l.parent_id = d.child_id
		)
		SELECT id, parent_endpoint, parent_id, child_endpoint, child_id,
		       created_at, id_user
		FROM down
	`, root.Endpoint, root.ID).Scan(&edges).Error
	return edges, err
}

func (a *api) upsert(link *model.Link) error {
	if err := normalizeLink(link); err != nil {
		return err
	}

	return a.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "child_endpoint"},
			{Name: "child_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"parent_endpoint", "parent_id", "id_user",
		}),
	}).Create(link).Error
}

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

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
