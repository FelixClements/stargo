#!/usr/bin/env bash
# Compares the files with the main branch and prints what a person must know: what
# protects less than before, and what is new outside, such as a public operation or a
# dependency. Exits with 1 when there is something. It only reads files as text, so it is
# safe for a pull request of a stranger.
#   weaker.sh            the files in this folder
#   weaker.sh <commit>   that commit
#   weaker.sh --base     only print the commit that it compares with
set -euo pipefail
cd "$(dirname "$0")/.."
export LC_ALL=C # sort, comm and join must agree on the order

head=
[[ ${1:---base} == --base ]] || head=$(git rev-parse --verify "$1^{commit}")
main=HEAD
first=$(git rev-list --max-parents=0 HEAD 2>/dev/null | tail -1) || exit 0 # no Git history yet
for name in origin/HEAD origin/main main; do
  if git rev-parse -q --verify "$name^{commit}" >/dev/null 2>&1; then main=$name; break; fi
done
base=$(git merge-base "$main" "${head:-HEAD}" 2>/dev/null) || exit 0
# Without GitHub, work is often committed on the main branch itself. Then compare with the last
# commit that agent-stop.sh reported about, or with the first commit.
if [[ $main != origin/* && $base == "$(git rev-parse HEAD)" ]]; then
  base=$(git merge-base refs/agent-stop/reported HEAD 2>/dev/null) || base=$first
fi
# `make setup` changes a lot, but nobody has to know that. Compare with the app right after it.
setup=$(git log -1 --format=%H --diff-filter=D "${head:-HEAD}" -- template/setup.sh)
[[ -z $setup ]] || ! git merge-base --is-ancestor "$base" "$setup" || base=$setup
[[ ${1:-} != --base ]] || { echo "$base"; exit 0; }

# These decide what the checks do.
protected=(.github .claude .codex Makefile scripts .golangci.yml .gitleaks.toml
  internal/guard internal/core/testdb internal/apptest internal/app/contract_test.go internal/core/db/db_test.go internal/core/db/catalog_test.go
  spec/lib/access.js spec/lib/access.tsp spec/finish.js spec/tspconfig.yaml
  web/.oxlintrc.json web/knip.json web/vite.config.ts web/tsconfig.json web/tsconfig.app.json)
protected+=(template/mistakes.py template/size.sh template/test-setup.sh template/new-app/.github) # template-only
# These decide who gets in and what somebody may do, and they are not held to one team.
security=(internal/core internal/app cmd ':!internal/app/features.go' ':!*_test.go' ':!internal/core/internal/queries' ':!internal/core/testdb')
tests=('*_test.go' '*.test.ts' '*.test.tsx' '*.spec.ts')

changed() { git diff --name-only --no-renames --diff-filter="$1" "$base" ${head:+"$head"} -- "${@:2}"
  [[ -n $head || $1 != *A* ]] || git ls-files --others --exclude-standard -- "${@:2}"; }
# search <commit, or nothing for the files> <options and pattern of git grep> -- <paths>
search() { local commit=$1; shift; local options=(); while [[ $1 != -- ]]; do options+=("$1"); shift; done
  if [[ -n $commit ]]; then git grep "${options[@]}" "$commit" "$@"; else git grep --untracked "${options[@]}" "$@"; fi || true; }
# One line per operation: name and level.
access() { if [[ -n $1 ]]; then git show "$1:./spec/openapi.yaml" 2>/dev/null; else cat spec/openapi.yaml; fi |
  awk '$1 == "operationId:" { id = $2 } $1 == "x-access:" { print id, $2 }' | sort; }
# The packages that this project itself asks for.
dependencies() { local file; for file in web/package.json spec/package.json e2e/package.json go.mod; do
  if [[ -n $1 ]]; then git show "$1:./$file" 2>/dev/null; else cat "$file"; fi |
    sed -nE '/ependencies"/,/}/s/^ *"([^"]+)": ".*/\1/p; /indirect|^go /!s/^(require )?[[:space:]]*([^ ]+\.[^ ]+\/[^ ]+) v[0-9].*/\2/p'
done | sort -u; }
# The settings of sqlc, without the lines that `make feature` adds.
queries() { if [[ -n $1 ]]; then git show "$1:./sqlc.yaml" 2>/dev/null; else cat sqlc.yaml; fi |
  sed -E '/^  - \{ <<: \*package, queries: internal\/features\/([a-z0-9]+), gen: \{ go: \{ <<: \*go, out: internal\/features\/\1\/internal\/queries \} \} \}$/d'; }
# How often each test file checks something, without comments: file:count
assertions() { search "$1" -cE '^[^/]*(\.[wW]ant\(|\bt\.(Error|Fatal)|\bexpect\()' -- "${tests[@]}" | sed "s/^${1:-:}://" | sort; }

report() {
  changed MD "${protected[@]}" | sed 's/^/- check or its settings changed: /'
  [[ $(queries "$base") == "$(queries "$head")" ]] || echo "- check or its settings changed: sqlc.yaml"
  changed AMD "${security[@]}" | sed 's/^/- security code changed: /'
  changed M db/migrations | sed 's/^/- old migration changed: add a new one instead of changing /'
  changed D db/migrations | sed 's/^/- migration removed: /'
  comm -23 <(search "$base" -hoE 'func Test\w+|\b(it|test)\("[^"]+"' -- "${tests[@]}" | sort -u) \
    <(search "$head" -hoE 'func Test\w+|\b(it|test)\("[^"]+"' -- "${tests[@]}" | sort -u) | sed 's/^/- test removed: /'
  join -t : -a 1 <(assertions "$base") <(assertions "$head") | awk -F : '$3 + 0 < $2 { print "- test checks less than before: " $1 }'
  join <(access "$base") <(access "$head") |
    awk '{ split("public user member manager owner admin", levels); for (i in levels) rank[levels[i]] = i } rank[$3] < rank[$2] { print "- access lowered: " $1 " from " $2 " to " $3 }'
  comm -13 <(access "$base") <(access "$head") | awk '$2 == "public" { print "- everybody can use this without signing in: " $1 }'
  join -v 1 <(access "$base") <(access "$head") | awk '$2 ~ /^(manager|owner|admin)$/ { print "- operation removed or renamed that only level " $2 " could use: " $1 }'
  comm -13 <(dependencies "$base") <(dependencies "$head") | sed 's/^/- dependency added: /'
  # Reasons that somebody wrote to get past a check.
  comm -13 <(search "$base" -hE '^-- risky:' -- '*.sql' | sort -u) \
    <(search "$head" -hE '^-- risky:' -- '*.sql' | sort -u) | sed 's/^/- exception added: /'
}

found=$(report | sort -u)
[[ -z $found ]] || { echo "$found"; exit 1; }
