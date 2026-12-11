#!/bin/sh
set -eu

APP_DIR="${APP_DIR:-/work}"
cd "$APP_DIR"

# Настройки читаются из /work/.env, если файл существует.
if [ -f "$APP_DIR/.env" ]; then
    set -a
    . "$APP_DIR/.env"
    set +a
fi

: "${SESSION_SECRET:?SESSION_SECRET не задан. Создайте $APP_DIR/.env}"

export ADDR="${ADDR:-0.0.0.0:8000}"
export DB_PATH="${DB_PATH:-$APP_DIR/data/raki.db}"
export UPLOADS_DIR="${UPLOADS_DIR:-$APP_DIR/uploads}"
export BACKUP_DIR="${BACKUP_DIR:-$APP_DIR/backups}"
export SEED_FILE="${SEED_FILE:-$APP_DIR/data/menu_seed.json}"
export SITE_URL="${SITE_URL:-http://203.31.40.200:8009}"
export COOKIE_SECURE="${COOKIE_SECURE:-false}"
export TRUST_PROXY="${TRUST_PROXY:-false}"
export TZ="${TZ:-Asia/Yekaterinburg}"

exec "$APP_DIR/raki-v-pene"
