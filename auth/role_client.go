package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type roleGroupLedgerResponse struct {
	Data []roleGroupLedgerEntry `json:"data"`
}

type roleGroupLedgerEntry struct {
	ID          int64 `json:"id"`
	IDRoleGroup int64 `json:"id_role_group"`
	IDRole      int64 `json:"id_role"`
	IDEmployee  int64 `json:"id_employee"`
	Balance     int64 `json:"balance"`
}

type roleGroupDirectoryResponse struct {
	Data []roleGroupDirectoryEntry `json:"data"`
}

type roleGroupDirectoryEntry struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status int16  `json:"status"`
}

func (a *App) fetchRoleGroupLedger(ctx context.Context, employeeID int64) ([]roleGroupLedgerEntry, error) {
	params := url.Values{}
	params.Set("id_employee", strconv.FormatInt(employeeID, 10))
	params.Set("balance__gt", "0")
	params.Set("sort", "id")
	params.Set("order", "desc")
	params.Set("limit", "200")

	endpoint := strings.TrimRight(a.cfg.RoleGroupLedgerURL, "/") + "/api/role_group_data_ledger"
	var result roleGroupLedgerResponse
	if err := a.queryJSON(ctx, endpoint, params, &result); err != nil {
		return nil, err
	}
	return result.Data, nil
}

func (a *App) fetchRoleGroupDirectory(ctx context.Context, ids []int64) (map[int64]string, error) {
	names := make(map[int64]string, len(ids))
	if strings.TrimSpace(a.cfg.RoleGroupDirectoryURL) == "" || len(ids) == 0 {
		return names, nil
	}

	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, strconv.FormatInt(id, 10))
	}
	params := url.Values{}
	params.Set("ids", strings.Join(values, ","))
	params.Set("status", "1")
	params.Set("limit", "200")

	endpoint := strings.TrimRight(a.cfg.RoleGroupDirectoryURL, "/") + "/api/role_group_directory"
	var result roleGroupDirectoryResponse
	if err := a.queryJSON(ctx, endpoint, params, &result); err != nil {
		return names, err
	}
	for _, entry := range result.Data {
		if entry.Status != 1 || entry.ID <= 0 {
			continue
		}
		if name := strings.TrimSpace(entry.Name); name != "" {
			names[entry.ID] = name
		}
	}
	return names, nil
}

func (a *App) queryJSON(ctx context.Context, endpoint string, params url.Values, result any) error {
	u, err := url.Parse(endpoint)
	if err != nil {
		return fmt.Errorf("parse URL %q: %w", endpoint, err)
	}
	q := u.Query()
	for key, values := range params {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	u.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "discom-forward-auth/1.0")

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s returned HTTP %d: %s", endpoint, resp.StatusCode, truncateString(string(body), 300))
	}
	if err := json.Unmarshal(body, result); err != nil {
		return fmt.Errorf("decode %s response: %w: %s", endpoint, err, truncateString(string(body), 300))
	}
	return nil
}

func truncateString(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "..."
}
