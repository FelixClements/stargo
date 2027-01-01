#!/bin/sh
# Makes a backup now and then every day. Only the owner can read the files.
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

# The app reads this, and sends an alert when it is not "ok".
tell() { (umask 022; echo "$1" >/status/backup); }

while true; do
  file="/backups/$(date -u +%Y-%m-%dT%H%M%SZ).dump"
  # The database first: then the files are at least those that it knows.
  if pg_dump --format=custom --file="$file.part" && copy_files; then
    mv "$file.part" "$file"
    echo "backup made: $file"
    tell ok
    find /backups -type f -mtime "+$BACKUP_DAYS" -delete
  else
    # Old backups stay when a new one fails. The health check reports it after 26 hours.
    echo "backup FAILED" >&2
    tell "see the log of the backup"
    rm -f "$file.part"
  fi
  sleep 86400
done
