#!/usr/bin/env bash
set -euo pipefail

APP_DIR="${APP_DIR:-/opt/mypicture}"
CONFIG="${CONFIG:-$APP_DIR/configs/config.json}"

if [ ! -f "$CONFIG" ]; then
  echo "[clear-data] config not found: $CONFIG"
  exit 0
fi

DB="$(python3 - "$CONFIG" <<'PY'
import json, sys
from pathlib import Path
cfg=json.loads(Path(sys.argv[1]).read_text())
print(cfg.get("database_dsn",""))
PY
)"
DB="${DB#file:}"
DB="${DB%%\?*}"

if [ -z "$DB" ] || [ ! -f "$DB" ]; then
  echo "[clear-data] db not found: $DB"
  exit 0
fi

BACKUP="/root/mypicture-db-before-clear-$(date +%Y%m%d%H%M%S).sqlite3"
cp -a "$DB" "$BACKUP"
echo "[clear-data] backup: $BACKUP"

sqlite3 "$DB" <<'SQL'
PRAGMA foreign_keys=OFF;
DELETE FROM images;
DELETE FROM upload_batches;
DELETE FROM sessions;
DELETE FROM account_sessions;
DELETE FROM audit_logs;
UPDATE site_settings SET
  site_name='files.js.gripe',
  public_base_url='https://files.js.gripe',
  upload_max_bytes=2147483648,
  allowed_mimes='*/*',
  upload_rate_limit_per_min=20,
  updated_at=datetime('now')
WHERE id=1;
PRAGMA foreign_keys=ON;
VACUUM;
SQL

echo "[clear-data] trial upload data cleared; admins, site settings and telegram/cloudflare settings were preserved"
