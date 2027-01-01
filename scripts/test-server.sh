#!/usr/bin/env bash
# Installs a download on THIS computer with nginx in front, and checks everything.
# Only for a throwaway machine with systemd, Postgres, nginx and restic:
#   sudo scripts/test-server.sh bin/myapp-linux-amd64.tar.gz --throwaway
set -euo pipefail

[[ ${2:-} == --throwaway && $EUID == 0 ]] || { sed -n '2,4s/^# //p' "$0" >&2; exit 2; }
work=$(mktemp -d)
chmod 755 "$work"
tar -xzf "$1" -C "$work" --strip-components=1
trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$work"' EXIT

app=/opt/myapp
check() { if "${@:2}" >/dev/null 2>&1; then echo "ok      $1"; else echo "FAILED  $1"; journalctl -u myapp -n 30 --no-pager -o cat; exit 1; fi; }
refuses() { ! "$@"; }
says() { local text=$1; shift; "$@" &>"$work/said" || true; grep -q "$text" "$work/said"; }
status() { [[ $(curl -s -o /dev/null -w '%{http_code}' -H 'Host: app.example.com' "http://127.0.0.1$2") == "$1" ]]; }
sql() { psql "$(sed -n 's/^DATABASE_URL=//p' $app/app.env)" -v ON_ERROR_STOP=1 -Atqc "$1"; }
owner() { PGPASSFILE=$app/pgpass psql "$(sed -nE 's|^DATABASE_URL=(.*)_app:[^@]*@|\1_owner@|p' $app/app.env)" -v ON_ERROR_STOP=1 -Atqc "$1"; }
records() { [[ $(owner 'SELECT count(*) FROM test_records') == "$1" ]]; }
# What the app sees of the records of two teams: without a team, and with one.
sees_one_team() {
  [[ $(sql 'SELECT count(*) FROM test_records') == 0 ]] &&
    [[ $(sql "BEGIN; SET LOCAL app.team_id = '00000000-0000-0000-0000-00000000000a'; SELECT count(*) FROM test_records") == 1 ]]
}
# Makes the account as the page does.
first_administrator() {
  local link; link=$($app/app admin create first@example.com | grep -o 'https://app.example.com/link#.*')
  curl -sf -c "$work/cookies" -H 'Host: app.example.com' -H 'Content-Type: application/json' \
    -d "{\"token\":\"${link#*#}\",\"name\":\"First\",\"password\":\"a long password\"}" http://127.0.0.1/api/v1/sign-in/link/new-account
  [[ $(owner 'SELECT count(*) FROM administrators') == 1 ]]
}
file=files/00000000-0000-0000-0000-00000000000f
as_app() { runuser -u myapp -- "$@"; }
eventually() { for _ in {1..20}; do "$@" && return; sleep 0.5; done; return 1; }

# A sign-in provider that only tells where its sign-in page is.
mkdir -p "$work/provider/.well-known"
echo '{"issuer":"http://127.0.0.1:5556","authorization_endpoint":"https://sign-in.example.com/start","token_endpoint":"https://sign-in.example.com/token","jwks_uri":"https://sign-in.example.com/keys"}' >"$work/provider/.well-known/openid-configuration"
python3 -m http.server 5556 --bind 127.0.0.1 --directory "$work/provider" &>/dev/null &

"$work/server.sh" install
sed -i -e 's|^SIGN_IN=.*|SIGN_IN=both|' -e 's|^SMTP_HOST=.*|SMTP_HOST=mail.invalid|' -e 's|^SMTP_FROM=.*|SMTP_FROM=app@example.com|' \
  -e 's|^OIDC_ISSUER=.*|OIDC_ISSUER=http://127.0.0.1:5556|' -e 's|^OIDC_CLIENT_\(.*\)=.*|OIDC_CLIENT_\1=test|' $app/app.env
"$work/server.sh" install
cp "$work/nginx.conf" /etc/nginx/sites-enabled/myapp
systemctl restart nginx

check "the first backup has the database" bash -c "pg_restore --list $app/backups/*.dump | grep -q goose_db_version"
check "nginx serves the frontend" status 200 /
check "API asks to sign in" status 401 /api/v1/me
head -c 25M /dev/zero >"$work/large"
# The app answers before it has read everything, and nginx can turn that answer into a 502. So look in the log of the app.
curl -s -o /dev/null -H 'Host: app.example.com' -H 'Content-Type: application/octet-stream' --data-binary "@$work/large" http://127.0.0.1/large-file || true
check "nginx lets a file of 25 MB through" eventually bash -c "journalctl -u myapp -o cat | grep -q '\"path\":\"/large-file\"'"
check "sign-in goes to the provider" bash -c "curl -s -o /dev/null -w '%{redirect_url}' -H 'Host: app.example.com' http://127.0.0.1/auth/login | grep -q '^https://sign-in.example.com/start?'"
own_address=$(hostname -I | cut -d' ' -f1)
curl -s -o /dev/null -H 'Host: app.example.com' -H 'X-Forwarded-For: 1.2.3.4' "http://$own_address/from-outside"
check "the app sees the address of the visitor" bash -c "journalctl -u myapp -o cat | grep from-outside | grep -q '\"ip\":\"$own_address\"'"
check "only this computer can reach the app itself" refuses curl -s "http://$own_address:8080/"

