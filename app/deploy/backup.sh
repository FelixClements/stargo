#!/bin/sh
# Makes a backup now and then every day. Only the owner can read the files.
set -eu
umask 077
while true; do
  file="/backups/$(date -u +%Y-%m-%dT%H%M%SZ).dump"
  if pg_dump --format=custom --file="$file.part"; then
    mv "$file.part" "$file"
    echo "backup made: $file"
    find /backups -name '*.dump' -mtime "+$BACKUP_DAYS" -delete
  else
    # Old backups stay when a new one fails. The health check reports it after 26 hours.
    echo "backup FAILED" >&2
    rm -f "$file.part"
  fi
  sleep 86400
done
