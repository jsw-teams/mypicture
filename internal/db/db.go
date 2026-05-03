package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"mypicture/internal/models"
)

type Store struct {
	DB *sql.DB
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return &Store{DB: db}, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS admins (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			must_change_password INTEGER NOT NULL DEFAULT 1,
			disabled INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			last_login_at TEXT
		);`,
		`CREATE TABLE IF NOT EXISTS site_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			initialized INTEGER NOT NULL DEFAULT 0,
			site_name TEXT NOT NULL DEFAULT 'pic.js.gripe',
			site_description TEXT NOT NULL DEFAULT '',
			footer_html TEXT NOT NULL DEFAULT '',
			seo_title TEXT NOT NULL DEFAULT '',
			seo_description TEXT NOT NULL DEFAULT '',
			seo_keywords TEXT NOT NULL DEFAULT '',
			public_base_url TEXT NOT NULL DEFAULT '',
			default_access_mode TEXT NOT NULL DEFAULT 'public',
			default_hotlink_policy TEXT NOT NULL DEFAULT 'allow',
			default_geo_policy_mode TEXT NOT NULL DEFAULT 'none',
			default_geo_countries TEXT NOT NULL DEFAULT '',
			default_require_confirm INTEGER NOT NULL DEFAULT 0,
			upload_max_bytes INTEGER NOT NULL DEFAULT 10485760,
			allowed_mimes TEXT NOT NULL DEFAULT 'image/jpeg,image/png,image/gif,image/webp',
			upload_rate_limit_per_min INTEGER NOT NULL DEFAULT 20,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS captcha_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			enabled INTEGER NOT NULL DEFAULT 0,
			provider TEXT NOT NULL DEFAULT 'turnstile',
			site_key TEXT NOT NULL DEFAULT '',
			secret_key TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS telegram_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			gateway_base_url TEXT NOT NULL DEFAULT 'https://gateway.js.gripe/api/v1/tgbots',
			bot_token TEXT NOT NULL DEFAULT '',
			chat_id TEXT NOT NULL DEFAULT '',
			last_test_status TEXT NOT NULL DEFAULT '',
			last_test_detail TEXT NOT NULL DEFAULT '',
			last_test_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS cloudflare_settings (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			cache_enabled INTEGER NOT NULL DEFAULT 1,
			cache_ttl_seconds INTEGER NOT NULL DEFAULT 300,
			purge_enabled INTEGER NOT NULL DEFAULT 0,
			zone_id TEXT NOT NULL DEFAULT '',
			api_token TEXT NOT NULL DEFAULT '',
			host TEXT NOT NULL DEFAULT 'pic.js.gripe',
			last_test_status TEXT NOT NULL DEFAULT '',
			last_test_detail TEXT NOT NULL DEFAULT '',
			last_test_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS upload_batches (
			id TEXT PRIMARY KEY,
			source_ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS images (
			id TEXT PRIMARY KEY,
			batch_id TEXT NOT NULL DEFAULT '',
			original_filename TEXT NOT NULL,
			mime_type TEXT NOT NULL,
			size_bytes INTEGER NOT NULL,
			sha256 TEXT NOT NULL,
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			telegram_chat_id TEXT NOT NULL,
			telegram_message_id INTEGER NOT NULL,
			telegram_file_id TEXT NOT NULL,
			telegram_unique_id TEXT NOT NULL,
			access_mode TEXT NOT NULL DEFAULT 'public',
			geo_policy_mode TEXT NOT NULL DEFAULT 'none',
			geo_countries TEXT NOT NULL DEFAULT '',
			hotlink_policy TEXT NOT NULL DEFAULT 'allow',
			require_confirm INTEGER NOT NULL DEFAULT 0,
			sensitive_mode TEXT NOT NULL DEFAULT 'normal',
			sensitive_reason TEXT NOT NULL DEFAULT '',
			sensitive_note TEXT NOT NULL DEFAULT '',
			deleted_at TEXT,
			delete_reason TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			FOREIGN KEY (batch_id) REFERENCES upload_batches(id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_images_batch_id ON images(batch_id);`,
		`CREATE INDEX IF NOT EXISTS idx_images_sha256 ON images(sha256);`,
		`CREATE INDEX IF NOT EXISTS idx_images_created_at ON images(created_at);`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			admin_id INTEGER NOT NULL,
			token_hash TEXT NOT NULL UNIQUE,
			csrf_token TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (admin_id) REFERENCES admins(id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_token_hash ON sessions(token_hash);`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			admin_id INTEGER,
			action TEXT NOT NULL,
			target_type TEXT NOT NULL,
			target_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			FOREIGN KEY (admin_id) REFERENCES admins(id)
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("migrate: %w; sql=%s", err, stmt)
		}
	}
	return s.ensureSingletons(ctx)
}

func (s *Store) ensureSingletons(ctx context.Context) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO site_settings (id, created_at, updated_at) VALUES (1, ?, ?)`, now, now)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO captcha_settings (id, created_at, updated_at) VALUES (1, ?, ?)`, now, now)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO telegram_settings (id, created_at, updated_at) VALUES (1, ?, ?)`, now, now)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO cloudflare_settings (id, created_at, updated_at) VALUES (1, ?, ?)`, now, now)
	return err
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func parseTime(v string) time.Time {
	t, _ := time.Parse(time.RFC3339, v)
	return t
}

