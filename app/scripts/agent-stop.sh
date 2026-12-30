#!/usr/bin/env bash
# Runs when a coding agent wants to finish: see .claude/settings.json and .codex/hooks.json.
# Exit code 2 sends the agent back to work with the reason. An agent that changes nothing
# after that may finish, but then the user sees a message.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 0
cat >/dev/null

folder=$(git rev-parse --absolute-git-dir 2>/dev/null) || exit 0
state=$folder/agent-stop

# One code for the content of all files in the repository, without touching what is staged.
content() {
  local index; index=$(mktemp)
  cp "$folder/index" "$index" 2>/dev/null || rm "$index"
  GIT_INDEX_FILE=$index git add -A :/ 2>/dev/null
  GIT_INDEX_FILE=$index git write-tree
  rm -f "$index"
}

# From here, weaker.sh lists only what is new. It uses this when there is no GitHub.
reported() { git update-ref refs/agent-stop/reported HEAD 2>/dev/null || true; }

files=$(content)

# result is passed, failed, or told: passed, and the agent had to tell the user about the changes.
last='' result='' known=''
[[ ! -f $state ]] || read -r last result known <"$state"
if [[ $files == "$last" ]]; then
  case $result in
    failed) echo '{"systemMessage": "make check still FAILS, and the agent stopped anyway. Do not merge this work."}' ;;
    told)
      echo '{"systemMessage": "This work changes protections, access or dependencies. The agent should have listed this in its answer. To see it yourself, run scripts/weaker.sh in the folder of the app."}'
      echo "$files passed $known" >"$state"
      reported ;;
  esac
  exit 0
fi

# A new copy in which nobody worked yet. A commit is work too, also when it is on the main branch.
base=$(scripts/weaker.sh --base)
if [[ -n $base && $files == "$(git rev-parse "$base^{tree}")" ]] && ! git reflog --format=%gs 2>/dev/null | grep -q '^commit'; then exit 0; fi

if output=$(make check 2>&1); then result=passed; else result=failed; fi
weaker=$(scripts/weaker.sh)
now=$(git hash-object --stdin <<<"$weaker")
[[ $result != passed || -z $weaker || $now == "$known" ]] || result=told
[[ $result != failed ]] || now=$known # not told yet
echo "$(content) $result $now" >"$state"

case $result in
  failed)
    printf 'make check fails. Fix the cause, not the check. If you cannot, tell the user exactly what fails.\n%s\n' "$(tail -n 150 <<<"$output")" >&2
    exit 2 ;;
  told)
    printf 'make check passes, but the user must know about these changes compared with the main branch. Undo what is not needed. List the rest for the user in your answer, with the reason:\n%s\n' "$weaker" >&2
    exit 2 ;;
  passed) reported ;;
esac
