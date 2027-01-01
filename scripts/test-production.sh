#!/usr/bin/env bash
# Starts compose.yaml on this computer with test settings, then checks HTTPS, the
# database roles, that a backup can be restored, and that it works without Caddy.
# Removes everything afterwards.
set -euo pipefail
cd "$(dirname "$0")/.."

BACKUP_DIR=$(mktemp -d)
export BACKUP_DIR COMPOSE_PROJECT_NAME=myapp-production-test COMPOSE_DISABLE_ENV_FILE=1
export DOMAIN=localhost HTTP_PORT=8480 HTTPS_PORT=8443 PUBLIC_URL=https://localhost:8443
export DB_OWNER_PASSWORD=owner-test DB_APP_PASSWORD=app-test DB_BACKUP_PASSWORD=backup-test
export SMTP_HOST=mail.invalid SMTP_FROM=app@example.com
# Always the whole of compose.yaml: the last part of this test leaves Caddy out.
trap 'COMPOSE_FILE=compose.yaml docker compose down -v --timeout 5 >/dev/null 2>&1; docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c "rm -rf /b/*"; rmdir "$BACKUP_DIR"' EXIT

check() { if "${@:2}" >/dev/null 2>&1; then echo "ok      $1"; else echo "FAILED  $1"; docker compose logs --tail 30 app migrate backup caddy; exit 1; fi; }
# As on another server: the whole folder, which belongs to somebody else.
copy_backups() {
  copies=$(mktemp -d)
  docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine tar -C /b -c . | tar -x -C "$copies"
}
refuses() { ! "$@"; }
eventually() { for _ in {1..20}; do "$@" && return; sleep 0.5; done; return 1; }
sql() { docker compose exec -T -e PGPASSWORD="$2" postgres psql -h 127.0.0.1 -U "$1" -d app -v ON_ERROR_STOP=1 -Atqc "$3"; }
owner() { sql app_owner "$DB_OWNER_PASSWORD" "$1"; }
app_role() { sql app_user "$DB_APP_PASSWORD" "$1"; }
in_files() { docker run --rm --user 65532 --volumes-from "$(docker compose ps -q app)" postgres:18.1-alpine sh -c "cd /files && $1"; }
file=00000000-0000-0000-0000-00000000000f
has_text() { [[ $(in_files "cat $1" 2>/dev/null) == text ]]; }
last_backup() { docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c 'ls -1 /b/*.dump | tail -n 1 | xargs basename'; }
in_postgres() { docker compose exec -T postgres psql -qU app_owner -d postgres -v ON_ERROR_STOP=1 -c "$1"; }
status() { [[ $(curl -sk -o /dev/null -w '%{http_code}' "https://localhost:8443$2") == "$1" ]]; }
records() { [[ $(owner 'SELECT count(*) FROM test_records') == "$1" ]]; }
# What the app sees of the records of two teams: without a team, and with one.
sees_one_team() {
  [[ $(app_role 'SELECT count(*) FROM test_records') == 0 ]] &&
    [[ $(app_role "BEGIN; SET LOCAL app.team_id = '00000000-0000-0000-0000-00000000000a'; SELECT count(*) FROM test_records") == 1 ]]
}

docker compose --progress quiet up -d --build --wait
# Docker does not wait for the certificate that Caddy makes when it starts.
check "HTTPS serves the frontend" eventually status 200 /
check "API asks to sign in" status 401 /api/v1/me
check "security headers are set" bash -c "curl -skI https://localhost:8443/ | grep -qi 'strict-transport-security'"
check "metrics are not public" bash -c "! curl -sk https://localhost:8443/metrics | grep -q http_request"
check "there is a backup from the start" eventually bash -c "docker compose logs backup | grep -q 'backup made'"
copy_backups
check "a backup without files can be restored" scripts/restore.sh "$copies"/*.dump --yes
rm -r "$copies"
check "a record of each of two teams" owner "$(cat scripts/test-server.sql)"
docker compose run --rm migrate >/dev/null 2>&1 # lets the app use the new table
check "app role sees one team at a time" sees_one_team
check "app role cannot change the schema" refuses app_role 'CREATE TABLE x (y int)'
check "the first administrator gets a link" bash -c "docker compose exec -T app /app admin create first@example.com | grep -q '$PUBLIC_URL/link#'"
check "app role cannot fake migrations" refuses app_role 'DELETE FROM goose_db_version'

check "a backup that cannot find the files has failed" bash -c "docker compose run --rm --entrypoint sh backup -c 'find() { false; }; sleep() { exit; }; . /backup.sh' 2>&1 | grep 'backup FAILED'"
# Both are old, so nobody can think that they are just coming in. The second is not in the backup.
newer=00000000-0000-0000-0000-00000000000e
in_files "echo text >$file; touch -d 2026-01-01 $file"
docker compose restart backup >/dev/null 2>&1
sleep 3
backup=$(last_backup)
owner "INSERT INTO files SELECT id, '$newer', 'x.txt', 'text/plain', 5, now() FROM teams WHERE name = 'B'"
in_files "echo text >$newer; touch -d 2026-01-01 $newer"
check "backup is private" docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -c "[ \$(stat -c %a /b/$backup) = 600 ]"
owner "DELETE FROM teams WHERE name = 'A'"
check "data is gone" records 1
docker compose restart app >/dev/null 2>&1
check "the content of a deleted file stays for two days" eventually has_text "$file.gone"
# The database of this backup does not know the file any more. That of one just before can.
docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine rm "/b/files/$file"
docker compose restart backup >/dev/null 2>&1
check "a backup has what was just deleted" eventually docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine test -e "/b/files/$file"
in_files "rm $file.gone"
copy_backups
copy=$copies/$backup
scripts/restore.sh "$copy" --yes >/dev/null
check "a damaged backup is refused" refuses scripts/restore.sh <(head -c 2000 "$copy") --yes
rm -r "$copies"
check "the app can read the file again" has_text "$file"
check "data of both teams is back after restoring" records 2
check "replaced data is kept" docker compose exec -T postgres psql -U app_owner -d before_restore -c 'SELECT 1 FROM test_records'
check "app works after restoring" status 401 /api/v1/me
check "app role still sees one team at a time" sees_one_team
check "app role is still restricted" refuses app_role 'CREATE TABLE x (y int)'

# It was the wrong backup, so back to the data of before.
check "a file that the backup does not know stays for two days" eventually has_text "$newer.gone"
docker compose stop app backup >/dev/null 2>&1
in_postgres 'ALTER DATABASE app RENAME TO wrong; ALTER DATABASE before_restore RENAME TO app'
docker compose --progress quiet up -d --wait
check "the data of before is back" records 1
check "the file of before is back" eventually has_text "$newer"

# The same installation behind another web server.
docker compose rm -sf caddy >/dev/null 2>&1
export COMPOSE_FILE=compose.yaml:compose.own-proxy.yaml APP_PORT=8481
docker compose --progress quiet up -d --wait
check "works without Caddy" [ "$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Forwarded-For: 203.0.113.9' http://127.0.0.1:8481/own-proxy)" = 200 ]
check "Caddy is off" refuses status 200 /
check "own proxy can pass on the visitor's address" bash -c "docker compose logs app | grep own-proxy | grep -q '\"ip\":\"203.0.113.9\"'"
check "only this computer can reach the app" bash -c "docker compose port app 8080 | grep -q '^127.0.0.1:'"
