#!/usr/bin/env bash
# Releases versions of the app to a server of its own, a container with Docker in it, as GitHub does:
# a newer version, versions that do not work, and going back. Then it throws that server away and brings
# everything back on an empty one, with only the backup in the other place.
# Removes everything afterwards.
set -euo pipefail
cd "$(dirname "$0")/.."

name=myapp-release-test port=8543
work=$(mktemp -d)
trap 'docker rm -fv $name-server $name-storage $name-images >/dev/null 2>&1; docker network rm $name >/dev/null 2>&1; docker rmi $(docker images -q "127.0.0.1:5077/myapp" | sort -u) >/dev/null 2>&1; rm -rf "$work"' EXIT

check() { if "${@:2}" >"$work/output" 2>&1; then echo "ok      $1"; else echo "FAILED  $1"; cat "$work/output"; on_server cat failed-release.log 2>/dev/null | tail -n 30; exit 1; fi; }
refuses() { ! "$@"; }
# What GitHub does: the key starts only the script, and the password for the images comes along.
release() { ssh -p 5022 -i "$work/key" -o UserKnownHostsFile="$work/hosts" -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR root@127.0.0.1 "$*" <<<'github secret'; }
on_server() { docker exec -w /opt/myapp $name-server "$@"; }
owner() { on_server docker compose exec -T postgres psql -U app_owner -d app -v ON_ERROR_STOP=1 -Atqc "$1"; }
in_files() { on_server docker run --rm --volumes-from myapp-app-1 postgres:18.1-alpine sh -c "$1"; }
status() { [[ $(curl -sk -o /dev/null -w '%{http_code}' "https://localhost:$port$2") == "$1" ]]; }
runs() { on_server docker compose ps app --format '{{.Image}} {{.Health}}' | grep -qx "images:5000/myapp:$1 healthy" && status 401 /api/v1/me; }
says() { local text=$1; shift; "$@" >"$work/said" 2>&1 || { cat "$work/said"; return 1; }; cat "$work/said"; grep -q "$text" "$work/said"; }
fails_with() { local text=$1; shift; ! "$@" >"$work/said" 2>&1 || return 1; cat "$work/said"; grep -q "$text" "$work/said"; }
in_storage() { docker exec $name-storage sh -c "$1"; }

in_backup() { on_server docker compose run --rm -T --no-deps --entrypoint sh backup -euc "day() { date -u -d @\$((\$(date +%s) - \$1 * 86400)) \"+%Y-%m-%d\"; }; $1" 2>"$work/errors" || { cat "$work/errors"; return 1; }; }
# Backups of so many days ago, as this server would have made them, here and in the other place.
old_backups() {
  in_backup "database=\$(restic snapshots --json latest | grep -o 'database of [^\"]*')
    for days in $*; do
      echo old >/backups/\$(day \$days)T030000Z.dump
      echo old >/backups/files/of-\$days; touch -d \"\$(day \$days) 03:00:01\" /backups/files/of-\$days
      restic backup --quiet --host \"\$PUBLIC_URL\" --tag \"\$database\" --time \"\$(day \$days) 03:00:00\" /backups/\$(day \$days)T030000Z.dump
    done"
}
has_here() { in_backup "for days in $*; do test -e /backups/\$(day \$days)T030000Z.dump; test -e /backups/files/of-\$days; done"; }
has_there() { in_backup "restic snapshots --compact >/tmp/list; for days in $*; do grep -q \" \$(day \$days) 03:00:00 \" /tmp/list; done"; }

# image <version> <folder>: builds the app in that folder, as the workflow does.
image() { docker build --quiet --tag "127.0.0.1:5077/myapp:$1" "$2" >/dev/null && DOCKER_CONFIG=$work docker push --quiet "127.0.0.1:5077/myapp:$1" >/dev/null; }
migration() { printf -- '-- +goose Up\n%s\n' "$2" >"$work/next/db/migrations/$1.sql"; }

