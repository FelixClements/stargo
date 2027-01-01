#!/usr/bin/env bash
# Removes the items example. Run through `make remove-example`.
set -euo pipefail
cd "$(dirname "$0")/.."

[[ -d internal/features/items ]] || { echo "error: the example was already removed" >&2; exit 1; }
rm -r internal/features/items web/src/features/items
rm db/migrations/00007_items.sql db/migrations/00011_items_files_and_history.sql web/src/routes/t/\$teamId/items.*.tsx e2e/items.spec.ts
for file in spec/main.tsp sqlc.yaml internal/app/features.go; do
  sed -i.bak -E '/features\/items|\bitems\.Items/d' $file && rm $file.bak
done
gofmt -w internal/app/features.go
echo "Removed the example. If you already ran the app, delete its development database: docker compose -f compose.dev.yaml down -v"
