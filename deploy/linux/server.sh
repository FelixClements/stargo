#!/usr/bin/env bash
# Runs the app on a Linux server with systemd and Postgres, without Docker.
#   sudo ./server.sh install                       Install, or update to the version in this folder
#   sudo /opt/myapp/server.sh backup               Make a backup now. This also happens every day
#   sudo /opt/myapp/server.sh restore <file>       Replace all data with a backup
set -euo pipefail
umask 077

name=myapp
folder=/opt/$name
# Postgres accepts this without quotes, also when the app is called my-app or order.
database=${name//-/_}_db
here=$(cd "$(dirname "$0")" && pwd)

stop() { echo "error: $1" >&2; exit 1; }

# The passwords of the owner and backup roles are in this file, which only root can read.
export PGPASSFILE=$folder/pgpass PGHOST=127.0.0.1
[[ ! -r $PGPASSFILE ]] || PGPORT=$(head -n 1 "$PGPASSFILE" | cut -d: -f2)
export PGPORT=${PGPORT:-5432}

create_database() {
  local owner app backup
  owner=$(openssl rand -hex 24) app=$(openssl rand -hex 24) backup=$(openssl rand -hex 24)
  PGPORT=$(cd / && runuser -u postgres -- env -u PGHOST -u PGPASSFILE -u PGPORT psql -Atqc 'SHOW port')
  # Through standard input, so that the passwords are not visible in the list of processes.
  (cd / && runuser -u postgres -- env -u PGHOST -u PGPASSFILE psql -q -v ON_ERROR_STOP=1) <<SQL
BEGIN;
CREATE ROLE ${database}_owner LOGIN CREATEDB PASSWORD '$owner';
CREATE ROLE ${database}_app LOGIN PASSWORD '$app';
CREATE ROLE ${database}_backup LOGIN BYPASSRLS PASSWORD '$backup';
GRANT pg_read_all_data TO ${database}_backup;
COMMIT;
CREATE DATABASE $database OWNER ${database}_owner;
SQL
  # Private before there is anything in them. An access list on /opt can overrule umask.
  install -m 640 -g $name /dev/null $folder/app.env
  install -m 600 /dev/null "$PGPASSFILE"
  { cat <<SETTINGS; cat "$here/settings.env.example"; } >"$folder/app.env"
# Settings of the app. After a change: systemctl restart $name
ADDR=127.0.0.1:8080
# How the last backup went. The app sends an alert when it is not "ok".
BACKUP_STATUS=$folder/last-backup
# The web server on this computer may tell the app the address of the visitor.
TRUSTED_PROXIES=127.0.0.1/32 ::1/128
DATABASE_URL=postgres://${database}_app:$app@127.0.0.1:$PGPORT/$database

SETTINGS
  printf '127.0.0.1:%s:*:%s:%s\n' "$PGPORT" "${database}_owner" "$owner" "$PGPORT" "${database}_backup" "$backup" >"$PGPASSFILE"
}

migrate() { MIGRATE_DATABASE_URL=postgres://${database}_owner@127.0.0.1:$PGPORT/$database "$1" migrate; }

wait_until_ready() {
  for _ in {1..30}; do "$folder/app" health &>/dev/null && return; sleep 1; done
  journalctl -u $name -n 20 --no-pager -o cat >&2
  stop "the app does not answer. The last lines of its log are above."
}

install_app() {
  [[ $here != "$folder" ]] || stop "run this from the folder of the version that you downloaded"
  command -v systemctl >/dev/null || stop "this server does not use systemd"
  { command -v psql && id postgres; } &>/dev/null || stop "Postgres is missing. On Debian and Ubuntu: apt install postgresql"
  systemctl enable --quiet --now postgresql
  id $name &>/dev/null || useradd --system --user-group --no-create-home --home-dir $folder --shell /usr/sbin/nologin $name
  install -d -m 755 $folder
  install -d -m 700 $folder/backups
  install -d -m 700 -o $name -g $name $folder/files
  install -d -m 700 $folder/new
  [[ -e $folder/last-backup ]] || install -m 644 /dev/null $folder/last-backup
  install -m 755 "$here/server.sh" "$here/app" -t $folder/new
  if [[ ! -e $PGPASSFILE ]]; then
    create_database
    rm -r $folder/new
    echo "The database is ready. Now fill in $folder/app.env and run this command again."
    return
  fi
  # The running version stays in use when one of these steps fails.
  backup
  mv $folder/new/app $folder/app.new
  migrate $folder/app.new
  mv $folder/app.new $folder/app
  mv $folder/new/server.sh $folder/server.sh
  rmdir $folder/new
  install -m 644 "$here/$name.service" "$here/$name-backup.service" "$here/$name-backup.timer" /etc/systemd/system
  systemctl daemon-reload
  systemctl enable --quiet --now $name-backup.timer
  systemctl enable --quiet $name
  systemctl restart $name
  wait_until_ready
  echo "The app runs at $(sed -n 's/^ADDR=//p' $folder/app.env), for the web server on this computer."
}

# Copies files that people added. They never change, so each one is copied once, for all backups together.
# A copy gets the time of the last backup that needs it. What somebody deleted in the last two days ends
# with .gone, and the database in this backup can still know it.
copy_files() {
  local path copy
  find "$1" -type f ! -name '*.part' | while read -r path; do
    copy=$2/$(basename "$path" .gone)
    if [[ -e $copy ]]; then touch "$copy"; continue; fi
    # As root, so never through a link that the app made.
    cp --remove-destination "$path" "$copy.part"
    mv "$copy.part" "$copy"
  done
}

backup() {
  local file days
  # The app reads this, and sends an alert when it is not "ok".
  trap 'echo "see: journalctl -u '$name-backup'" >$folder/last-backup' EXIT
  file=$folder/backups/$(date -u +%Y-%m-%dT%H%M%SZ).dump
  days=$(sed -n 's/^BACKUP_DAYS=//p' $folder/app.env)
  pg_dump -U ${database}_backup -d $database --format=custom --file="$file.part"
  # After the database: then the files are at least those that it knows.
  install -d -m 700 $folder/backups/files
  copy_files $folder/files $folder/backups/files
  mv "$file.part" "$file"
  trap - EXIT
  echo ok >$folder/last-backup
  echo "backup made: $file"
  find $folder/backups -type f -mtime "+${days:-14}" -delete
}

restore() {
  local file=$1 answer files
  files=$(dirname "$1")/files
  [[ -r $file ]] || stop "cannot read $file"
  if [[ ${2:-} != --yes ]]; then
    read -rp "This replaces ALL current data with $file. Type yes to continue: " answer
    [[ $answer == yes ]] || exit 1
  fi
  # Refuse an unreadable file before touching the current data.
  pg_restore --list "$file" >/dev/null
  # Whatever happens, start the app again. After an error it still has the current data.
  trap 'systemctl start $name' EXIT
  systemctl stop $name
  local sql=(psql -q -U "${database}_owner" -d postgres -v ON_ERROR_STOP=1)
  "${sql[@]}" -c "DROP DATABASE IF EXISTS ${database}_restoring" -c "CREATE DATABASE ${database}_restoring"
  pg_restore -U ${database}_owner -d ${database}_restoring --no-owner --no-privileges --exit-on-error "$file"
  if [[ -d $files ]]; then
    copy_files "$files" $folder/files
    chown -R $name:$name $folder/files
  else
    echo "warning: there is no folder $files, so only the data is restored" >&2
  fi
  # Swap only after the backup was loaded completely. Both names change together or not at all.
  "${sql[@]}" -c "DROP DATABASE IF EXISTS ${database}_before_restore" \
    -c "ALTER DATABASE $database RENAME TO ${database}_before_restore; ALTER DATABASE ${database}_restoring RENAME TO $database"
  # Also gives the app role its access again.
  migrate $folder/app
  systemctl start $name
  wait_until_ready
  echo "Restored $file. The replaced data is in the database ${database}_before_restore until the next restore."
}

[[ $EUID == 0 ]] || stop "run this with sudo"
case "${1:-} $#" in
  "install 1") install_app ;;
  "backup 1") backup ;;
  "restore 2" | "restore 3") restore "${@:2}" ;;
  *) sed -n '2,5s/^# \{0,1\}//p' "$0" >&2; exit 2 ;;
esac
