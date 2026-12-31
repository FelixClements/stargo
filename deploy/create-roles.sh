#!/bin/sh
# Runs once, when the database is created. The app role gets its access to the
# tables from `app migrate`. The backup role can only read, but the data of every team.
set -eu
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
  -v app="$DB_APP_PASSWORD" -v backup="$DB_BACKUP_PASSWORD" <<'SQL'
CREATE ROLE app_user LOGIN PASSWORD :'app';
CREATE ROLE app_backup LOGIN BYPASSRLS PASSWORD :'backup';
GRANT pg_read_all_data TO app_backup;
SQL
