#!/usr/bin/env bash
# Starts compose.yaml on this computer with test settings, then checks HTTPS, the
# database roles, the address of a visitor, alerts, that a backup can be restored, and that it
# works without Caddy.
# Removes everything afterwards.
set -euo pipefail
cd "$(dirname "$0")/.."

BACKUP_DIR=$(mktemp -d)
export BACKUP_DIR COMPOSE_PROJECT_NAME=myapp-production-test COMPOSE_DISABLE_ENV_FILE=1
export DOMAIN=localhost HTTP_PORT=8480 HTTPS_PORT=8443 PUBLIC_URL=https://localhost:8443
export DB_OWNER_PASSWORD=owner-test DB_APP_PASSWORD=app-test DB_BACKUP_PASSWORD=backup-test
export SMTP_HOST=mail.invalid SMTP_FROM=app@example.com ALERT_URL=http://chat:9999/
# Always the whole of compose.yaml: the last part of this test leaves Caddy out.
trap 'docker rm -f $COMPOSE_PROJECT_NAME-chat $COMPOSE_PROJECT_NAME-visitor >/dev/null 2>&1; COMPOSE_FILE=compose.yaml docker compose down -v --timeout 5 >/dev/null 2>&1; docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine find /b -mindepth 1 -delete; rmdir "$BACKUP_DIR"' EXIT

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

# A computer outside this one, with a cable to it, because Docker treats its own networks differently.
# The cable goes when the container goes.
visitor=$COMPOSE_PROJECT_NAME-visitor
start_visitor() {
  docker run -d --name "$visitor" --network none postgres:18.1-alpine sleep 600
  docker run --rm --privileged --pid host --network host postgres:18.1-alpine sh -euc "apk add -q iproute2-minimal
    pid=$(docker inspect -f '{{.State.Pid}}' "$visitor")
    ip link add visitor-test type veth peer name eth0 netns \$pid
    ip addr add 172.30.78.1/24 dev visitor-test
    ip addr add fd6e:2f31:9a4c:78::1/64 dev visitor-test nodad
    ip link set visitor-test up
    nsenter -t \$pid -n sh -euc 'ip addr add 172.30.78.99/24 dev eth0; ip addr add fd6e:2f31:9a4c:78::99/64 dev eth0 nodad
      ip link set eth0 up; ip route add default via 172.30.78.1; ip route add default via fd6e:2f31:9a4c:78::1'"
}
# seen_as <address of this computer> <address of the visitor>
seen_as() {
  docker exec "$visitor" sh -c "echo '$1 localhost' >/etc/hosts; wget -q -T 5 -O /dev/null --no-check-certificate https://localhost:8443/seen-as-$2"
  docker compose logs app | grep "seen-as-$2" | grep -q "\"ip\":\"$2\""
}

# The first backup goes to another place that does not answer, which takes two minutes. The app does not wait for it.
RESTIC_REPOSITORY=rest:http://192.0.2.1/ RESTIC_PASSWORD=test docker compose --progress quiet up -d --build --wait
check "the app starts while the first backup is busy" docker compose exec -T backup grep -qx 'ok, the first backup is being made' /status/backup
docker compose --progress quiet up -d --wait
# Docker does not wait for the certificate that Caddy makes when it starts.
check "HTTPS serves the frontend" eventually status 200 /
check "API asks to sign in" status 401 /api/v1/me
check "security headers are set" bash -c "curl -skI https://localhost:8443/ | grep -qi 'strict-transport-security'"
check "metrics are not public" bash -c "! curl -sk https://localhost:8443/metrics | grep -q http_request"
check "a visitor can come from outside" start_visitor
check "the app sees the address of a visitor" seen_as 172.30.78.1 172.30.78.99
check "the app sees the address of a visitor over IPv6" seen_as fd6e:2f31:9a4c:78::1 fd6e:2f31:9a4c:78::99
docker rm -f "$visitor" >/dev/null
check "a mistake in a page can be sent" curl -skf -H 'Content-Type: application/json' https://localhost:8443/api/v1/browser-errors \
  -d '{"name":"TypeError","message":"x is not defined","stack":"/assets/index.js:1:2","page":"/sign-in"}'
