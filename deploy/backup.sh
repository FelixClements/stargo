#!/bin/sh
# Makes a backup now and then every day, or only now with `once`. Only the owner can read the files.
# The container of the backup runs this, and server.sh on Linux.
set -euo pipefail
umask 077
: "${BACKUPS:=/backups}" "${FILES:=/files}" "${STATUS:=/status/backup}"

# The files that people add never change, so each one is copied once, for all backups together. A copy
# gets the time of the last backup that needs it. What somebody deleted in the last two days ends with
# .gone, and the database in this backup can still know it.
copy_files() {
  mkdir -p "$BACKUPS/files"
  find "$FILES" -type f ! -name '*.part' | while read -r path; do
    copy=$BACKUPS/files/$(basename "$path" .gone)
    if [ -e "$copy" ]; then touch "$copy"; else cp "$path" "$copy.part" && mv "$copy.part" "$copy"; fi || exit 1
  done
}

# Keeps the last 14 days that have a backup. It does not look at how old they are: after weeks without
# backups, the first new one would otherwise remove all others.
clean() {
  cd "$BACKUPS" || return
  oldest=$(ls | grep '^[0-9-]*T[0-9]*Z\.dump$' | cut -c1-10 | sort -ru | head -n "$BACKUP_DAYS" | tail -n 1)
  ls | grep '^[0-9-]*T[0-9]*Z\.dump$' | awk -v oldest="$oldest" '$0 < oldest' | xargs -r rm
  # A file has the time of the last backup that needs it.
  TZ=UTC touch -d "$oldest 00:00:00" .oldest
  find files -type f ! -newer .oldest -delete
  find . -name '*.part' -mtime +1 -delete
}

# restic encrypts everything before it leaves this server. What is there already is not sent again. It
# keeps trying for a quarter of an hour, which is too long when the other place cannot be reached at all.
# When it is killed, its lock stays there and stops everything else. `unlock` removes it after half an hour.
# It cleans up in the same way, and only the backups of this database, which have the time when it was made.
# So a new server, whose database is still empty, leaves those of the old one alone. After restoring one,
# the database is the old one again. Before the first migration there is no time.
copy_to_other_place() {
  made="database of $(psql -Atqc "SELECT to_char(min(tstamp), 'YYYY-MM-DD HH24:MI:SS.US') FROM goose_db_version" 2>/dev/null || echo nobody)"
  { timeout 60 restic init >/dev/null 2>&1 || timeout 60 restic unlock --quiet; } &&
    restic backup --quiet --host "$PUBLIC_URL" --tag "$made" "$1" "$BACKUPS/files" &&
    restic forget --quiet --host "$PUBLIC_URL" --tag "$made" --group-by host --keep-within "${BACKUP_DAYS}d" --keep-daily "$BACKUP_DAYS" --prune
}

# The app reads this, and sends an alert when it does not begin with "ok".
tell() { (umask 022; echo "$1" >"$STATUS"); }

backup() {
  file="$BACKUPS/$(date -u +%Y-%m-%dT%H%M%SZ).dump"
  # The database first: then the files are at least those that it knows.
  if ! { pg_dump --format=custom --file="$file.part" && copy_files; }; then
    # Old backups stay when a new one fails. The health check reports it after 26 hours.
    echo "backup FAILED" >&2
    tell "see the log of the backup"
    rm -f "$file.part"
    return 1
  fi
  mv "$file.part" "$file"
  echo "backup made: $file"
  (clean)
  if [ -z "${RESTIC_REPOSITORY:-}" ]; then
    tell "ok, but only on this server"
  elif copy_to_other_place "$file"; then
    echo "backup copied to the other place"
    tell ok
  else
    echo "copy to the other place FAILED" >&2
    tell "it is only on this server, and could not be copied to the other place. See the log of the backup"
    return 1
  fi
}

# A release can ask for a backup while another one is busy.
backup_alone() { (flock 9; backup) 9>"$BACKUPS/.lock"; }

[ "${1:-}" != once ] || { backup_alone; exit; }
while true; do
  backup_alone || true
  sleep 86400
done
