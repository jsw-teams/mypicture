package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Config struct {
	BindAddr              string `json:"bind_addr"`
	DatabaseDSN           string `json:"database_dsn"`
	TempDir               string `json:"temp_dir"`
	CacheDir              string `json:"cache_dir"`
	CacheMaxBytes         int64  `json:"cache_max_bytes"`
	TGBotsBaseURL         string `json:"tgbots_base_url"`
	MediaBaseURL          string `json:"media_base_url"`
	TelegramBotToken      string `json:"telegram_bot_token"`
	TelegramChatID        string `json:"telegram_chat_id"`
	UploadMaxBytes        int64  `json:"upload_max_bytes"`
	UploadRateLimitPerMin int    `json:"upload_rate_limit_per_min"`
	AllowedMIMEs          string `json:"allowed_mimes"`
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
	if cfg.TempDir == "" {
		cfg.TempDir = filepath.Join("data", "tmp")
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join("data", "cache")
	}
	if cfg.CacheMaxBytes <= 0 {
		cfg.CacheMaxBytes = 5 * 1024 * 1024 * 1024
	}
	if cfg.CacheMaxBytes > 5*1024*1024*1024 {
		cfg.CacheMaxBytes = 5 * 1024 * 1024 * 1024
	}
	if cfg.TGBotsBaseURL == "" {
		cfg.TGBotsBaseURL = "https://gateway.js.gripe/api/v1/tgbots"
	}
	if cfg.MediaBaseURL == "" {
		cfg.MediaBaseURL = "https://api.js.gripe/media"
	}
	if cfg.UploadMaxBytes <= 0 {
		cfg.UploadMaxBytes = 50 * 1024 * 1024
	}
	if cfg.UploadRateLimitPerMin <= 0 {
		cfg.UploadRateLimitPerMin = 20
	}
	if cfg.AllowedMIMEs == "" {
		cfg.AllowedMIMEs = "image/png,image/jpeg,image/gif,image/webp"
	}
	if value := os.Getenv("MYPIC_TGBOTS_BASE_URL"); value != "" {
		cfg.TGBotsBaseURL = value
	}
	if value := os.Getenv("MYPIC_MEDIA_BASE_URL"); value != "" {
		cfg.MediaBaseURL = value
	}
	if value := os.Getenv("MYPIC_TELEGRAM_BOT_TOKEN"); value != "" {
		cfg.TelegramBotToken = value
	}
	if value := os.Getenv("MYPIC_TELEGRAM_CHAT_ID"); value != "" {
		cfg.TelegramChatID = value
	}
	return cfg, nil
}