check "app does not run as root" bash -c "[ \$(ps -o user= -p \$(systemctl show -P MainPID myapp)) = myapp ]"
check "app cannot read the owner password" refuses as_app cat $app/pgpass
check "other users cannot read the owner password" refuses runuser -u nobody -- cat $app/pgpass
check "app cannot read the backups" refuses as_app ls $app/backups
check "app cannot change its program" refuses as_app touch $app/app
check "other users cannot read the settings" refuses runuser -u nobody -- cat $app/app.env
check "a backup without files can be restored" $app/server.sh restore "$(find $app/backups -name '*.dump' | head -n 1)" --yes
check "a record of each of two teams" owner "$(cat "$(dirname "$0")/test-server.sql")"
check "an update lets the app use a new table" "$work/server.sh" install
check "app role sees one team at a time" sees_one_team
check "app role cannot change the schema" refuses sql 'CREATE TABLE x (y int)'
check "the first administrator gets a link" first_administrator

systemctl kill -s KILL myapp
check "app starts again after a crash" eventually status 401 /api/v1/me
check "daily backup is planned" systemctl is-active myapp-backup.timer
as_app bash -c "echo text >$app/$file; echo text >$app/files/deleted.gone"
rm -r $app/backups/*
touch $app/backups/files # where a folder must be
check "a backup that cannot copy the files has failed" refuses $app/server.sh backup
check "the app can read that it failed" as_app grep -q 'see the log' $app/last-backup
rm $app/backups/*
check "backup works" systemctl start myapp-backup.service
check "the app can read that it is only on this server" as_app grep -qx 'ok, but only on this server' $app/last-backup
backup=$(ls $app/backups/*.dump)
check "a backup has what was just deleted" [ -e $app/backups/files/deleted ]
owner 'DELETE FROM teams'
rm $app/$file
head -c 2000 "$backup" >"$work/damaged.dump"
check "a damaged backup is refused" refuses $app/server.sh restore "$work/damaged.dump" --yes
check "app works after a refused backup" eventually status 401 /api/v1/me
check "restore works" $app/server.sh restore "$backup" --yes
check "data of both teams is back after restoring" records 2
check "the app can read the file again" bash -c "[ \"\$(runuser -u myapp -- cat $app/$file)\" = text ]"
check "other users cannot read the files" refuses runuser -u nobody -- cat $app/$file
check "app role still sees one team at a time" sees_one_team
check "app works after restoring" status 401 /api/v1/me
check "app role is still restricted" refuses sql 'CREATE TABLE x (y int)'

# Another place is here a folder, which restic treats in the same way.
sed -i -e "s|^RESTIC_REPOSITORY=.*|RESTIC_REPOSITORY=$work/other-place|" -e 's|^RESTIC_PASSWORD=.*|RESTIC_PASSWORD=only$the#owner "knows\\n|' $app/backup.env
in_other_place() { RESTIC_REPOSITORY=$work/other-place RESTIC_PASSWORD='only$the#owner "knows\n' restic "$@"; }
check "app cannot read the key of the other place" refuses as_app cat $app/backup.env
check "a backup in another place works" systemctl start myapp-backup.service
check "the app can read that it worked" as_app grep -qx ok $app/last-backup
check "its password is exactly what the file says" in_other_place cat config
check "the other place cannot read it" refuses grep -rqE '^text|PGDMP' "$work/other-place"
snapshot=$($app/server.sh other-place | grep -oE '^[0-9a-f]{8}' | tail -n 1)
rm -r $app/backups $app/$file
owner 'DELETE FROM teams'
check "a backup in another place can be restored" $app/server.sh other-place "$snapshot" --yes
check "its data is back" records 2
check "its file is back" bash -c "[ \"\$(runuser -u myapp -- cat $app/$file)\" = text ]"
# After three weeks without backups, and with backups of another database. Then also after 14 days with one.
day() { date -u -d "$1 days ago" +%Y-%m-%d; }
old_backup() {
  echo old >"$app/backups/$(day "$1")T030000Z.dump"
  echo old >"$app/backups/files/of-$1"
  TZ=UTC touch -d "$(day "$1") 03:00:01" "$app/backups/files/of-$1"
  in_other_place backup --quiet --host https://app.example.com --tag "$2" --time "$(day "$1") 03:00:00" "$app/backups/$(day "$1")T030000Z.dump"
}
has_there() { [[ $(in_other_place snapshots --compact --tag "$1" | grep -c ' 03:00:00 ') == "$2" ]]; }
own=$(in_other_place snapshots --json latest | grep -o 'database of [^"]*' | head -n 1)
for days in 40 30 20; do old_backup $days "$own"; old_backup $days 'database of another server'; done
check "a backup works after weeks without one" $app/server.sh backup
check "it leaves the old ones here" [ -e "$app/backups/$(day 40)T030000Z.dump" -a -e $app/backups/files/of-40 ]
check "it leaves the old ones in the other place" has_there "$own" 3
for days in {1..13}; do old_backup "$days" "$own"; done
# The clock of the server jumps back, to before the oldest of 14 backups.
for day in {10..23}; do echo later >"$app/backups/2099-01-${day}T030000Z.dump"; done
count=$(ls $app/backups | wc -l)
check "a backup with a clock that is wrong has failed" refuses $app/server.sh backup
check "the app can read why" as_app grep -q 'the clock of the server' $app/last-backup
check "nothing is removed here" [ "$(ls $app/backups | wc -l)" = $((count + 1)) -a -e $app/backups/$file ]
check "nothing is removed in the other place" has_there "$own" 16
rm $app/backups/2099-*
check "a backup works after 14 days with one" $app/server.sh backup
check "the older ones are gone here" [ ! -e "$app/backups/$(day 20)T030000Z.dump" -a ! -e $app/backups/files/of-20 -a -e "$app/backups/$(day 13)T030000Z.dump" -a -e $app/backups/files/of-13 ]
check "the older ones are gone in the other place" has_there "$own" 13
check "those of another database are never gone" has_there 'database of another server' 3
# A question to the database that fails is no reason to take this for another database.
owner 'ALTER TABLE goose_db_version RENAME TO gone'
check "a backup that does not know its database has failed" refuses $app/server.sh backup
owner 'ALTER TABLE gone RENAME TO goose_db_version'
# As when the server goes off while restic cleans up: its lock stays there.
(sleep 60 | in_other_place key passwd) &>/dev/null &
eventually bash -c "ls '$work/other-place/locks' | grep -q ."
pkill -KILL restic
check "a lock that was left behind stops a backup" refuses in_other_place backup --quiet /etc/hostname
check "but not the one of the app" $app/server.sh backup
mv "$work/other-place" "$work/gone"
touch "$work/other-place"
check "a backup that cannot reach the other place has failed" refuses $app/server.sh backup
check "the app can read that it failed" as_app grep -q 'could not be copied' $app/last-backup
rm "$work/other-place"
mv "$work/gone" "$work/other-place"

passwords=$(sha256sum $app/app.env $app/pgpass $app/backup.env)
check "update works" "$work/server.sh" install
check "an update keeps settings and data" bash -c "echo '$passwords' | sha256sum -c"
check "data is still there after an update" records 2
# A newer version that changes the database, and then does not start.
mkdir "$work/newer"
cp "$work"/* "$work/newer" 2>/dev/null || true
rm $app/backup.sh # as if the version before did not have it
change="INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true); COMMENT ON TABLE goose_db_version IS '99999 a table is gone'"
printf '#!/bin/sh\n[ "$1" = migrate ] && psql "$MIGRATE_DATABASE_URL" -qc "%s"\n' "$change" >"$work/newer/app"
sed -i 's/^Description=.*/Description=newer/' "$work/newer/myapp.service"
check "a version that does not start gives the old one back, and says what changed" says '99999 a table is gone' "$work/newer/server.sh" install
check "it says to try the app" grep -q 'Try the app now' "$work/said"
check "the old version runs" status 401 /api/v1/me
check "with its own program and service" bash -c "cmp '$work/app' $app/app && cmp '$work/myapp.service' /etc/systemd/system/myapp.service"
systemctl restart myapp
check "it also starts after a restart of the server" eventually status 401 /api/v1/me
# As if a newer version has been here.
owner "$change"
check "an older version refuses a database that it may not know" refuses "$work/server.sh" install
check "the version that was there still runs" status 401 /api/v1/me
check "going back anyway works" "$work/server.sh" install anyway
check "the older version runs" status 401 /api/v1/me
cp /bin/false "$work/app"
check "a version that cannot start is refused" refuses "$work/server.sh" install
check "the old version still runs" status 401 /api/v1/me