# start_server <password of the database> <folder for backups>: an empty server, with only the settings, the script and the key.
start_server() {
  docker rm -fv $name-server >/dev/null 2>&1 || true
  : >"$work/hosts"
  docker run -d --name $name-server --privileged --network $name -e DOCKER_TLS_CERTDIR= -p 127.0.0.1:5022:22 -p 127.0.0.1:$port:443 \
    $name --insecure-registry images:5000 >/dev/null
  for _ in {1..60}; do docker exec $name-server docker info &>/dev/null && break; sleep 1; done
  docker save postgres:18.1-alpine caddy:2.11.9-alpine restic/restic:0.20.0 | docker exec -i $name-server docker load >/dev/null
  docker exec $name-server sh -euc "mkdir -p /opt/myapp/scripts /root/.ssh; ssh-keygen -A >/dev/null; /usr/sbin/sshd
    echo 'restrict,command=\"/opt/myapp/scripts/deploy.sh\" $(cat "$work/key.pub")' >/root/.ssh/authorized_keys"
  docker cp -q scripts/deploy.sh $name-server:/opt/myapp/scripts/
  docker exec -i -w /opt/myapp $name-server sh -c 'umask 077; cat >.env' <<END
DOMAIN=localhost
PUBLIC_URL=https://localhost:$port
DB_OWNER_PASSWORD=owner-$1
DB_APP_PASSWORD=app-$1
DB_BACKUP_PASSWORD=backup-$1
SMTP_HOST=mail.invalid
SMTP_FROM=app@example.com
RESTIC_REPOSITORY=s3:http://storage.example:9000/backups
RESTIC_PASSWORD='only\$the#owner knows'
BACKUP_DIR=$2
AWS_ACCESS_KEY_ID=key
AWS_SECRET_ACCESS_KEY=secret
IMAGE=images:5000/myapp
END
}

echo "building versions of the app..."
docker network create $name >/dev/null
docker build --quiet --tag $name - >/dev/null <<<$'FROM docker:29.10.2-dind\nRUN apk add --no-cache bash openssh-server'
for needed in postgres:18.1-alpine caddy:2.11.9-alpine restic/restic:0.20.0; do docker image inspect $needed &>/dev/null || docker pull --quiet $needed >/dev/null; done
ssh-keygen -q -t ed25519 -N '' -f "$work/key"
mkdir "$work/images"
echo "github:$(docker run --rm caddy:2.11.9-alpine caddy hash-password --plaintext secret)" >"$work/images/users"
docker run -d --name $name-images --network $name --network-alias images -p 127.0.0.1:5077:5000 -v "$work/images:/auth:ro" \
  -e REGISTRY_AUTH=htpasswd -e REGISTRY_AUTH_HTPASSWD_REALM=test -e REGISTRY_AUTH_HTPASSWD_PATH=/auth/users registry:3.1.5 >/dev/null
docker run -d --name $name-storage --network $name --network-alias storage.example rclone/rclone:1.76.1 serve s3 --addr :9000 --auth-key key,secret /data >/dev/null
sleep 2
DOCKER_CONFIG=$work docker login 127.0.0.1:5077 --username github --password-stdin <<<secret &>/dev/null

image test-1-0000001 .
mkdir "$work/next"
git ls-files -co --exclude-standard | while read -r file; do [[ ! -f $file ]] || echo "$file"; done | tar -c -T - | tar -x -C "$work/next"
sed -i 's/encode zstd gzip/&\n\theader X-Version 2/' "$work/next/deploy/Caddyfile"
migration 00097_second 'ALTER TABLE teams ADD COLUMN test_second text;'
image 2-0000002 "$work/next"
# Starts, and stops at once.
docker build --quiet --tag 127.0.0.1:5077/myapp:3-0000003 - >/dev/null <<<$'FROM 127.0.0.1:5077/myapp:2-0000002\nCMD ["health"]'
DOCKER_CONFIG=$work docker push --quiet 127.0.0.1:5077/myapp:3-0000003 >/dev/null
migration 00098_third $'-- risky: nothing uses this column, which only a test has\nALTER TABLE teams DROP COLUMN test_second;'
image 4-0000004 "$work/next"
docker build --quiet --tag 127.0.0.1:5077/myapp:7-0000007 - >/dev/null <<<$'FROM 127.0.0.1:5077/myapp:4-0000004\nCMD ["health"]'
DOCKER_CONFIG=$work docker push --quiet 127.0.0.1:5077/myapp:7-0000007 >/dev/null
migration 00099_fourth 'SELECT 1 / 0;'
image 5-0000005 "$work/next"
# Needs something that does not exist, as when the network is down.
sed -i 's/FROM caddy:.*/FROM images.invalid\/caddy/' "$work/next/compose.yaml"
image 6-0000006 "$work/next"

