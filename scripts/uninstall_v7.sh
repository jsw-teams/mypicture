#!/usr/bin/env bash
set -euo pipefail
systemctl stop mypicture 2>/dev/null || true
systemctl disable mypicture 2>/dev/null || true
pkill -f "/opt/mypicture/bin/mypicture" 2>/dev/null || true
rm -f /etc/systemd/system/mypicture.service
systemctl daemon-reload
rm -rf /opt/mypicture
rm -f /var/lib/mypicture/mypicture.db
rm -rf /var/lib/mypicture/cache
rm -rf /var/lib/mypicture/tmp
rm -f /etc/mypicture/config.json
echo "Old mypicture environment removed."
