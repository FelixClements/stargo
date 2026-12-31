#!/usr/bin/env bash
# Removes the items example. Run through `make remove-example`.
set -euo pipefail
cd "$(dirname "$0")/.."

[[ -d internal/features/items ]] || { echo "error: the example was already removed" >&2; exit 1; }
rm -r internal/features/items web/src/features/items
rm db/migrations/00002_items.sql internal/app/items_test.go \
  web/src/routes/items.tsx web/src/routes/admin/items.tsx e2e/items.spec.ts
rmdir web/src/routes/admin 2>/dev/null || true
for file in spec/main.tsp sqlc.yaml internal/app/features.go; do
  sed -i.bak -E '/features\/items|\bitems\.Items/d' $file && rm $file.bak
done
gofmt -w internal/app/features.go
echo "Removed the example. If you already ran the app, delete its development database: docker compose -f compose.dev.yaml down -v"
