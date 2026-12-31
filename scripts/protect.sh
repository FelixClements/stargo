#!/usr/bin/env bash
# Protects the main branch on GitHub: every change needs a pull request in which the
# workflow `check` passed. Run once, through `make protect`.
set -euo pipefail
cd "$(dirname "$0")/.."

stop() { printf 'error: %s\n' "$1" >&2; exit 1; }

command -v gh >/dev/null || stop "this needs the command line of GitHub: https://cli.github.com"
repository=$(gh repo view --json nameWithOwner --jq .nameWithOwner) || stop "GitHub does not know this repository, or you must run: gh auth login"
branch=$(gh repo view --json defaultBranchRef --jq .defaultBranchRef.name)

# With a protected branch, the workflow that must pass has to be there already.
git fetch -q origin "$branch"
if git cat-file -e FETCH_HEAD:template/setup.sh 2>/dev/null || ! git cat-file -e FETCH_HEAD:.github/workflows/check.yml 2>/dev/null; then
  stop "GitHub does not have your app yet. Run make setup if you did not do that, and then git push"
fi

rules() { gh api "repos/$repository/rulesets" "$@" 2>&1; }
refused() {
  [[ $1 != *Upgrade* ]] || stop "GitHub protects branches of a private repository only with a paid plan. The app works without it"
  stop "GitHub refused: $1"
}

answer=$(rules --jq '.[].name') || refused "$answer"
if grep -qx 'Protect main' <<<"$answer"; then echo "The branch $branch was protected already."; exit; fi

# 15368 is GitHub Actions: nothing else can say that the check passed.
answer=$(rules --method POST --input - <<'RULES'
{
  "name": "Protect main",
  "target": "branch",
  "enforcement": "active",
  "conditions": { "ref_name": { "include": ["~DEFAULT_BRANCH"], "exclude": [] } },
  "rules": [
    { "type": "deletion" },
    { "type": "non_fast_forward" },
    { "type": "pull_request", "parameters": {
      "required_approving_review_count": 0, "dismiss_stale_reviews_on_push": false, "require_code_owner_review": false,
      "require_last_push_approval": false, "required_review_thread_resolution": false } },
    { "type": "required_status_checks", "parameters": {
      "strict_required_status_checks_policy": false,
      "required_status_checks": [{ "context": "check", "integration_id": 15368 }] } }
  ]
}
RULES
) || refused "$answer"
echo "The branch $branch is protected. See https://github.com/$repository/rules"