func parseTimePtr(v sql.NullString) *time.Time {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v.String)
	if err != nil {
		return nil
	}
	return &t
}

func (s *Store) GetSiteSettings(ctx context.Context) (models.SiteSettings, error) {
	var m models.SiteSettings
	var createdAt, updatedAt string
	err := s.DB.QueryRowContext(ctx, `SELECT id, initialized, site_name, site_description, footer_html, seo_title, seo_description, seo_keywords, public_base_url, default_access_mode, default_hotlink_policy, default_geo_policy_mode, default_geo_countries, default_require_confirm, upload_max_bytes, allowed_mimes, upload_rate_limit_per_min, created_at, updated_at FROM site_settings WHERE id = 1`).Scan(
		&m.ID, &m.Initialized, &m.SiteName, &m.SiteDescription, &m.FooterHTML, &m.SEOTitle, &m.SEODescription, &m.SEOKeywords, &m.PublicBaseURL, &m.DefaultAccessMode, &m.DefaultHotlinkPolicy, &m.DefaultGeoPolicyMode, &m.DefaultGeoCountries, &m.DefaultRequireConfirm, &m.UploadMaxBytes, &m.AllowedMIMEs, &m.UploadRateLimitPerMin, &createdAt, &updatedAt,
	)
	if err != nil {
		return m, err
	}
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	return m, nil
}

func (s *Store) UpdateSiteSettings(ctx context.Context, m models.SiteSettings) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE site_settings SET initialized = ?, site_name = ?, site_description = ?, footer_html = ?, seo_title = ?, seo_description = ?, seo_keywords = ?, public_base_url = ?, default_access_mode = ?, default_hotlink_policy = ?, default_geo_policy_mode = ?, default_geo_countries = ?, default_require_confirm = ?, upload_max_bytes = ?, allowed_mimes = ?, upload_rate_limit_per_min = ?, updated_at = ? WHERE id = 1`,
		boolToInt(m.Initialized), m.SiteName, m.SiteDescription, m.FooterHTML, m.SEOTitle, m.SEODescription, m.SEOKeywords, m.PublicBaseURL, m.DefaultAccessMode, m.DefaultHotlinkPolicy, m.DefaultGeoPolicyMode, m.DefaultGeoCountries, boolToInt(m.DefaultRequireConfirm), m.UploadMaxBytes, m.AllowedMIMEs, m.UploadRateLimitPerMin, now,
	)
	return err
}

func (s *Store) GetCaptchaSettings(ctx context.Context) (models.CaptchaSettings, error) {
	var m models.CaptchaSettings
	var createdAt, updatedAt string
	err := s.DB.QueryRowContext(ctx, `SELECT id, enabled, provider, site_key, secret_key, created_at, updated_at FROM captcha_settings WHERE id = 1`).Scan(
		&m.ID, &m.Enabled, &m.Provider, &m.SiteKey, &m.SecretKey, &createdAt, &updatedAt,
	)
	if err != nil {
		return m, err
	}
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	return m, nil
}

func (s *Store) UpdateCaptchaSettings(ctx context.Context, m models.CaptchaSettings) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE captcha_settings SET enabled = ?, provider = ?, site_key = ?, secret_key = ?, updated_at = ? WHERE id = 1`,
		boolToInt(m.Enabled), m.Provider, m.SiteKey, m.SecretKey, now,
	)
	return err
}

