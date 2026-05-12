package db

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"mypicture/internal/models"
)

func (s *Store) MigrateAccountFiles(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS account_sessions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			token_hash TEXT NOT NULL UNIQUE,
			account_id TEXT NOT NULL,
			email TEXT NOT NULL DEFAULT '',
			display_name TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT '',
			user_type TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			ip TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_account_sessions_token_hash ON account_sessions(token_hash);`,
		`CREATE INDEX IF NOT EXISTS idx_account_sessions_account_id ON account_sessions(account_id);`,
		`CREATE INDEX IF NOT EXISTS idx_account_sessions_expires_at ON account_sessions(expires_at);`,
	}
	for _, stmt := range stmts {
		if _, err := s.DB.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	columns := []struct {
		Name string
		SQL  string
	}{
		{"owner_account_id", `ALTER TABLE images ADD COLUMN owner_account_id TEXT NOT NULL DEFAULT ''`},
		{"owner_email", `ALTER TABLE images ADD COLUMN owner_email TEXT NOT NULL DEFAULT ''`},
		{"owner_display_name", `ALTER TABLE images ADD COLUMN owner_display_name TEXT NOT NULL DEFAULT ''`},
		{"upload_kind", `ALTER TABLE images ADD COLUMN upload_kind TEXT NOT NULL DEFAULT 'anonymous'`},
	}
	for _, col := range columns {
		if err := s.addColumnIfMissing(ctx, "images", col.Name, col.SQL); err != nil {
			return err
		}
	}
	_, _ = s.DB.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_images_owner_account_id ON images(owner_account_id)`)
	return nil
}

func (s *Store) addColumnIfMissing(ctx context.Context, table, column, stmt string) error {
	rows, err := s.DB.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	_, err = s.DB.ExecContext(ctx, stmt)
	return err
}

func (s *Store) CreateAccountSession(ctx context.Context, sess models.AccountSession) error {
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = time.Now().UTC()
	}
	if sess.LastSeenAt.IsZero() {
		sess.LastSeenAt = sess.CreatedAt
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO account_sessions
		(token_hash, account_id, email, display_name, role, user_type, expires_at, created_at, last_seen_at, ip, user_agent)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sess.TokenHash,
		sess.AccountID,
		sess.Email,
		sess.DisplayName,
		sess.Role,
		sess.UserType,
		sess.ExpiresAt.UTC().Format(time.RFC3339),
		sess.CreatedAt.UTC().Format(time.RFC3339),
		sess.LastSeenAt.UTC().Format(time.RFC3339),
		sess.IP,
		sess.UserAgent,
	)
	return err
}

func (s *Store) GetAccountSessionByHash(ctx context.Context, tokenHash string) (models.AccountSession, error) {
	var m models.AccountSession
	var expiresAt, createdAt, lastSeenAt string
	err := s.DB.QueryRowContext(ctx, `SELECT id, token_hash, account_id, email, display_name, role, user_type, expires_at, created_at, last_seen_at, ip, user_agent
		FROM account_sessions WHERE token_hash = ?`, tokenHash).Scan(
		&m.ID, &m.TokenHash, &m.AccountID, &m.Email, &m.DisplayName, &m.Role, &m.UserType,
		&expiresAt, &createdAt, &lastSeenAt, &m.IP, &m.UserAgent,
	)
	if err != nil {
		return m, err
	}
	m.ExpiresAt = parseTime(expiresAt)
	m.CreatedAt = parseTime(createdAt)
	m.LastSeenAt = parseTime(lastSeenAt)
	return m, nil
}

func (s *Store) TouchAccountSession(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE account_sessions SET last_seen_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (s *Store) DeleteAccountSessionByHash(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM account_sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteExpiredAccountSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM account_sessions WHERE expires_at < ?`, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) SetImageOwner(ctx context.Context, imageID string, owner models.AccountUser, uploadKind string) error {
	if strings.TrimSpace(uploadKind) == "" {
		uploadKind = "account"
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE images
		SET owner_account_id = ?, owner_email = ?, owner_display_name = ?, upload_kind = ?, updated_at = ?
		WHERE id = ?`,
		owner.ID,
		owner.Email,
		owner.DisplayName,
		uploadKind,
		time.Now().UTC().Format(time.RFC3339),
		imageID,
	)
	return err
}

func (s *Store) ListImagesByOwner(ctx context.Context, ownerAccountID, q string, limit, offset int) ([]models.Image, int, error) {
	where := "owner_account_id = ? AND deleted_at IS NULL"
	args := []any{ownerAccountID}
	if strings.TrimSpace(q) != "" {
		where += " AND (id LIKE ? OR original_filename LIKE ? OR sha256 LIKE ?)"
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM images WHERE `+where, args...).Scan(&total); err != nil {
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
			&m.ID, &m.BatchID, &m.OriginalFilename, &m.MIMEType, &m.SizeBytes, &m.SHA256, &m.Width, &m.Height,
			&m.TelegramChatID, &m.TelegramMessageID, &m.TelegramFileID, &m.TelegramUniqueID,
			&m.AccessMode, &m.GeoPolicyMode, &m.GeoCountries, &m.HotlinkPolicy, &m.RequireConfirm,
			&m.SensitiveMode, &m.SensitiveReason, &m.SensitiveNote, &deletedAt, &m.DeleteReason, &createdAt, &updatedAt,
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

func (s *Store) HardDeleteImageForOwner(ctx context.Context, ownerAccountID, id, reason string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.DB.ExecContext(ctx, `UPDATE images SET deleted_at = ?, delete_reason = ?, updated_at = ?
		WHERE id = ? AND owner_account_id = ? AND deleted_at IS NULL`, now, reason, now, id, ownerAccountID)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return sql.ErrNoRows
	}
	return nil
}