start_server one ./backups
on_server sh -c 'echo STAGING= >>.env; cp .env /before.env'
check "a first release that does not start is refused" fails_with "the files are as before" release deploy 3-0000003
check "nothing of it stays" on_server sh -c 'cmp .env /before.env && [ "$(ls)" = "$(printf "backups\nfailed-release.log\nscripts")" ] && [ -z "$(docker ps -aq)" ]'
check "production refuses a version that staging has not tried" fails_with "has not worked on staging" release deploy test-1-0000001
on_server sh -c 'echo STAGING=yes >>.env'
check "the first release works" release deploy test-1-0000001
check "the app runs" runs test-1-0000001
check "the key can do nothing else" refuses release cat .env
check "the key cannot add a command" refuses release "deploy 2-0000002;id"
check "a version that does not exist changes nothing" fails_with "Did it work on staging" release deploy 9-9999999
check "the server does not keep the password for the images" refuses on_server grep -rq auth /root/.docker

owner "INSERT INTO teams (id, name, is_shared, created_at) VALUES ('00000000-0000-0000-0000-00000000000a', 'before the release', false, now())"
in_files 'echo text >/files/00000000-0000-0000-0000-00000000000f; chown 65532 /files/*'
backups=$(on_server sh -c 'ls backups/*.dump | wc -l')
check "a newer version works" release deploy 2-0000002
check "the newer version runs" runs 2-0000002
check "the migration ran" owner 'SELECT test_second FROM teams'
check "the settings of Caddy are of the newer version" bash -c "curl -skI https://localhost:$port/ | grep -qi 'x-version: 2'"
check "there is a backup from before the release" on_server sh -c "[ \$(ls backups/*.dump | wc -l) -gt $backups ]"

check "going back works after a migration" release back
check "the older version runs" runs test-1-0000001
check "the settings of Caddy are of the older version" refuses bash -c "curl -skI https://localhost:$port/ | grep -qi 'x-version: 2'"
check "going back leaves the data alone" owner 'SELECT test_second FROM teams'
# GitHub goes away while the release waits for the database.
owner 'BEGIN; LOCK TABLE goose_db_version; SELECT pg_sleep(10)' >/dev/null &
sleep 2
release deploy 2-0000002 &>/dev/null &
sleep 5
pkill -KILL -f "$work/key"
on_server pkill -HUP -f scripts/deploy.sh
check "the newer version can come back, also when the connection breaks" on_server sh -c 'for i in $(seq 60); do [ "$(tail -n 1 releases)" != 2-0000002 ] || exit 0; sleep 1; done; exit 1'
check "the newer version runs again" runs 2-0000002

check "a version that does not start is refused" fails_with "the old one is back" release deploy 3-0000003
check "the version before it is back" runs 2-0000002
started=$(on_server docker inspect -f '{{.State.StartedAt}}' myapp-app-1)
check "a version whose migration fails is refused" fails_with "the old version still runs" release deploy 5-0000005
check "the version before it never stopped" [ "$(on_server docker inspect -f '{{.State.StartedAt}}' myapp-app-1)" = "$started" ]
check "the log of what went wrong is on the server" on_server grep -q 'division by zero' failed-release.log
check "GitHub sees what did change" grep -q 'These migrations worked, and stay: 00098_third.sql' "$work/said"
check "and why it can be a problem" grep -q 'Try the app now.* 00098 nothing uses this column' "$work/said"
check "the version before it can start again" on_server docker compose up -d --wait
check "a version that does not start, after a risky migration" fails_with "Try the app now.* 00098 nothing uses this column" release deploy 7-0000007
check "the version before it is back again" runs 2-0000002
check "an even older version still refuses" fails_with "00098 nothing uses this column" release back
started=$(on_server docker inspect -f '{{.State.StartedAt}}' myapp-app-1)

files() { on_server sh -euc 'find .env compose.yaml deploy scripts -type f -exec sha256sum {} + | sort'; }
before=$(files)
check "a version that cannot be prepared is refused" fails_with "nothing was changed" release deploy 6-0000006
check "the files are still of the version that runs" [ "$(files)" = "$before" ]
check "the version before it never stopped" [ "$(on_server docker inspect -f '{{.State.StartedAt}}' myapp-app-1)" = "$started" ]

