#!/usr/bin/env bash
# Keeps the app small enough to read. Counts what people write: not generated code, and not the
# components of shadcn/ui. Tests have no limit, so no test has to make room for code. This folder and
# .github have none either, because `make setup` removes them.
set -euo pipefail
cd "$(dirname "$0")/.."

limit=13500
files=$(git ls-files -co --exclude-standard | grep -E '\.(go|ts|tsx|js|css|sql|tsp|sh|ps1|py|txt|ya?ml)$|(^|/)Makefile$' |
  grep -vE '\.gen\.|^spec/openapi\.yaml$|^web/src/components/ui/|^internal/gen/|/internal/queries/')
tests='_test\.go(\.txt)?$|\.test\.tsx?$|^e2e/|^(template|\.github)/|^internal/(apptest|core/testdb)/|^scripts/test-|^tools/feature/files/(test\.go|e2e\.ts)\.txt$'
count() { while read -r file; do [[ ! -f $file ]] || cat "$file"; done | wc -l; }

app=$(grep -vE "$tests" <<<"$files" | count)
echo "the app has $app of at most $limit lines, and next to it are $(grep -E "$tests" <<<"$files" | count) lines of tests and template"
(( app <= limit ))
