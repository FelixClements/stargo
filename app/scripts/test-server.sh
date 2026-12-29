#!/usr/bin/env bash
# Installs a download on THIS computer with nginx in front, and checks everything.
# Only for a throwaway machine with systemd, Postgres and nginx:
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
status() { [[ $(curl -s -o /dev/null -w '%{http_code}' -H 'Host: app.example.com' "http://127.0.0.1$2") == "$1" ]]; }
sql() { psql "$(sed -n 's/^DATABASE_URL=//p' $app/app.env)" -v ON_ERROR_STOP=1 -Atqc "$1"; }
users() { [[ $(sql 'SELECT count(*) FROM users') == "$1" ]]; }
as_app() { runuser -u myapp -- "$@"; }
eventually() { for _ in {1..20}; do "$@" && return; sleep 0.5; done; return 1; }

# A sign-in provider that only tells where its sign-in page is.
mkdir -p "$work/provider/.well-known"
echo '{"issuer":"http://127.0.0.1:5556","authorization_endpoint":"https://sign-in.example.com/start","token_endpoint":"https://sign-in.example.com/token","jwks_uri":"https://sign-in.example.com/keys"}' >"$work/provider/.well-known/openid-configuration"
python3 -m http.server 5556 --bind 127.0.0.1 --directory "$work/provider" &>/dev/null &

"$work/server.sh" install
sed -i -e 's|^OIDC_ISSUER=.*|OIDC_ISSUER=http://127.0.0.1:5556|' -e 's|^OIDC_CLIENT_\(.*\)=.*|OIDC_CLIENT_\1=test|' $app/app.env
"$work/server.sh" install
cp "$work/nginx.conf" /etc/nginx/sites-enabled/myapp
systemctl restart nginx

check "nginx serves the frontend" status 200 /
check "API asks to sign in" status 401 /api/v1/me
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
check "app role can read and write data" sql "INSERT INTO users VALUES (gen_random_uuid(), 'i', 's', 'e@example.com', 'n', false, now(), now())"
check "app role cannot change the schema" refuses sql 'CREATE TABLE x (y int)'
check "admin command works" bash -c "$app/app admin revoke-sessions e@example.com | grep -q 'Ended 0 sessions'"

systemctl kill -s KILL myapp
check "app starts again after a crash" eventually status 401 /api/v1/me
check "daily backup is planned" systemctl is-active myapp-backup.timer
rm $app/backups/*
check "backup works" systemctl start myapp-backup.service
backup=$(ls $app/backups/*.dump)
sql 'DELETE FROM users'
head -c 2000 "$backup" >"$work/damaged.dump"
check "a damaged backup is refused" refuses $app/server.sh restore "$work/damaged.dump" --yes
check "app works after a refused backup" eventually status 401 /api/v1/me
check "restore works" $app/server.sh restore "$backup" --yes
check "data is back after restoring" users 1
check "app works after restoring" status 401 /api/v1/me
check "app role is still restricted" refuses sql 'CREATE TABLE x (y int)'

passwords=$(sha256sum $app/app.env $app/pgpass)
check "update works" "$work/server.sh" install
check "an update keeps settings and data" bash -c "echo '$passwords' | sha256sum -c"
check "data is still there after an update" users 1
cp /bin/false "$work/app"
check "a version that cannot start is refused" refuses "$work/server.sh" install
check "the old version still runs" status 401 /api/v1/me
