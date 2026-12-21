package linkapi

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"shared/httpx"

	"ms_system_document_link/model"
)

func (a *API) handleLink(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/api/document_link/batch":
		a.handleBatch(w, r)
	case path == "/api/document_link/component":
		a.handleComponent(w, r)
	case path == "/api/document_link/tree":
		a.handleTree(w, r)
	case path == "/api/document_link":
		switch r.Method {
		case http.MethodGet:
			a.handleList(w, r)
		case http.MethodPost:
			a.handleUpsert(w, r)
		case http.MethodDelete:
			a.handleDelete(w, r)
		default:
			httpx.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		}
	default:
		httpx.WriteError(w, http.StatusNotFound, "Not found")
	}
}

func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	parentEndpoint := strings.TrimSpace(q.Get("parent_endpoint"))
	childEndpoint := strings.TrimSpace(q.Get("child_endpoint"))

	var links []model.Link
	var err error
	switch {
	case parentEndpoint != "":
		parentID, ok := parseID(q.Get("parent_id"))
		if !ok {
			httpx.WriteError(w, http.StatusBadRequest, "Invalid parent_id")
			return
		}
		if err = validateEndpoint(parentEndpoint); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = a.db.Where(
			"parent_endpoint = ? AND parent_id = ?",
			parentEndpoint, parentID,
		).Order("child_endpoint, child_id").Find(&links).Error
	case childEndpoint != "":
		childID, ok := parseID(q.Get("child_id"))
		if !ok {
			httpx.WriteError(w, http.StatusBadRequest, "Invalid child_id")
			return
		}
		if err = validateEndpoint(childEndpoint); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		err = a.db.Where(
			"child_endpoint = ? AND child_id = ?",
			childEndpoint, childID,
		).Find(&links).Error
	default:
		httpx.WriteError(w, http.StatusBadRequest, "parent_endpoint or child_endpoint is required")
		return
	}
	if err != nil {
		log.Printf("list links: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to list links")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": links})
}

func (a *API) handleUpsert(w http.ResponseWriter, r *http.Request) {
	link, err := decodeLink(w, r)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.upsert(&link); err != nil {
		log.Printf("upsert link: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to save link")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, link)
}

func (a *API) handleBatch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var links []model.Link
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	if err := decoder.Decode(&links); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	if len(links) > 500 {
		httpx.WriteError(w, http.StatusBadRequest, "Too many links in batch")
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
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"saved": saved, "failed": failed})
}

func (a *API) handleDelete(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	childEndpoint := strings.TrimSpace(q.Get("child_endpoint"))
	childID, ok := parseID(q.Get("child_id"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid child_id")
		return
	}
	if err := validateEndpoint(childEndpoint); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := a.db.Where(
		"child_endpoint = ? AND child_id = ?",
		childEndpoint, childID,
	).Delete(&model.Link{}).Error; err != nil {
		log.Printf("delete link: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to delete link")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleComponent(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	q := r.URL.Query()
	endpoint := strings.TrimSpace(q.Get("endpoint"))
	if err := validateEndpoint(endpoint); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, ok := parseID(q.Get("id"))
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid id")
		return
	}

	root, err := a.findRoot(endpoint, id)
	if err != nil {
		log.Printf("find root: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to find root")
		return
	}
	edges, err := a.findDescendants(root)
	if err != nil {
		log.Printf("find descendants: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to load component")
		return
	}

	// Имя дерева — необязательное украшение: если таблицы/строки нет,
	// компонента всё равно должна отдаться (фронт покажет фолбэк).
	var tree *treeInfo
	if found, treeErr := a.findTree(root); treeErr != nil {
		log.Printf("find tree: %v", treeErr)
	} else if found != nil {
		tree = &treeInfo{
			Id:           found.Id,
			RootEndpoint: found.RootEndpoint,
			RootID:       found.RootID,
			Name:         found.Name,
		}
	}

	httpx.WriteJSON(w, http.StatusOK, componentResponse{Root: root, Edges: edges, Tree: tree})
}

func (a *API) handleTree(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.handleTreeList(w, r)
	case http.MethodPut:
		a.handleTreeUpsert(w, r)
	default:
		httpx.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
	}
}

func (a *API) handleTreeList(w http.ResponseWriter, r *http.Request) {
	trees := make([]model.Tree, 0)
	if err := a.db.Order("name, root_endpoint, root_id").Find(&trees).Error; err != nil {
		log.Printf("list trees: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to list trees")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": trees})
}

func (a *API) handleTreeUpsert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
		ID       int64  `json:"id"`
		Name     string `json:"name"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	body.Endpoint = strings.TrimSpace(body.Endpoint)
	if err := validateEndpoint(body.Endpoint); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.ID <= 0 {
		httpx.WriteError(w, http.StatusBadRequest, "Invalid id")
		return
	}
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > 255 {
		httpx.WriteError(w, http.StatusBadRequest, "Tree name is too long")
		return
	}

	// Имя можно ставить с любого узла: корень дерева считаем тем же CTE,
	// что и компонента, поэтому фронту не нужно знать корень заранее.
	root, err := a.findRoot(body.Endpoint, body.ID)
	if err != nil {
		log.Printf("tree: find root: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to find root")
		return
	}
	tree, err := a.saveTree(root, name)
	if err != nil {
		log.Printf("tree: save: %v", err)
		httpx.WriteError(w, http.StatusInternalServerError, "Failed to save tree")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, tree)
}
