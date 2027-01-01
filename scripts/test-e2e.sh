#!/usr/bin/env bash
# Runs the browser tests against bin/app with its own empty database.
set -euo pipefail
cd "$(dirname "$0")/.."

db() { docker compose -f compose.dev.yaml exec -T postgres psql -qU postgres -c "$1" >/dev/null; }
db 'DROP DATABASE IF EXISTS e2e WITH (FORCE)'
db 'CREATE DATABASE e2e'

set -a
. dev/dev.env
# Every way to sign in, whatever this app chose. New people make an account by themselves.
SIGN_IN=both
SIGN_UP=open
NEW_USERS=own-team
ADDR=127.0.0.1:4100
PUBLIC_URL=http://localhost:4100
# Not that of `make dev`: the app removes the files that its database does not know.
FILES_FOLDER=$(mktemp -d)
DATABASE_URL='postgres://app_dev:dev@localhost:5434/e2e?sslmode=disable'
MIGRATE_DATABASE_URL='postgres://postgres:dev@localhost:5434/e2e?sslmode=disable'
set +a

log=$(mktemp)
bin/app migrate >"$log"
bin/app serve >>"$log" &
server=$!
trap 'kill $server; wait $server || true; rm -rf "$log" "$FILES_FOLDER"' EXIT
for _ in {1..50}; do bin/app health &>/dev/null && break; sleep 0.1; done
npm --prefix e2e test || { echo "--- server log"; tail -n 40 "$log"; exit 1; }
