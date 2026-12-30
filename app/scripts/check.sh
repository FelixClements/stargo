#!/usr/bin/env bash
# The checks after every change. Run through `make check`, which also checks the generated code.
# Runs every check, also after one has failed.
set -euo pipefail
cd "$(dirname "$0")/.."

failed=0
step() { printf '%-24s' "$1"; shift; local start=$SECONDS log; log=$(mktemp)
  if "$@" >"$log" 2>&1; then echo "ok ($((SECONDS - start))s)"; else echo FAILED; cat "$log"; failed=1; fi; rm "$log"; }

# The tests never skip the database: they prove that users cannot reach each other's data.
database() {
  [[ -z ${TEST_DATABASE_URL:-} ]] || return 0
  docker info >/dev/null 2>&1 || {
    echo "The tests need a database. Start Docker, or set TEST_DATABASE_URL to a Postgres server on which they may create databases."
    return 1
  }
  docker compose -f compose.dev.yaml up -d --wait --quiet-pull postgres || return 1
  export TEST_DATABASE_URL='postgres://postgres:dev@localhost:5434/postgres?sslmode=disable'
}

go_format() { local bad; bad=$(gofmt -l cmd db internal spec tools web/*.go); [[ -z $bad ]] || { echo "run gofmt -w on:"; echo "$bad"; return 1; }; }

go_lint() { go tool -modfile=tools.mod golangci-lint run --allow-parallel-runners "$@" ./...; }

# exhaustruct also reports types of other packages. Only the answers of the API matter here.
response_fields() {
  local missing
  missing=$(go_lint --no-config --default=none --enable=exhaustruct --tests=false --output.text.print-issued-lines=false --max-issues-per-linter=0 --max-same-issues=0 2>&1 | grep -E ': gen\.' | grep -vE 'gen\.(StdHTTPServerOptions|StrictHTTPServerOptions)' || true)
  [[ -z $missing ]] || { echo "set every field, also when it is nil or empty:"; echo "$missing"; return 1; }
}

# Functions that no program reaches, also public ones. A function counts only when neither the
# Linux nor the Windows version uses it. Email and paging stay, also when no feature uses them yet.
unused_go() {
  local tool linux windows unused
  tool=$(go tool -modfile=tools.mod -n deadcode) && linux=$(GOOS=linux "$tool" ./...) && windows=$(GOOS=windows "$tool" ./...) || return 1
  unused=$(comm -12 <(sort <<<"$linux") <(sort <<<"$windows") | grep -vE '^$|^internal/testdb/|: (Mailer\.(Send|connect)|oneLine|encodeCursor|decodeCursor)$' || true)
  [[ -z $unused ]] || { echo "remove what nothing uses:"; echo "$unused"; return 1; }
}

web() { local tool=$1; shift; (cd web && "node_modules/.bin/$tool" "$@"); }

# Servers have run the migrations of the main branch already, so a change would not reach them.
old_migrations() { ! grep 'old migration changed' <<<"$weaker"; }

# Keeps the starting point small enough to read. Raise it when your app grows.
size() {
  local limit=10000 lines
  lines=$(find . \( -name node_modules -o -path ./web/dist -o -path ./web/src/components/ui -o -path ./bin -o -path ./spec/tsp-output -o -name gen \) -prune -o -type f \
    \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.css' -o -name '*.sql' -o -name '*.tsp' -o -name '*.sh' -o -name '*.ps1' -o -name 'Makefile' -o -name '*.yaml' -o -name '*.yml' \) \
    ! -name '*.gen.*' ! -name openapi.yaml -print0 | xargs -0 cat | wc -l)
  echo "$lines of at most $limit lines"
  (( lines <= limit ))
}

weaker=$(scripts/weaker.sh) || true

step "Database for tests" database
(( failed == 0 )) || exit 1
step "Go format" go_format
step "Go lint" go_lint
step "API answers complete" response_fields
step "Unused Go code" unused_go
step "Go tests" go test ${RACE:+-race} ./...
step "TypeScript types" web tsc -b --noEmit
step "TypeScript lint" web oxlint --type-aware --deny-warnings --report-unused-disable-directives src
step "Unused frontend code" web knip --no-progress --include files,exports,dependencies
step "Frontend tests" web vitest run --passWithNoTests
step "Old migrations" old_migrations
step "Size limit" size

if [[ -n $weaker ]]; then
  printf '\nThe user must know about these changes compared with the main branch. Undo what is not needed, and tell the user about the rest:\n%s\n' "$weaker"
fi
exit $failed
