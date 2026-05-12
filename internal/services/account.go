package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mypicture/internal/models"
)

type AccountClient struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	HTTPClient   *http.Client
}

type accountMeResponse struct {
	User struct {
		ID          string `json:"id"`
		Email       string `json:"email"`
		DisplayName string `json:"displayName"`
		Role        string `json:"role"`
		UserType    string `json:"userType"`
		Status      string `json:"status"`
	} `json:"user"`
	ExpiresAt string `json:"expiresAt"`
}

func NewAccountClient(baseURL, clientID, clientSecret string) *AccountClient {
	return &AccountClient{
		BaseURL:      strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		ClientID:     strings.TrimSpace(clientID),
		ClientSecret: strings.TrimSpace(clientSecret),
		HTTPClient:   &http.Client{Timeout: 12 * time.Second},
	}
}

func (c *AccountClient) Enabled() bool {
	return c != nil && c.BaseURL != "" && c.ClientID != ""
}

func (c *AccountClient) Me(ctx context.Context, bearerToken string) (models.AccountUser, time.Time, error) {
	var user models.AccountUser
	if c == nil || c.BaseURL == "" {
		return user, time.Time{}, errors.New("account auth is not configured")
	}
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return user, time.Time{}, errors.New("missing account session")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/me", nil)
	if err != nil {
		return user, time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return user, time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		if msg, ok := body["error"].(string); ok && msg != "" {
			return user, time.Time{}, fmt.Errorf("account /me failed: %s", msg)
		}
		return user, time.Time{}, fmt.Errorf("account /me failed: HTTP %d", resp.StatusCode)
	}
	var payload accountMeResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return user, time.Time{}, err
	}
	user = models.AccountUser{
		ID:          payload.User.ID,
		Email:       payload.User.Email,
		DisplayName: payload.User.DisplayName,
		Role:        payload.User.Role,
		UserType:    payload.User.UserType,
		Status:      payload.User.Status,
	}
	expiresAt, _ := time.Parse(time.RFC3339, payload.ExpiresAt)
	return user, expiresAt, nil
}
