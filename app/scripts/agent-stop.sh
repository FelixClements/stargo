#!/usr/bin/env bash
# Runs when a coding agent wants to finish: see .claude/settings.json and .codex/hooks.json.
# Exit code 2 sends the agent back to work with the reason. An agent that changes nothing
# after that may finish, but then the user sees that the checks fail.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 0
cat >/dev/null

folder=$(git rev-parse --absolute-git-dir 2>/dev/null) || exit 0
prefix=$(git rev-parse --show-prefix)
state=$folder/agent-stop

# One code for the content of all files, without touching what is staged.
content() {
  local index; index=$(mktemp)
  cp "$folder/index" "$index" 2>/dev/null || rm "$index"
  GIT_INDEX_FILE=$index git add -A . 2>/dev/null
  GIT_INDEX_FILE=$index git write-tree ${prefix:+--prefix="$prefix"}
  rm -f "$index"
}

files=$(content)
base=$(scripts/weaker.sh --base)
[[ -z $base || $files != "$(git rev-parse "$base:$prefix" 2>/dev/null)" ]] || exit 0 # nothing changed

result='' last='' told=''
[[ ! -f $state ]] || { read -r last result; read -r told; } <"$state"
if [[ $files == "$last" ]]; then
  [[ $result == passed ]] || echo '{"systemMessage": "make check still FAILS, and the agent stopped anyway. Do not merge this work."}'
  exit 0
fi

if output=$(make check 2>&1); then result=passed; else result=failed; fi
weaker=$(scripts/weaker.sh)
now=$(git hash-object --stdin <<<"$weaker")
printf '%s %s\n%s\n' "$(content)" "$result" "$now" >"$state"

if [[ $result == failed ]]; then
  printf 'make check fails. Fix the cause, not the check. If you cannot, tell the user exactly what fails.\n%s\n' "$(tail -n 150 <<<"$output")" >&2
  exit 2
fi
if [[ -n $weaker && $now != "$told" ]]; then
  printf 'make check passes, but this work protects less than the main branch. Undo what is not needed. List the rest for the user in your answer, with the reason:\n%s\n' "$weaker" >&2
  exit 2
fi
