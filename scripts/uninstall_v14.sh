#!/usr/bin/env bash
set -euo pipefail
systemctl stop mypicture 2>/dev/null || true
systemctl disable mypicture 2>/dev/null || true
pkill -f "/opt/mypicture/bin/mypicture" 2>/dev/null || true
rm -f /etc/systemd/system/mypicture.service
systemctl daemon-reload || true
rm -rf /opt/mypicture
