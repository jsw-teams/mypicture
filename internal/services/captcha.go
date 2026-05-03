package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mypicture/internal/models"
)

type CaptchaService struct {
	HTTPClient *http.Client
}

func NewCaptchaService() *CaptchaService {
	return &CaptchaService{
		HTTPClient: &http.Client{Timeout: 15 * time.Second},
	}
}

type CaptchaPublicConfig struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	SiteKey  string `json:"site_key"`
}

func (s *CaptchaService) PublicConfig(cfg models.CaptchaSettings) CaptchaPublicConfig {
	return CaptchaPublicConfig{
		Enabled:  cfg.Enabled && strings.TrimSpace(cfg.SiteKey) != "",
		Provider: cfg.Provider,
		SiteKey:  cfg.SiteKey,
	}
}

func (s *CaptchaService) Verify(ctx context.Context, cfg models.CaptchaSettings, token, remoteIP string) error {
	if !cfg.Enabled {
		return nil
	}
	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("缺少验证码令牌")
	}
	var endpoint string
	switch cfg.Provider {
	case "turnstile":
		endpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	case "recaptcha":
		endpoint = "https://www.google.com/recaptcha/api/siteverify"
	case "hcaptcha":
		endpoint = "https://api.hcaptcha.com/siteverify"
	default:
		return fmt.Errorf("不支持的验证码提供商")
	}
	form := url.Values{}
	form.Set("secret", cfg.SecretKey)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("验证码响应解析失败: %w", err)
	}
	if !out.Success {
		return fmt.Errorf("验证码验证失败: %s", strings.Join(out.ErrorCodes, ","))
	}
	return nil
}
