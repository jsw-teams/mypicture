#!/usr/bin/env bash
set -euo pipefail
systemctl stop mypicture || true
rm -f /var/lib/mypicture/mypicture.db
rm -rf /var/lib/mypicture/cache /var/lib/mypicture/tmp
mkdir -p /var/lib/mypicture/cache /var/lib/mypicture/tmp
chown -R mypicture:mypicture /var/lib/mypicture || true
echo "Old state removed. Restart the service and initialize again via /setup."
