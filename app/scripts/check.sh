#!/usr/bin/env bash
# The fast checks. Run through `make check`, which also checks the generated code.
set -euo pipefail
cd "$(dirname "$0")/.."

step() { printf '%-24s' "$1"; shift; local start=$SECONDS log; log=$(mktemp)
  if "$@" >"$log" 2>&1; then echo "ok ($((SECONDS - start))s)"; else echo FAILED; cat "$log"; rm "$log"; exit 1; fi; rm "$log"; }

go_format() { local bad; bad=$(gofmt -l cmd db internal spec tools web/*.go); [[ -z $bad ]] || { echo "run gofmt -w on:"; echo "$bad"; return 1; }; }

# exhaustruct also reports types of other packages. Only the answers of the API matter here.
response_fields() {
  local missing
  missing=$(go tool -modfile=tools.mod exhaustruct -test=false ./internal/api 2>&1 | grep -E ': gen\.' | grep -vE 'gen\.(StdHTTPServerOptions|StrictHTTPServerOptions)' || true)
  [[ -z $missing ]] || { echo "set every field, also when it is nil or empty:"; echo "$missing"; return 1; }
}

# Keeps the starting point small enough to read. Raise it when your app grows.
size() {
  local limit=10000 lines
  lines=$(find . \( -name node_modules -o -path ./web/dist -o -path ./web/src/components/ui -o -path ./bin -o -path ./spec/tsp-output -o -name gen \) -prune -o -type f \
    \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.css' -o -name '*.sql' -o -name '*.tsp' -o -name '*.sh' -o -name '*.ps1' -o -name 'Makefile' -o -name '*.yaml' -o -name '*.yml' \) \
    ! -name '*.gen.*' ! -name openapi.yaml -print0 | xargs -0 cat | wc -l)
  echo "$lines of at most $limit lines"
  (( lines <= limit ))
}

step "Go format" go_format
step "Go vet" go vet ./...
step "Go staticcheck" go tool -modfile=tools.mod staticcheck ./...
step "API answers complete" response_fields
step "Go tests" go test ./...
step "TypeScript types" npm --prefix web run --silent typecheck
step "TypeScript lint" npm --prefix web run --silent lint
step "Frontend tests" npm --prefix web test
step "Size limit" size
