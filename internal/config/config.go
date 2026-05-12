package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Config struct {
	BindAddr                string        `json:"bind_addr"`
	PublicBaseURL           string        `json:"public_base_url"`
	DatabaseDSN             string        `json:"database_dsn"`
	BootstrapToken          string        `json:"bootstrap_token"`
	TempDir                 string        `json:"temp_dir"`
	CacheDir                string        `json:"cache_dir"`
	SessionTTLHours         int           `json:"session_ttl_hours"`
	DownloadCacheTTLMinutes int           `json:"download_cache_ttl_minutes"`
	TGBotsBaseURL           string        `json:"tgbots_base_url"`
	FrontendDistDir         string        `json:"frontend_dist_dir"`
	Account                 AccountConfig `json:"account"`

	AccountAuthEnabled     bool   `json:"account_auth_enabled"`
	AccountBaseURL         string `json:"account_base_url"`
	AccountLoginURL        string `json:"account_login_url"`
	AccountClientID        string `json:"account_client_id"`
	AccountClientSecret    string `json:"account_client_secret"`
	AccountRedirectURI     string `json:"account_redirect_uri"`
	AccountScopes          string `json:"account_scopes"`
	AccountSessionTTLHours int    `json:"account_session_ttl_hours"`
}

type AccountConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
}

func Load(path string) (Config, error) {
	var cfg Config
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	if cfg.BindAddr == "" {
		cfg.BindAddr = ":8080"
	}
	if cfg.DatabaseDSN == "" {
		return cfg, errors.New("database_dsn is required")
	}
	if cfg.BootstrapToken == "" {
		return cfg, errors.New("bootstrap_token is required")
	}
	if cfg.TempDir == "" {
		cfg.TempDir = filepath.Join("data", "tmp")
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join("data", "cache")
	}
	if cfg.SessionTTLHours <= 0 {
		cfg.SessionTTLHours = 24 * 7
	}
	if cfg.DownloadCacheTTLMinutes <= 0 {
		cfg.DownloadCacheTTLMinutes = 30
	}
	if cfg.TGBotsBaseURL == "" {
		cfg.TGBotsBaseURL = "https://gateway.js.gripe/api/v1/tgbots"
	}
	if cfg.Account.BaseURL == "" {
		cfg.Account.BaseURL = "https://gateway.js.gripe/api/v1/myaccount"
	}

	if cfg.PublicBaseURL == "" {
		cfg.PublicBaseURL = "https://files.js.gripe"
	}
	if cfg.AccountBaseURL == "" {
		cfg.AccountBaseURL = "https://gateway.js.gripe/api/v1/myaccount"
	}
	if cfg.AccountLoginURL == "" {
		cfg.AccountLoginURL = "https://account.js.gripe/login"
	}
	if cfg.AccountRedirectURI == "" {
		cfg.AccountRedirectURI = "https://files.js.gripe/auth/account/callback"
	}
	if cfg.AccountScopes == "" {
		cfg.AccountScopes = "accounts:read identities:resolve"
	}
	if cfg.AccountSessionTTLHours <= 0 {
		cfg.AccountSessionTTLHours = 24 * 7
	}
	return cfg, nil
}
