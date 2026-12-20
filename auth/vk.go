package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type vkTokenResponse struct {
	AccessToken      string     `json:"access_token"`
	RefreshToken     string     `json:"refresh_token"`
	IDToken          string     `json:"id_token"`
	UserID           flexString `json:"user_id"`
	ExpiresIn        int        `json:"expires_in"`
	Error            string     `json:"error"`
	ErrorDescription string     `json:"error_description"`
}

type vkUserInfoResponse struct {
	User struct {
		UserID    flexString `json:"user_id"`
		FirstName string     `json:"first_name"`
		LastName  string     `json:"last_name"`
		Email     string     `json:"email"`
		Avatar    string     `json:"avatar"`
	} `json:"user"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	*f = flexString(trimmed)
	return nil
}

func (a *App) vkLoginURL(state, challenge string) string {
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", a.cfg.VK.ClientID)
	q.Set("redirect_uri", a.cfg.VK.RedirectURI)
	q.Set("scope", a.cfg.VK.Scope)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return a.cfg.VK.AuthURL + "?" + q.Encode()
}

func (a *App) exchangeVKCode(ctx context.Context, code, deviceID, verifier string) (string, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("device_id", deviceID)
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", a.cfg.VK.RedirectURI)
	form.Set("client_id", a.cfg.VK.ClientID)
	if a.cfg.VK.ClientSecret != "" {
		form.Set("client_secret", a.cfg.VK.ClientSecret)
	}
	if a.cfg.VK.ServiceToken != "" {
		form.Set("service_token", a.cfg.VK.ServiceToken)
	}

	var token vkTokenResponse
	if err := a.postForm(ctx, a.cfg.VK.TokenURL, form, &token); err != nil {
		return "", err
	}
	if token.Error != "" {
		return "", fmt.Errorf("VK token endpoint: %s (%s)", token.Error, token.ErrorDescription)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("VK token endpoint returned an empty access_token")
	}
	return token.AccessToken, nil
}

func (a *App) fetchVKUser(ctx context.Context, accessToken string) (User, error) {
	form := url.Values{}
	form.Set("access_token", accessToken)
	form.Set("client_id", a.cfg.VK.ClientID)

	var info vkUserInfoResponse
	if err := a.postForm(ctx, a.cfg.VK.UserInfoURL, form, &info); err != nil {
		return User{}, err
	}
	if info.Error != "" {
		return User{}, fmt.Errorf("VK user_info endpoint: %s (%s)", info.Error, info.ErrorDescription)
	}
	if info.User.UserID == "" {
		return User{}, fmt.Errorf("VK user_info endpoint returned an empty user_id")
	}

	vkID := string(info.User.UserID)
	name := strings.TrimSpace(info.User.FirstName + " " + info.User.LastName)
	if name == "" {
		name = "Пользователь VK"
	}
	return User{
		ID:     "vk:" + vkID,
		VKID:   vkID,
		Name:   name,
		Email:  strings.TrimSpace(info.User.Email),
		Avatar: strings.TrimSpace(info.User.Avatar),
	}, nil
}

func (a *App) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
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
		return fmt.Errorf("%s returned HTTP %d: %s", endpoint, resp.StatusCode, truncate(string(body), 300))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s response: %w: %s", endpoint, err, truncate(string(body), 300))
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