check "a mistake in a page is in the log" bash -c "docker compose logs app | grep -q 'TypeError: x is not defined'"
check "there is a backup from the start" eventually bash -c "docker compose logs backup | grep -q 'backup made'"
copy_backups
check "a backup without files can be restored" scripts/restore.sh "$(ls "$copies"/*.dump | head -n 1)" --yes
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

# A chat that hears about everything.
docker run -d --name $COMPOSE_PROJECT_NAME-chat --network ${COMPOSE_PROJECT_NAME}_web --network-alias chat postgres:18.1-alpine sh -c '
  cat >/answer <<"END"
size=0
while read -r name value && [ "$name" != "$(printf "\r")" ]; do
  if [ "$name" = Content-Length: ]; then size=$(echo "$value" | tr -d "\r"); fi
done
head -c "$size" >>/heard
printf "HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
END
  exec nc -lk -p 9999 -e sh /answer' >/dev/null
chat_heard() { for _ in {1..90}; do docker exec $COMPOSE_PROJECT_NAME-chat grep -q "$1" /heard 2>/dev/null && return; sleep 1; done; return 1; }
check "the app can read that the backups are only on this server" docker compose run --rm --entrypoint grep backup -qx 'ok, but only on this server' /status/backup
check "a test alert can be sent" docker compose exec -T app /app alert
check "the test alert arrives" chat_heard "This is a test"
docker compose run --rm -d --name $COMPOSE_PROJECT_NAME-broken -e PGDATABASE=missing backup >/dev/null 2>&1
check "a backup that fails gives an alert" chat_heard "The last backup failed"
docker rm -f $COMPOSE_PROJECT_NAME-broken >/dev/null

once() { docker compose run --rm -T backup once; }
healthy() { docker compose exec -T backup sh -c "$(docker inspect -f '{{index .Config.Healthcheck.Test 1}}' $COMPOSE_PROJECT_NAME-backup-1)"; }
in_backups() { docker run --rm -v "$BACKUP_DIR:/b" postgres:18.1-alpine sh -euc "cd /b; $1"; }
check "then a backup works" once
check "the backup is healthy" healthy
# The clock of the server jumps back, to before the oldest of 14 backups.
in_backups 'ls >/b/before; for day in $(seq 10 23); do echo later >2099-01-${day}T030000Z.dump; done'
check "a backup with a clock that is wrong has failed" refuses once
check "the app can read why" docker compose exec -T backup grep -q 'the clock of the server' /status/backup
check "it is not healthy" refuses healthy
check "the new backup and all others are still there" in_backups '[ $(ls | grep -c "^20[^9].*dump$") -gt $(grep -c "^20.*dump$" before) ]'
check "the files too" in_backups 'for file in $(ls files); do [ -s "files/$file" ]; done; [ $(ls files | wc -l) -gt 0 ]'
in_backups 'rm 2099-* before'
check "when the clock is right, a backup works" once
docker compose exec -T backup rm /status/backup
check "without a word from the backup, it is not healthy" refuses healthy
check "and with one it is" once

# The same installation behind another web server.
docker compose rm -sf caddy >/dev/null 2>&1
export COMPOSE_FILE=compose.yaml:compose.own-proxy.yaml APP_PORT=8481
docker compose --progress quiet up -d --wait
check "works without Caddy" [ "$(curl -s -o /dev/null -w '%{http_code}' -H 'X-Forwarded-For: 203.0.113.9' http://127.0.0.1:8481/own-proxy)" = 200 ]
check "Caddy is off" refuses status 200 /
check "own proxy can pass on the visitor's address" bash -c "docker compose logs app | grep own-proxy | grep -q '\"ip\":\"203.0.113.9\"'"
check "only this computer can reach the app" bash -c "docker compose port app 8080 | grep -q '^127.0.0.1:'"
