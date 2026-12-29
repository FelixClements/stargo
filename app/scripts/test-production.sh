#!/usr/bin/env bash
# Starts compose.yaml on this computer with test settings, then checks HTTPS, the
# database roles, and that a backup can be restored. Removes everything afterwards.
set -euo pipefail
cd "$(dirname "$0")/.."

BACKUP_DIR=$(mktemp -d)
export BACKUP_DIR COMPOSE_PROJECT_NAME=myapp-production-test COMPOSE_DISABLE_ENV_FILE=1
export DOMAIN=localhost HTTP_PORT=8480 HTTPS_PORT=8443 PUBLIC_URL=https://localhost:8443
export DB_OWNER_PASSWORD=owner-test DB_APP_PASSWORD=app-test DB_BACKUP_PASSWORD=backup-test
export OIDC_ISSUER=https://sign-in.invalid OIDC_CLIENT_ID=test OIDC_CLIENT_SECRET=test
trap 'docker compose down -v --timeout 5 >/dev/null 2>&1; docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c "rm -f /b/*.dump"; rmdir "$BACKUP_DIR"' EXIT

check() { if "${@:2}" >/dev/null 2>&1; then echo "ok      $1"; else echo "FAILED  $1"; docker compose logs --tail 30 app migrate backup; exit 1; fi; }
refuses() { ! "$@"; }
sql() { docker compose exec -T -e PGPASSWORD="$2" postgres psql -h 127.0.0.1 -U "$1" -d myapp -v ON_ERROR_STOP=1 -Atqc "$3"; }
owner() { sql myapp_owner "$DB_OWNER_PASSWORD" "$1"; }
app_role() { sql myapp_app "$DB_APP_PASSWORD" "$1"; }
status() { [[ $(curl -sk -o /dev/null -w '%{http_code}' "https://localhost:8443$2") == "$1" ]]; }
users() { [[ $(owner 'SELECT count(*) FROM users') == "$1" ]]; }

docker compose --progress quiet up -d --build --wait
check "HTTPS serves the frontend" status 200 /
check "API asks to sign in" status 401 /api/v1/me
check "security headers are set" bash -c "curl -skI https://localhost:8443/ | grep -qi 'strict-transport-security'"
check "metrics are not public" bash -c "! curl -sk https://localhost:8443/metrics | grep -q http_request"
check "app role can read and write data" app_role "INSERT INTO users VALUES (gen_random_uuid(), 'i', 's', 'e', 'n', false, now(), now())"
check "app role cannot change the schema" refuses app_role 'CREATE TABLE x (y int)'
check "app role cannot fake migrations" refuses app_role 'DELETE FROM goose_db_version'

docker compose restart backup >/dev/null 2>&1
sleep 3
backup=$(docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c 'ls -1 /b/*.dump | tail -n 1 | xargs basename')
check "backup is private" docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c "[ \$(stat -c %a /b/$backup) = 600 ]"
owner 'DELETE FROM users'
check "data is gone" users 0
copy=$(mktemp)
docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine cat "/b/$backup" >"$copy"
scripts/restore.sh "$copy" --yes >/dev/null
check "a damaged backup is refused" refuses scripts/restore.sh <(head -c 2000 "$copy") --yes
rm -f "$copy"
check "data is back after restoring" users 1
check "replaced data is kept" docker compose exec -T postgres psql -U myapp_owner -d before_restore -c 'SELECT 1 FROM users'
check "app works after restoring" status 401 /api/v1/me
check "app role works after restoring" app_role 'SELECT count(*) FROM users'
check "app role is still restricted" refuses app_role 'CREATE TABLE x (y int)'
