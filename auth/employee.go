package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errEmployeeNotFound = errors.New("employee not found")

type employeeDirectoryResponse struct {
	Data []employeeDirectoryEntry `json:"data"`
}

type employeeDirectoryEntry struct {
	ID      int64  `json:"id"`
	DNumber string `json:"dnumber"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Status  int16  `json:"status"`
	VKID    string `json:"vk_id"`
}

func (a *App) lookupEmployeeByVKID(ctx context.Context, vkID string) (employeeDirectoryEntry, error) {
	vkID = strings.TrimSpace(vkID)
	if vkID == "" {
		return employeeDirectoryEntry{}, fmt.Errorf("VK ID is empty")
	}

	params := url.Values{}
	params.Set("vk_id", vkID)
	params.Set("limit", "2")
	data, err := a.queryEmployeeDirectory(ctx, params)
	if err != nil {
		return employeeDirectoryEntry{}, err
	}

	switch len(data) {
	case 0:
		return employeeDirectoryEntry{}, errEmployeeNotFound
	case 1:
	default:
		return employeeDirectoryEntry{}, fmt.Errorf("vk_id %s matched %d employees", vkID, len(data))
	}

	entry := data[0]
	if entry.ID <= 0 {
		return employeeDirectoryEntry{}, fmt.Errorf("employee directory returned invalid id %d", entry.ID)
	}
	if strings.TrimSpace(entry.VKID) != vkID {
		return employeeDirectoryEntry{}, fmt.Errorf("employee directory returned vk_id %q for %q", entry.VKID, vkID)
	}
	if entry.Status != 1 {
		return employeeDirectoryEntry{}, fmt.Errorf("employee %d has status %d", entry.ID, entry.Status)
	}
	return entry, nil
}

func (a *App) lookupEmployeeByEmail(ctx context.Context, email string) (employeeDirectoryEntry, error) {
	email = normalizeEmail(email)
	if !validEmail(email) {
		return employeeDirectoryEntry{}, fmt.Errorf("invalid email")
	}

	params := url.Values{}
	params.Set("e_mail__like", email)
	params.Set("limit", "100")
	data, err := a.queryEmployeeDirectory(ctx, params)
	if err != nil {
		return employeeDirectoryEntry{}, err
	}

	matches := make([]employeeDirectoryEntry, 0, 1)
	for _, entry := range data {
		if strings.EqualFold(strings.TrimSpace(entry.Email), email) {
			matches = append(matches, entry)
		}
	}

	switch len(matches) {
	case 0:
		return employeeDirectoryEntry{}, errEmployeeNotFound
	case 1:
	default:
		return employeeDirectoryEntry{}, fmt.Errorf("email %s matched %d employees", email, len(matches))
	}

	entry := matches[0]
	if entry.ID <= 0 {
		return employeeDirectoryEntry{}, fmt.Errorf("employee directory returned invalid id %d", entry.ID)
	}
	if entry.Status != 1 {
		return employeeDirectoryEntry{}, fmt.Errorf("employee %d has status %d", entry.ID, entry.Status)
	}
	return entry, nil
}

func (a *App) queryEmployeeDirectory(ctx context.Context, params url.Values) ([]employeeDirectoryEntry, error) {
	endpoint := strings.TrimRight(a.cfg.EmployeeDirectoryURL, "/") + "/api/employee_directory"
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse employee directory URL: %w", err)
	}

	q := u.Query()
	for key, values := range params {
		for _, value := range values {
			q.Add(key, value)
		}
	}
	q.Set("status", "1")
	u.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "discom-forward-auth/1.0")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("employee directory returned HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}

	var result employeeDirectoryResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decode employee directory response: %w: %s", err, truncate(string(body), 300))
	}
	return result.Data, nil
}

func (a *App) linkVKUser(ctx context.Context, u *User) error {
	if u == nil || strings.TrimSpace(u.VKID) == "" {
		return fmt.Errorf("VK user has no VK ID")
	}

	entry, err := a.lookupEmployeeByVKID(ctx, u.VKID)
	if err != nil {
		return err
	}

	u.EmployeeID = entry.ID
	if name := strings.TrimSpace(entry.Name); name != "" {
		u.Name = name
	} else {
		log.Printf("employee %d has an empty name; keeping VK name for vk_id %s", entry.ID, u.VKID)
	}
	return nil
}