func (s *Store) GetTelegramSettings(ctx context.Context) (models.TelegramSettings, error) {
	var m models.TelegramSettings
	var createdAt, updatedAt string
	var lastTestAt sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, gateway_base_url, bot_token, chat_id, last_test_status, last_test_detail, last_test_at, created_at, updated_at FROM telegram_settings WHERE id = 1`).Scan(
		&m.ID, &m.GatewayBaseURL, &m.BotToken, &m.ChatID, &m.LastTestStatus, &m.LastTestDetail, &lastTestAt, &createdAt, &updatedAt,
	)
	if err != nil {
		return m, err
	}
	m.LastTestAt = parseTimePtr(lastTestAt)
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	return m, nil
}

func (s *Store) UpdateTelegramSettings(ctx context.Context, m models.TelegramSettings) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE telegram_settings SET gateway_base_url = ?, bot_token = ?, chat_id = ?, updated_at = ? WHERE id = 1`,
		m.GatewayBaseURL, m.BotToken, m.ChatID, now,
	)
	return err
}

func (s *Store) UpdateTelegramTestResult(ctx context.Context, status, detail string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE telegram_settings SET last_test_status = ?, last_test_detail = ?, last_test_at = ?, updated_at = ? WHERE id = 1`, status, detail, now, now)
	return err
}

func (s *Store) GetCloudflareSettings(ctx context.Context) (models.CloudflareSettings, error) {
	var m models.CloudflareSettings
	var createdAt, updatedAt string
	var lastTestAt sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, cache_enabled, cache_ttl_seconds, purge_enabled, zone_id, api_token, host, last_test_status, last_test_detail, last_test_at, created_at, updated_at FROM cloudflare_settings WHERE id = 1`).Scan(
		&m.ID, &m.CacheEnabled, &m.CacheTTLSeconds, &m.PurgeEnabled, &m.ZoneID, &m.APIToken, &m.Host, &m.LastTestStatus, &m.LastTestDetail, &lastTestAt, &createdAt, &updatedAt,
	)
	if err != nil {
		return m, err
	}
	m.LastTestAt = parseTimePtr(lastTestAt)
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	if m.CacheTTLSeconds <= 0 {
		m.CacheTTLSeconds = 300
	}
	if strings.TrimSpace(m.Host) == "" {
		m.Host = "pic.js.gripe"
	}
	return m, nil
}

func (s *Store) UpdateCloudflareSettings(ctx context.Context, m models.CloudflareSettings) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE cloudflare_settings SET cache_enabled = ?, cache_ttl_seconds = ?, purge_enabled = ?, zone_id = ?, api_token = ?, host = ?, updated_at = ? WHERE id = 1`,
		boolToInt(m.CacheEnabled), m.CacheTTLSeconds, boolToInt(m.PurgeEnabled), m.ZoneID, m.APIToken, m.Host, now,
	)
	return err
}

func (s *Store) UpdateCloudflareTestResult(ctx context.Context, status, detail string, purgeEnabled bool) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE cloudflare_settings SET purge_enabled = ?, last_test_status = ?, last_test_detail = ?, last_test_at = ?, updated_at = ? WHERE id = 1`, boolToInt(purgeEnabled), status, detail, now, now)
	return err
}

