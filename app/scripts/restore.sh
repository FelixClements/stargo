#!/usr/bin/env bash
# Replaces all data with a backup: scripts/restore.sh backups/2026-01-31T020000Z.dump
# The replaced data stays in the database "before_restore" until the next restore.
set -euo pipefail
cd "$(dirname "$0")/.."

file=${1:?usage: scripts/restore.sh <backup file>}
[[ -r $file ]] || { echo "error: cannot read $file (backups belong to root: use sudo)" >&2; exit 1; }
if [[ ${2:-} != --yes ]]; then
  read -rp "This replaces ALL current data with $file. Type yes to continue: " answer
  [[ $answer == yes ]] || exit 1
fi

in_database() { docker compose exec -T postgres "$@"; }

# Refuse an unreadable file before touching the current data.
in_database pg_restore --list <"$file" >/dev/null
# Whatever happens, start the app again. After an error it still has the current data.
trap 'docker compose up -d --wait' EXIT
docker compose stop app backup
in_database psql -qU myapp_owner -d postgres -v ON_ERROR_STOP=1 -c 'DROP DATABASE IF EXISTS restoring' -c 'CREATE DATABASE restoring'
in_database pg_restore -U myapp_owner -d restoring --no-owner --no-privileges --exit-on-error <"$file"
# Swap only after the backup was loaded completely. Both names change together or not at all.
in_database psql -qU myapp_owner -d postgres -v ON_ERROR_STOP=1 -c 'DROP DATABASE IF EXISTS before_restore' \
  -c 'ALTER DATABASE myapp RENAME TO before_restore; ALTER DATABASE restoring RENAME TO myapp'
echo "Restored $file."
