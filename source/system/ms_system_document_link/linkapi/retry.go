package linkapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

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
func (a *API) retryAllServices() {
	base := strings.TrimRight(strings.TrimSpace(a.cfg.Server.SystemObjectURL), "/")
	template := strings.TrimSpace(a.cfg.Server.ServiceURLTemplate)
	token := strings.TrimSpace(a.cfg.Server.InternalRetryToken)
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

	concurrency := a.cfg.Server.RetryConcurrency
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