func (s *Store) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM admins`).Scan(&n)
	return n, err
}

func (s *Store) CreateAdmin(ctx context.Context, username, passwordHash string, mustChange bool) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO admins (username, password_hash, must_change_password, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		username, passwordHash, boolToInt(mustChange), now, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetAdminByUsername(ctx context.Context, username string) (models.Admin, error) {
	var m models.Admin
	var createdAt, updatedAt string
	var lastLoginAt sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, password_hash, must_change_password, disabled, created_at, updated_at, last_login_at FROM admins WHERE username = ?`, username).Scan(
		&m.ID, &m.Username, &m.PasswordHash, &m.MustChangePassword, &m.Disabled, &createdAt, &updatedAt, &lastLoginAt,
	)
	if err != nil {
		return m, err
	}
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	m.LastLoginAt = parseTimePtr(lastLoginAt)
	return m, nil
}

func (s *Store) GetAdminByID(ctx context.Context, id int64) (models.Admin, error) {
	var m models.Admin
	var createdAt, updatedAt string
	var lastLoginAt sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT id, username, password_hash, must_change_password, disabled, created_at, updated_at, last_login_at FROM admins WHERE id = ?`, id).Scan(
		&m.ID, &m.Username, &m.PasswordHash, &m.MustChangePassword, &m.Disabled, &createdAt, &updatedAt, &lastLoginAt,
	)
	if err != nil {
		return m, err
	}
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	m.LastLoginAt = parseTimePtr(lastLoginAt)
	return m, nil
}

func (s *Store) UpdateAdminPassword(ctx context.Context, adminID int64, passwordHash string, mustChange bool) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE admins SET password_hash = ?, must_change_password = ?, updated_at = ? WHERE id = ?`,
		passwordHash, boolToInt(mustChange), now, adminID,
	)
	return err
}

