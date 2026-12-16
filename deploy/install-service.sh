#!/usr/bin/env bash
# Enable auto-start on boot for Employee Sync APP02 (Ubuntu 22.04).
# Usage: sudo ./deploy/install-service.sh
set -euo pipefail

[ "$(id -u)" -eq 0 ] || { echo "run with sudo"; exit 1; }
APP_DIR="$(cd "$(dirname "$0")/.." && pwd)"
[ -f "$APP_DIR/.env" ] || { echo "missing $APP_DIR/.env (cp .env.example .env)"; exit 1; }
command -v docker >/dev/null || { echo "docker not installed"; exit 1; }

systemctl enable --now docker containerd

sed "s|__APP_DIR__|$APP_DIR|" "$APP_DIR/deploy/employee-sync.service" \
  > /etc/systemd/system/employee-sync.service
systemctl daemon-reload
systemctl enable --now employee-sync.service

echo
systemctl --no-pager status employee-sync.service | head -n 5
docker compose -f "$APP_DIR/docker-compose.yml" ps
echo "OK: employee-sync will start automatically after every reboot."
