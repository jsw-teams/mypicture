package account

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type Config struct {
	BaseURL string `json:"base_url" yaml:"base_url"`
	Enabled bool   `json:"enabled" yaml:"enabled"`
}

type User struct {
	ID                 string         `json:"id"`
	Email              string         `json:"email"`
	DisplayName        string         `json:"displayName"`
	Status             string         `json:"status"`
	Role               string         `json:"role"`
	MustChangePassword bool           `json:"mustChangePassword"`
	Metadata           map[string]any `json:"metadata"`
}

type MeResponse struct {
	User User `json:"user"`
}

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(cfg Config) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://gateway.js.gripe/api/v1/myaccount"
	}
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

func (c *Client) Me(ctx context.Context, token string) (User, error) {
	var zero User
	token = strings.TrimSpace(token)
	if token == "" {
		return zero, fmt.Errorf("missing account token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/me", nil)
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("account service returned %d", resp.StatusCode)
	}

	var out MeResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return zero, err
	}
	if strings.TrimSpace(out.User.ID) == "" {
		return zero, fmt.Errorf("account response missing user id")
	}
	return out.User, nil
}

func BearerToken(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(value, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(value, "Bearer "))
}