func (s *Store) TouchAdminLogin(ctx context.Context, adminID int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE admins SET last_login_at = ?, updated_at = ? WHERE id = ?`, now, now, adminID)
	return err
}

func (s *Store) CreateSession(ctx context.Context, adminID int64, tokenHash, csrfToken, ip, ua string, expiresAt time.Time) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (admin_id, token_hash, csrf_token, expires_at, created_at, last_seen_at, ip, user_agent) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		adminID, tokenHash, csrfToken, expiresAt.UTC().Format(time.RFC3339), now, now, ip, ua,
	)
	return err
}

func (s *Store) GetSessionByHash(ctx context.Context, tokenHash string) (models.Session, error) {
	var m models.Session
	var expiresAt, createdAt, lastSeenAt string
	err := s.DB.QueryRowContext(ctx, `SELECT id, admin_id, token_hash, csrf_token, expires_at, created_at, last_seen_at, ip, user_agent FROM sessions WHERE token_hash = ?`, tokenHash).Scan(
		&m.ID, &m.AdminID, &m.TokenHash, &m.CSRFToken, &expiresAt, &createdAt, &lastSeenAt, &m.IP, &m.UserAgent,
	)
	if err != nil {
		return m, err
	}
	m.ExpiresAt = parseTime(expiresAt)
	m.CreatedAt = parseTime(createdAt)
	m.LastSeenAt = parseTime(lastSeenAt)
	return m, nil
}

func (s *Store) TouchSession(ctx context.Context, id int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, now, id)
	return err
}

func (s *Store) DeleteSessionByHash(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) CreateBatch(ctx context.Context, batch models.UploadBatch) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO upload_batches (id, source_ip, user_agent, created_at) VALUES (?, ?, ?, ?)`,
		batch.ID, batch.SourceIP, batch.UserAgent, batch.CreatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

func (s *Store) CreateImage(ctx context.Context, m models.Image) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO images (id, batch_id, original_filename, mime_type, size_bytes, sha256, width, height, telegram_chat_id, telegram_message_id, telegram_file_id, telegram_unique_id, access_mode, geo_policy_mode, geo_countries, hotlink_policy, require_confirm, sensitive_mode, sensitive_reason, sensitive_note, deleted_at, delete_reason, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.BatchID, m.OriginalFilename, m.MIMEType, m.SizeBytes, m.SHA256, m.Width, m.Height, m.TelegramChatID, m.TelegramMessageID, m.TelegramFileID, m.TelegramUniqueID, m.AccessMode, m.GeoPolicyMode, m.GeoCountries, m.HotlinkPolicy, boolToInt(m.RequireConfirm), m.SensitiveMode, m.SensitiveReason, m.SensitiveNote, nilString(m.DeletedAt), m.DeleteReason, m.CreatedAt.UTC().Format(time.RFC3339), m.UpdatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

func nilString(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}

func (s *Store) GetImage(ctx context.Context, id string) (models.Image, error) {
	var m models.Image
	var deletedAt sql.NullString
	var createdAt, updatedAt string
	err := s.DB.QueryRowContext(ctx, `SELECT id, batch_id, original_filename, mime_type, size_bytes, sha256, width, height, telegram_chat_id, telegram_message_id, telegram_file_id, telegram_unique_id, access_mode, geo_policy_mode, geo_countries, hotlink_policy, require_confirm, sensitive_mode, sensitive_reason, sensitive_note, deleted_at, delete_reason, created_at, updated_at FROM images WHERE id = ?`, id).Scan(
		&m.ID, &m.BatchID, &m.OriginalFilename, &m.MIMEType, &m.SizeBytes, &m.SHA256, &m.Width, &m.Height, &m.TelegramChatID, &m.TelegramMessageID, &m.TelegramFileID, &m.TelegramUniqueID, &m.AccessMode, &m.GeoPolicyMode, &m.GeoCountries, &m.HotlinkPolicy, &m.RequireConfirm, &m.SensitiveMode, &m.SensitiveReason, &m.SensitiveNote, &deletedAt, &m.DeleteReason, &createdAt, &updatedAt,
	)
	if err != nil {
		return m, err
	}
	m.DeletedAt = parseTimePtr(deletedAt)
	m.CreatedAt = parseTime(createdAt)
	m.UpdatedAt = parseTime(updatedAt)
	return m, nil
}

func (s *Store) ListImagesByBatch(ctx context.Context, batchID string) ([]models.Image, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, batch_id, original_filename, mime_type, size_bytes, sha256, width, height, telegram_chat_id, telegram_message_id, telegram_file_id, telegram_unique_id, access_mode, geo_policy_mode, geo_countries, hotlink_policy, require_confirm, sensitive_mode, sensitive_reason, sensitive_note, deleted_at, delete_reason, created_at, updated_at FROM images WHERE batch_id = ? AND deleted_at IS NULL ORDER BY created_at DESC`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Image
	for rows.Next() {
		var m models.Image
		var deletedAt sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(
			&m.ID, &m.BatchID, &m.OriginalFilename, &m.MIMEType, &m.SizeBytes, &m.SHA256, &m.Width, &m.Height, &m.TelegramChatID, &m.TelegramMessageID, &m.TelegramFileID, &m.TelegramUniqueID, &m.AccessMode, &m.GeoPolicyMode, &m.GeoCountries, &m.HotlinkPolicy, &m.RequireConfirm, &m.SensitiveMode, &m.SensitiveReason, &m.SensitiveNote, &deletedAt, &m.DeleteReason, &createdAt, &updatedAt,
		); err != nil {
			return nil, err
		}
		m.DeletedAt = parseTimePtr(deletedAt)
		m.CreatedAt = parseTime(createdAt)
		m.UpdatedAt = parseTime(updatedAt)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListImages(ctx context.Context, q string, includeDeleted bool, limit, offset int) ([]models.Image, int, error) {
	where := "1=1"
	args := []any{}
	if strings.TrimSpace(q) != "" {
		where += " AND (id LIKE ? OR original_filename LIKE ? OR sha256 LIKE ?)"
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	if !includeDeleted {
		where += " AND deleted_at IS NULL"
	}
	countQuery := `SELECT COUNT(1) FROM images WHERE ` + where
	var total int
	if err := s.DB.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args2 := append([]any{}, args...)
	args2 = append(args2, limit, offset)
	query := `SELECT id, batch_id, original_filename, mime_type, size_bytes, sha256, width, height, telegram_chat_id, telegram_message_id, telegram_file_id, telegram_unique_id, access_mode, geo_policy_mode, geo_countries, hotlink_policy, require_confirm, sensitive_mode, sensitive_reason, sensitive_note, deleted_at, delete_reason, created_at, updated_at FROM images WHERE ` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	rows, err := s.DB.QueryContext(ctx, query, args2...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []models.Image
	for rows.Next() {
		var m models.Image
		var deletedAt sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(
			&m.ID, &m.BatchID, &m.OriginalFilename, &m.MIMEType, &m.SizeBytes, &m.SHA256, &m.Width, &m.Height, &m.TelegramChatID, &m.TelegramMessageID, &m.TelegramFileID, &m.TelegramUniqueID, &m.AccessMode, &m.GeoPolicyMode, &m.GeoCountries, &m.HotlinkPolicy, &m.RequireConfirm, &m.SensitiveMode, &m.SensitiveReason, &m.SensitiveNote, &deletedAt, &m.DeleteReason, &createdAt, &updatedAt,
		); err != nil {
			return nil, 0, err
		}
		m.DeletedAt = parseTimePtr(deletedAt)
		m.CreatedAt = parseTime(createdAt)
		m.UpdatedAt = parseTime(updatedAt)
		out = append(out, m)
	}
	return out, total, rows.Err()
}

func (s *Store) UpdateImagePolicy(ctx context.Context, img models.Image) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := s.DB.ExecContext(ctx, `UPDATE images SET access_mode = ?, geo_policy_mode = ?, geo_countries = ?, hotlink_policy = ?, require_confirm = ?, sensitive_mode = ?, sensitive_reason = ?, sensitive_note = ?, updated_at = ? WHERE id = ?`,
		img.AccessMode, img.GeoPolicyMode, img.GeoCountries, img.HotlinkPolicy, boolToInt(img.RequireConfirm), img.SensitiveMode, img.SensitiveReason, img.SensitiveNote, now, img.ID,
	)
	return err
}

func (s *Store) HardDeleteImage(ctx context.Context, id, reason string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx, `UPDATE images SET deleted_at = ?, delete_reason = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, now, reason, now, id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) CreateAuditLog(ctx context.Context, log models.AuditLog) error {
	var adminID any
	if log.AdminID != nil {
		adminID = *log.AdminID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO audit_logs (admin_id, action, target_type, target_id, status, detail, ip, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		adminID, log.Action, log.TargetType, log.TargetID, log.Status, log.Detail, log.IP, log.CreatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

func (s *Store) RecentAuditLogs(ctx context.Context, limit int) ([]models.AuditLog, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, admin_id, action, target_type, target_id, status, detail, ip, created_at FROM audit_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.AuditLog
	for rows.Next() {
		var m models.AuditLog
		var adminID sql.NullInt64
		var createdAt string
		if err := rows.Scan(&m.ID, &adminID, &m.Action, &m.TargetType, &m.TargetID, &m.Status, &m.Detail, &m.IP, &createdAt); err != nil {
			return nil, err
		}
		if adminID.Valid {
			v := adminID.Int64
			m.AdminID = &v
		}
		m.CreatedAt = parseTime(createdAt)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) RequireInitialized(ctx context.Context) error {
	settings, err := s.GetSiteSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Initialized {
		return errors.New("site not initialized")
	}
	return nil
}
