#!/usr/bin/env bash
# Keeps the template small enough to read. Counts what people write: not generated code,
# and not the components of shadcn/ui.
set -euo pipefail
cd "$(dirname "$0")/.."

limit=20000
lines=$(find . \( -name node_modules -o -path ./.git -o -path ./web/dist -o -path ./web/src/components/ui -o -path ./bin -o -path ./spec/tsp-output -o -path ./internal/gen -o -path '*/internal/queries' \) -prune -o -type f \
  \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.css' -o -name '*.sql' -o -name '*.tsp' -o -name '*.sh' -o -name '*.ps1' -o -name '*.py' -o -name '*.txt' -o -name '*.mk' -o -name 'Makefile' -o -name '*.yaml' -o -name '*.yml' \) \
  ! -name '*.gen.*' ! -name openapi.yaml -print0 | xargs -0 cat | wc -l)
echo "$lines of at most $limit lines"
(( lines <= limit ))
