#!/bin/sh
# Makes a backup now and then every day, or only now with `once`. Only the owner can read the files.
set -euo pipefail
umask 077

# The files that people add never change, so each one is copied once, for all backups together. A copy
# gets the time of the last backup that needs it. What somebody deleted in the last two days ends with
# .gone, and the database in this backup can still know it.
copy_files() {
  mkdir -p /backups/files
  find /files -type f ! -name '*.part' | while read -r path; do
    copy=/backups/files/$(basename "$path" .gone)
    if [ -e "$copy" ]; then touch "$copy"; else cp "$path" "$copy.part" && mv "$copy.part" "$copy"; fi || exit 1
  done
}

# restic encrypts everything before it leaves this server. What is there already is not sent again. It
# keeps trying for a quarter of an hour, which is too long when the other place cannot be reached at all.
copy_to_other_place() {
  { timeout 60 restic init >/dev/null 2>&1 || timeout 60 restic cat config >/dev/null; } &&
    restic backup --quiet --host "$PUBLIC_URL" "$1" /backups/files &&
    restic unlock --quiet && # only what a backup that broke off has left
    restic forget --quiet --host "$PUBLIC_URL" --group-by host --keep-within "${BACKUP_DAYS}d" --prune
}

# The app reads this, and sends an alert when it does not begin with "ok".
tell() { (umask 022; echo "$1" >/status/backup); }

backup() {
  file="/backups/$(date -u +%Y-%m-%dT%H%M%SZ).dump"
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
  find /backups -type f -mtime "+$BACKUP_DAYS" -delete
  if [ -z "$RESTIC_REPOSITORY" ]; then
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
backup_alone() { (flock 9; backup) 9>/backups/.lock; }

[ "${1:-}" != once ] || { backup_alone; exit; }
while true; do
  backup_alone || true
  sleep 86400
done
