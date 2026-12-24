#!/usr/bin/env bash
# Готує окрему базу з вигаданими даними й запускає сервер для Playwright.
set -euo pipefail
cd "$(dirname "$0")/../../backend"
: "${TEST_DATABASE_URL:?set TEST_DATABASE_URL to a test PostgreSQL server}"
name=queue_e2e
psql "$TEST_DATABASE_URL" -q -v ON_ERROR_STOP=1 -c "DROP DATABASE IF EXISTS $name WITH (FORCE)" -c "CREATE DATABASE $name" 2>/dev/null
export DATABASE_URL="${TEST_DATABASE_URL%/*}/$name"
export BOT_TOKEN=123456:SYNTHETIC-TEST-TOKEN OWNER_ID=100 BOT_MODE=disabled PORT=9917 STUDENT_GROUP=ТЕСТ-1 WEB_DIR="$PWD/../mini-app/dist"
go run ./cmd/migrate up >/dev/null
psql "$DATABASE_URL" -q -v ON_ERROR_STOP=1 -f ../mini-app/e2e/seed.sql
go build -o "${TMPDIR:-/tmp}/queue-e2e-server" ./cmd/server
exec "${TMPDIR:-/tmp}/queue-e2e-server"