# After this, nothing runs: also not the database, which the backup needs.
on_server docker compose down 2>/dev/null
backups=$(on_server sh -c 'ls backups/*.dump | wc -l')
check "a release with a risky migration works, also when the app was off" release deploy 4-0000004
check "there is a backup from before it" on_server sh -c "for i in 1 2 3 4 5 6 7 8 9; do [ \$(ls backups/*.dump | wc -l) -lt $((backups + 2)) ] || exit 0; sleep 1; done; exit 1" # and one from the start
check "going back past it stops, and says why" fails_with "00098 nothing uses this column" release back
check "the newer version still runs" runs 4-0000004
check "going back anyway works" release back anyway
check "the older version runs" runs 2-0000002
check "the older version can start again" on_server docker compose up -d --wait

check "the other place has backups" in_storage 'ls /data/backups/snapshots | grep -q .'
check "the other place cannot read them" refuses in_storage "grep -rqE 'PGDMP|before the release|^text' /data"
owner "UPDATE teams SET name = 'after the release'"
check "its password is exactly what .env says" on_server docker compose run --rm -T -e 'RESTIC_PASSWORD=only$the#owner knows' --entrypoint restic backup cat config
# As when the server goes off while restic cleans up: its lock stays there.
on_server docker compose exec -T backup sh -c '(sleep 60 | restic key passwd) & for i in $(seq 20); do sleep 0.5; restic list locks --no-lock | grep -q . && break; done; killall -KILL restic' &>/dev/null || true
check "a lock that was left behind stops restic" refuses on_server docker compose exec -T backup restic check
check "but not a backup" on_server docker compose exec -T backup sh /backup.sh once
healthy() { on_server docker compose exec -T backup sh -c "$(on_server docker inspect -f '{{index .Config.Healthcheck.Test 1}}' myapp-backup-1)"; }
check "the backup is healthy" healthy
check "there are backups of before three weeks without one" old_backups 40 30 20
check "the next backup works" on_server docker compose run --rm -T backup once
check "it leaves the old ones here" has_here 40 30 20
check "it leaves the old ones in the other place" has_there 40 30 20
snapshot=$(on_server docker compose run --rm -T --entrypoint restic backup snapshots --json latest 2>/dev/null | grep -o '"short_id":"[^"]*' | cut -d'"' -f4)
docker stop -t 1 $name-storage >/dev/null
check "no release without a backup, and GitHub does not see why" fails_with "^error: there is no backup, so nothing was changed" release deploy 2-0000002
check "GitHub does not see where the backups are" refuses grep -q storage "$work/said"
check "a backup without the other place has failed" refuses on_server docker compose run --rm -T backup once
check "the backup is not healthy" refuses healthy
check "the app can read that" says 'could not be copied to the other place' on_server docker compose run --rm -T --entrypoint cat backup /status/backup
docker start $name-storage >/dev/null

echo "the server is gone. An empty one takes its place..."
start_server two ./other/backups
check "the app works on the new server" release deploy 2-0000002
check "it has no data" [ -z "$(owner 'SELECT name FROM teams')" ]
check "nobody can open the backups with another password" refuses on_server docker compose run --rm -T -e RESTIC_PASSWORD=other --entrypoint restic backup snapshots
check "the new server leaves the backups of the old one alone" has_there 40 30 20
check "the list has the backup of the old server" says "$snapshot" on_server scripts/restore.sh other-place
check "the backup in the other place can be restored" on_server scripts/restore.sh other-place "$snapshot" --yes
check "the data is back" [ "$(owner 'SELECT name FROM teams')" = 'after the release' ]
check "the file is back" [ "$(in_files 'cat /files/00000000-0000-0000-0000-00000000000f')" = text ]
check "the app runs with it" runs 2-0000002

check "there are backups of more than 14 days" old_backups 40 39 38 37 36 35 34 33 32 31 30 29 28 27 26
check "the next backup works" on_server docker compose run --rm -T backup once
# The other place also has one of 20 days ago, of the old server.
check "the newest 14 days stay here" has_here 38 32 26
check "the newest 14 days stay in the other place" has_there 37 32 26
# The app itself has the file of 40 days ago again, because that was in the restored backup.
check "older ones are gone here" in_backup '! test -e /backups/$(day 40)T030000Z.dump && ! test -e /backups/$(day 39)T030000Z.dump && ! test -e /backups/files/of-39'
check "a file that the app has stays" in_backup 'test -e /files/of-40 && test -e /backups/files/of-40'
check "older ones are gone in the other place, also of the old server" refuses has_there 40
