#!/bin/sh
# Runs once, when the database is created. The app role gets its access to the
# tables from `app migrate`; the backup role can only read.
set -eu
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
  -v app="$DB_APP_PASSWORD" -v backup="$DB_BACKUP_PASSWORD" <<'SQL'
CREATE ROLE myapp_app LOGIN PASSWORD :'app';
CREATE ROLE myapp_backup LOGIN PASSWORD :'backup';
GRANT pg_read_all_data TO myapp_backup;
SQL
