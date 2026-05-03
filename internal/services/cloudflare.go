package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"mypicture/internal/models"
)

type CloudflareClient struct {
	HTTPClient *http.Client
}

type cfResponse struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Messages []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"messages"`
	Result json.RawMessage `json:"result"`
}

func NewCloudflareClient() *CloudflareClient {
	return &CloudflareClient{HTTPClient: &http.Client{Timeout: 20 * time.Second}}
}

func (c *CloudflareClient) doJSON(ctx context.Context, method, endpoint, token string, in any, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "mypicture-backend/17.0 (+https://pic.js.gripe)")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("cloudflare api status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("invalid cloudflare api response: %w", err)
		}
	}
	return nil
}

func cfErrString(r cfResponse) string {
	parts := make([]string, 0, len(r.Errors)+len(r.Messages))
	for _, e := range r.Errors {
		parts = append(parts, strings.TrimSpace(e.Message))
	}
	for _, e := range r.Messages {
		if strings.TrimSpace(e.Message) != "" {
			parts = append(parts, strings.TrimSpace(e.Message))
		}
	}
	if len(parts) == 0 {
		return "unknown Cloudflare API error"
	}
	return strings.Join(parts, "; ")
}

func (c *CloudflareClient) TestPurge(ctx context.Context, cfg models.CloudflareSettings) error {
	if strings.TrimSpace(cfg.ZoneID) == "" || strings.TrimSpace(cfg.APIToken) == "" || strings.TrimSpace(cfg.Host) == "" {
		return fmt.Errorf("zone id、api token、host 不能为空")
	}
	endpoint := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/purge_cache", strings.TrimSpace(cfg.ZoneID))
	payload := map[string]any{
		"files": []string{fmt.Sprintf("https://%s/__cf_cache_test__/%d", strings.TrimSpace(cfg.Host), time.Now().UnixNano())},
	}
	var out cfResponse
	if err := c.doJSON(ctx, http.MethodPost, endpoint, cfg.APIToken, payload, &out); err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf(cfErrString(out))
	}
	return nil
}

func (c *CloudflareClient) PurgeURL(ctx context.Context, cfg models.CloudflareSettings, fileURL string) error {
	if !cfg.PurgeEnabled {
		return nil
	}
	endpoint := fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/purge_cache", strings.TrimSpace(cfg.ZoneID))
	payload := map[string]any{
		"files": []string{strings.TrimSpace(fileURL)},
	}
	var out cfResponse
	if err := c.doJSON(ctx, http.MethodPost, endpoint, cfg.APIToken, payload, &out); err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf(cfErrString(out))
	}
	return nil
}
