#!/usr/bin/env bash
# Runs the app on a Linux server with systemd and Postgres, without Docker.
#   sudo ./server.sh install                       Install, or update to the version in this folder
#   sudo ./server.sh install anyway                The same for an older version that refuses the database
#   sudo /opt/myapp/server.sh backup               Make a backup now. This also happens every day
#   sudo /opt/myapp/server.sh restore <file>       Replace all data with a backup
#   sudo /opt/myapp/server.sh other-place [<ID>]   Show the backups in the other place, or restore one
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
# How the last backup went. The app sends an alert when it does not begin with "ok".
BACKUP_STATUS=$folder/last-backup
# The web server on this computer may tell the app the address of the visitor.
TRUSTED_PROXIES=127.0.0.1/32 ::1/128
DATABASE_URL=postgres://${database}_app:$app@127.0.0.1:$PGPORT/$database

SETTINGS
  printf '127.0.0.1:%s:*:%s:%s\n' "$PGPORT" "${database}_owner" "$owner" "$PGPORT" "${database}_backup" "$backup" >"$PGPASSFILE"
}

migrate() { MIGRATE_DATABASE_URL=postgres://${database}_owner@127.0.0.1:$PGPORT/$database "$1" migrate "${@:2}"; }

setting() { sed -n "s/^$1=//p" "$2" | tail -n 1; }

# These settings are in a file of root, not of the app. They are text: nothing in it runs as a command.
backup_settings() {
  local lines
  mapfile -t lines < <(grep -E '^[A-Z_][A-Z0-9_]*=' $folder/backup.env)
  export RESTIC_CACHE_DIR=$folder/restic-cache "${lines[@]}"
}
restic() { (backup_settings; command restic "$@"); }

# backup <folder>: with the script of that version.
backup() {
  (
    backup_settings
    BACKUP_DAYS=$(setting BACKUP_DAYS $folder/app.env) PUBLIC_URL=$(setting PUBLIC_URL $folder/app.env)
    export BACKUP_DAYS=${BACKUP_DAYS:-14} PUBLIC_URL PGUSER=${database}_backup PGDATABASE=$database
    BACKUPS=$folder/backups FILES=$folder/files STATUS=$folder/last-backup bash "$1/backup.sh" once
  )
}

create_backup_settings() {
  # Private before there is anything in it. An access list on /opt can overrule umask.
  install -m 600 /dev/null $folder/backup.env
  cat >$folder/backup.env <<'SETTINGS'
# Another place for the backups: storage that works like S3, or a server with rest-server of restic.
# This needs the program restic: apt install restic
#   s3:https://s3.example.com/my-backups   or   rest:https://name:password@backup.example.com/my-app
# A backup is encrypted with RESTIC_PASSWORD before it leaves this server. Make it with: openssl rand -hex 24
# KEEP THESE SETTINGS IN YOUR PASSWORD MANAGER TOO. Without this password nobody can ever open the backups.
# Everything after = counts, so do not put quotes around it.
RESTIC_REPOSITORY=
RESTIC_PASSWORD=
AWS_ACCESS_KEY_ID=
AWS_SECRET_ACCESS_KEY=
AWS_DEFAULT_REGION=
SETTINGS
}

wait_until_ready() {
  for _ in {1..30}; do "$folder/app" health &>/dev/null && return; sleep 1; done
  journalctl -u $name -n 20 --no-pager -o cat >&2
  echo "error: the app does not answer. The last lines of its log are above." >&2
  return 1
}

# Everything that belongs to one version of the app.
programs=(app server.sh backup.sh) units=($name.service $name-backup.service $name-backup.timer)

# The ones of these that are there: an older version can miss one.
there() { ls -d "$@" 2>/dev/null; }

# start_version <folder>: puts the version in that folder in use. A program that runs cannot be
# overwritten, but it can be replaced.
start_version() {
  install -m 755 $(there "${programs[@]/#/$1/}") -t $folder/next && mv $folder/next/* $folder &&
    install -m 644 $(there "${units[@]/#/$1/}") -t /etc/systemd/system && systemctl daemon-reload &&
    systemctl enable --quiet $name && systemctl enable --quiet --now $name-backup.timer && systemctl restart $name && wait_until_ready
}

install_app() {
  local old=
  [[ $here != "$folder" ]] || stop "run this from the folder of the version that you downloaded"
  command -v systemctl >/dev/null || stop "this server does not use systemd"
  { command -v psql && id postgres; } &>/dev/null || stop "Postgres is missing. On Debian and Ubuntu: apt install postgresql"
  systemctl enable --quiet --now postgresql
  id $name &>/dev/null || useradd --system --user-group --no-create-home --home-dir $folder --shell /usr/sbin/nologin $name
  install -d -m 755 $folder
  install -d -m 700 $folder/backups $folder/new $folder/next
  install -d -m 700 -o $name -g $name $folder/files
  [[ -e $folder/last-backup ]] || install -m 644 /dev/null $folder/last-backup
  [[ -e $folder/backup.env ]] || create_backup_settings
  if [[ ! -e $PGPASSFILE ]]; then
    create_database
    echo "The database is ready. Now fill in $folder/app.env and run this command again."
    return
  fi
  install -m 755 "${programs[@]/#/$here/}" "${units[@]/#/$here/}" -t $folder/new
  # The running version stays in use when one of these steps fails.
  [[ ! -e $folder/app ]] || backup $folder/new
  cp $folder/new/app $folder/app.new # next to its settings
  migrate $folder/app.new "$@" || stop "the migrations did not work, so the programs stay as they were. The log above says what did change in the database"
  rm $folder/app.new
  if [[ -e $folder/app ]]; then
    old=$folder/before
    rm -rf $old && install -d -m 700 $old
    cp $(there "${programs[@]/#/$folder/}" "${units[@]/#//etc/systemd/system/}") $old
  fi
  if ! start_version $folder/new; then
    [[ -n $old ]] && start_version $old || stop "the app does not run"
    # The new version can have changed the database already. This says what the old one may miss.
    migrate $folder/app anyway || true
    stop "the new version does not start, so the old one is back. Try the app now, above all when there is a line \"this version starts anyway\" above"
  fi
  # Before, there was no database yet.
  [[ -n $old ]] || backup $folder
  echo "The app runs at $(setting ADDR $folder/app.env), for the web server on this computer."
}

from_other_place() {
  local path
  if [[ $# == 0 ]]; then
    restic snapshots
    echo "Look at the time and the size, because a new server also stores backups there. Then: sudo $folder/server.sh other-place <ID>"
    return
  fi
  path=$(restic snapshots --json "$1" | grep -o "$folder/backups/[^\"]*\.dump" | head -n 1) || stop "no backup $1 in the other place"
  restic restore --quiet "$1" --target /
  restore "$path" "${@:2}"
}

restore() {
  local file=$1 answer files path copy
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
    for path in "$files"/*; do
      copy=$folder/files/${path##*/}
      [[ -e $path && ! -e $copy ]] || continue
      # As root, so never through a link that the app made.
      cp --remove-destination "$path" "$copy.part"
      mv "$copy.part" "$copy"
    done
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
  "install 1" | "install 2") install_app "${@:2}" ;;
  "backup 1") backup $folder ;;
  "restore 2" | "restore 3") restore "${@:2}" ;;
  "other-place 1" | "other-place 2" | "other-place 3") from_other_place "${@:2}" ;;
  *) sed -n '2,7s/^# \{0,1\}//p' "$0" >&2; exit 2 ;;
esac
