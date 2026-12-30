#!/usr/bin/env bash
# Compares the files with the main branch, prints what protects less than before,
# and exits with 1 when there is something. It only reads files as text, so it is
# safe for a pull request of a stranger.
#   weaker.sh            the files in this folder
#   weaker.sh <commit>   that commit
#   weaker.sh --base     only print the commit that it compares with
set -euo pipefail
cd "$(dirname "$0")/.."

head=${1:-}
[[ $head != --base ]] || head=
main=HEAD
for name in origin/HEAD origin/main main; do
  if git rev-parse -q --verify "$name^{commit}" >/dev/null 2>&1; then main=$name; break; fi
done
base=$(git merge-base "$main" "${head:-HEAD}" 2>/dev/null) || exit 0 # no Git history yet
[[ ${1:-} != --base ]] || { echo "$base"; exit 0; }

# These decide what the checks do. `:/` is the main folder of the repository.
protected=(:/tests :/.github :/.claude :/.codex .github .claude .codex Makefile scripts .golangci.yml .gitleaks.toml
  internal/guard internal/testdb internal/store/owners_test.go internal/api/contract_test.go internal/api/ownership_exemptions_test.go
  spec/lib/access.js spec/lib/access.tsp spec/finish.js spec/tspconfig.yaml sqlc.yaml
  web/.oxlintrc.json web/knip.json web/vite.config.ts web/tsconfig.json web/tsconfig.app.json)
tests=('*_test.go' '*.test.ts' '*.test.tsx' '*.spec.ts')

changed() { git diff --name-only --no-renames --diff-filter="$1" "$base" ${head:+"$head"} -- "${@:2}"; }
# search <commit, or nothing for the files> <options and pattern of git grep> -- <paths>
search() { local commit=$1; shift; local options=(); while [[ $1 != -- ]]; do options+=("$1"); shift; done
  if [[ -n $commit ]]; then git grep "${options[@]}" "$commit" "$@"; else git grep --untracked "${options[@]}" "$@"; fi || true; }
# One line per operation: name and level.
access() { if [[ -n $1 ]]; then git show "$1:./spec/openapi.yaml" 2>/dev/null; else cat spec/openapi.yaml; fi |
  awk '$1 == "operationId:" { id = $2 } $1 == "x-access:" { print id, $2 }' | sort; }
# How often each test file checks something: file:count
assertions() { search "$1" -cE '\.want\(|\bt\.(Error|Fatal)|expect\(' -- "${tests[@]}" | sed "s/^${1:-:}://" | sort; }

report() {
  changed MD "${protected[@]}" | sed 's/^/- check or its settings changed: /'
  changed M db/migrations | sed 's/^/- old migration changed: add a new one instead of changing /'
  changed D db/migrations | sed 's/^/- migration removed: /'
  comm -23 <(search "$base" -hoE 'func Test\w+|ownership\["\w+"\]|\b(it|test)\("[^"]+"' -- "${tests[@]}" | sort -u) \
    <(search "$head" -hoE 'func Test\w+|ownership\["\w+"\]|\b(it|test)\("[^"]+"' -- "${tests[@]}" | sort -u) | sed 's/^/- test removed: /'
  join -t : <(assertions "$base") <(assertions "$head") | awk -F : '$3 < $2 { print "- test checks less than before: " $1 }'
  join <(access "$base") <(access "$head") |
    awk '{ rank["public"] = 0; rank["user"] = 1; rank["admin"] = 2 } rank[$3] < rank[$2] { print "- access lowered: " $1 " from " $2 " to " $3 }'
  # Reasons that somebody wrote to get past a check.
  comm -13 <(search "$base" -hE '^-- (risky|all users):' -- db | sort -u) \
    <(search "$head" -hE '^-- (risky|all users):' -- db | sort -u) | sed 's/^/- exception added: /'
}

found=$(report | sort -u)
[[ -z $found ]] || { echo "$found"; exit 1; }
