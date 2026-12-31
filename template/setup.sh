#!/usr/bin/env bash
# Turns the template into your own app, once. Run through `make setup`:
#   make setup                 asks questions
#   make setup NAME=my-app     asks nothing, for coding agents
# The other choices are in the same form, such as SIGN_IN=sso. See .env.example.
#
# To add a choice: read it with `ask`, check it, and use it in `change_files`.
set -eEuo pipefail
export LC_ALL=C # a-z means only those letters
cd "$(dirname "$0")/.."

stop() { printf 'error: %s\n' "$1" >&2; exit 1; }

# at_least 1.27 1.27.5: whether the second version is the first one or newer.
at_least() { [[ -n $2 && $(printf '%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n | head -n 1) == "$1" ]]; }

check_computer() {
  local missing='' go node
  need() { missing+="  - $1"$'\n'; }
  # From another folder, because Go would download the version that go.mod asks for.
  go=$(cd / && GOTOOLCHAIN=local go env GOVERSION 2>/dev/null) || go=
  at_least 1.27 "${go#go}" || need "Go 1.27 or newer (you have ${go:-none}): https://go.dev/dl"
  node=$(node -p process.versions.node 2>/dev/null) || node=
  at_least 24 "$node" || need "Node 24 or newer (you have ${node:-none}): https://nodejs.org"
  command -v npm >/dev/null || need "npm, which belongs to Node: https://nodejs.org"
  if ! docker compose version &>/dev/null; then need "Docker with Compose: https://docs.docker.com/get-started/get-docker"
  elif ! docker info &>/dev/null; then need "Docker is installed, but does not answer: start it, or give your user access to it"; fi
  git var GIT_AUTHOR_IDENT &>/dev/null || need 'Your name for Git: git config --global user.name "..." and git config --global user.email "..."'
  [[ -z $missing ]] || stop "this is missing:"$'\n'"$missing"
}

check_folder() {
  [[ $(git rev-parse --show-toplevel 2>/dev/null) == "$PWD" ]] ||
    stop "this folder is not a Git repository. Run: git init -b main && git add -A && git commit -m 'Start'"
  [[ -z $(git status --porcelain) ]] || stop "there are changes that are not committed. Commit or undo them first, so that you can always go back"
}

# The name becomes part of files, addresses, a service and the account that runs it.
check_name() {
  local taken=' myapp root admin daemon bin sys sync games man mail news proxy backup list nobody ssh sshd cron nginx apache caddy docker postgres postgresql redis internal vendor true false null yes off '
  if [[ ! $1 =~ ^[a-z][a-z0-9]*(-[a-z0-9]+)*$ || ${#1} -lt 3 || ${#1} -gt 30 ]]; then
    problem="a name has 3 to 30 characters: small letters, numbers and -, such as my-app"
  elif [[ $taken == *" $1 "* ]]; then
    problem="$1 already means something else on many computers. Choose another name"
  else
    problem=
  fi
}

# ask "question": puts what the user types in `answer`.
ask() { printf '%s ' "$1"; read -r answer || { echo; stop "nobody answers. Without questions: make setup NAME=my-app"; }; }

edit() { sed -i.bak "$2" "$1" && rm "$1.bak"; }

change_files() {
  local file
  # The files of the template itself go. The app gets its own README and workflows instead.
  rm -r .github
  cp -R template/new-app/. .
  rm -r template
  mv LICENSE docs/stargo-license.txt
  git add -A
  git grep -l template-only | while read -r file; do edit "$file" '/template-only/d'; done
  # `myapp` is also in the module path of Go: example.com/myapp.
  git grep -Il myapp | while read -r file; do edit "$file" "s/myapp/$name/g"; done
  git ls-files | grep myapp | while read -r file; do mv "$file" "${file//myapp/$name}"; done
  for file in .env.example dev/dev.env; do
    edit $file "s/^SIGN_IN=.*/SIGN_IN=$SIGN_IN/; s/^SIGN_UP=.*/SIGN_UP=$SIGN_UP/; s/^NEW_USERS=.*/NEW_USERS=$NEW_USERS/"
  done
  gofmt -w cmd db internal spec tools web/*.go # names are lined up in some places
}

check_choices() {
  [[ $SIGN_IN == email || $SIGN_IN == sso || $SIGN_IN == both ]] || stop "SIGN_IN must be email, sso or both"
  [[ $SIGN_UP == invite || $SIGN_UP == open ]] || stop "SIGN_UP must be invite or open"
  [[ $NEW_USERS == own-team || $NEW_USERS == shared-team ]] || stop "NEW_USERS must be own-team or shared-team"
  [[ $SIGN_IN == sso || $SIGN_UP == invite || $NEW_USERS == own-team ]] ||
    stop "SIGN_UP=open and NEW_USERS=shared-team do not go together: every stranger would see the data of that team"
}

main() {
  local sign_in_chosen=${SIGN_IN:-}
  : "${SIGN_IN:=email}" "${SIGN_UP:=invite}" "${NEW_USERS:=own-team}"
  check_choices
  check_computer
  check_folder

  local name=${NAME:-} questions='' problem answer
  if [[ -n $name ]]; then
    check_name "$name"
    [[ -z $problem ]] || stop "$problem"
  else
    questions=yes problem=start
    while [[ -n $problem ]]; do
      ask "What is the name of your app, such as my-app?"
      name=$answer
      check_name "$name"
      [[ -z $problem ]] || echo "Sorry, $problem."
    done
    if [[ -z $sign_in_chosen ]]; then
      echo "How do people sign in? You can change this later."
      echo "  email  with an email address and a password (the usual choice)"
      echo "  sso    with an account at a sign-in service of your own, such as Microsoft Entra or Authentik"
      echo "  both   people choose"
      ask "email, sso or both? [email]"
      SIGN_IN=${answer:-email}
      check_choices
    fi
  fi

  trap 'echo "Setup stopped halfway. Go back to the start with: git reset --hard && git clean -fd" >&2' ERR
  change_files
  git add -A
  git commit -qm "Set up $name"
  trap - ERR

  echo "This is $name now. Checking that everything works, which takes a few minutes the first time."
  make check || stop "$name is ready, but a check fails. The reason is above. Run make check again after solving it"

  echo
  echo "Done. The change is in a commit on this computer: save it with git push. Start the app with: make dev"
  if [[ -n $questions ]] && gh repo view &>/dev/null; then
    ask "Push it to GitHub now, and protect the main branch there? Then each change needs a pull request that passes the checks. [y/N]"
    if [[ $answer == [yY]* ]]; then
      git push -u origin HEAD
      exec scripts/protect.sh
    fi
  fi
  echo "To protect the main branch on GitHub later: make protect"
}

main
