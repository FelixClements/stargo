#!/usr/bin/env bash
# Removes the items example. Run through `make remove-example`.
set -euo pipefail
cd "$(dirname "$0")/.."

[[ -f spec/features/items.tsp ]] || { echo "error: the example was already removed" >&2; exit 1; }
rm -r web/src/features/items
rm spec/features/items.tsp db/migrations/00002_items.sql db/queries/items.sql \
  internal/store/items.go internal/api/items.go internal/api/items_test.go internal/jobs/item_created.go \
  web/src/routes/items.tsx web/src/routes/admin/items.tsx e2e/items.spec.ts
rmdir web/src/routes/admin 2>/dev/null || true
sed -i.bak '/features\/items\.tsp/d' spec/main.tsp && rm spec/main.tsp.bak
echo "Removed the example. If you already ran the app, delete its development database: docker compose -f compose.dev.yaml down -v"
