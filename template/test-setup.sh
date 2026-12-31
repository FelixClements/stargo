#!/usr/bin/env bash
# Makes an app from the template in a temporary folder, as a user does, and checks the
# result with `make check-full`. GitHub is replaced by a small stand-in.
# The new app uses the same ports as every other copy of the template, so those must be free.
set -euo pipefail
cd "$(dirname "$0")/.."

# Another copy may belong to somebody else, so this never stops it.
if used=$(docker ps --format '{{.Names}} {{.Ports}}' | grep -E ':(5434|5556|1025|8025)->'); then
  printf 'error: these containers use the ports of this test. Stop them first, if they are yours:\n%s\n' "$used" >&2
  exit 1
fi

name=order-desk
work=$(mktemp -d)
mkdir "$work/bin" "$work/$name"
trap 'cd "$work/$name" && docker compose -p $name-dev down -v --timeout 5 >/dev/null 2>&1; docker image rm $name >/dev/null 2>&1; rm -rf "$work"' EXIT

check() { if "${@:2}" >"$work/log" 2>&1; then echo "ok      $1"; else echo "FAILED  $1"; tail -n 60 "$work/log"; exit 1; fi; }
# refuses "part of the message" command...
refuses() { local output; if output=$("${@:2}" 2>&1 </dev/null); then echo "this should fail"; return 1; fi; echo "$output"; [[ $output == *"$1"* && -z $(git status --porcelain) ]]; }
nothing() { local output; output=$("$@" 2>&1) || true; echo "$output"; [[ -z $output ]]; }

# Instead of the real program: GitHub accepts everything, and what it gets is in a file.
cat >"$work/bin/gh" <<'GH'
#!/usr/bin/env bash
case "$*" in
  "repo view") ;;
  *nameWithOwner*) echo somebody/order-desk ;;
  *defaultBranchRef*) echo main ;;
  *POST*) cat >"$(dirname "$0")/../rules.json" ;;
esac
GH
chmod +x "$work/bin/gh"
export PATH=$work/bin:$PATH

# GitHub puts all files of the template in one new commit.
git ls-files -co --exclude-standard | while read -r file; do [[ ! -e $file ]] || echo "$file"; done | tar -cT - | tar -xC "$work/$name"
git init -q --bare -b main "$work/github.git"
cd "$work/$name"
git init -q -b main
git config user.name test && git config user.email test@example.com
git add -A && git commit -qm "Initial commit"
git remote add origin "$work/github.git" && git push -q -u origin main

for bad in My-App my_app -app app- 1app ab 'x;id' postgres myapp "$(printf 'a%.0s' {1..31})"; do
  check "the name $bad is refused" refuses "error:" make setup NAME="$bad"
done
check "without a name, somebody must answer" refuses "nobody answers" make setup
check "the name of the computer is not the name of the app" refuses "nobody answers" env NAME=desktop make setup
check "a way to sign in that does not exist is refused" refuses "must be email, sso or both" make setup NAME=$name SIGN_IN=password
check "a way to sign up that does not exist is refused" refuses "must be invite or open" make setup NAME=$name SIGN_UP=everybody
check "a place for new users that does not exist is refused" refuses "must be own-team or shared-team" make setup NAME=$name NEW_USERS=everybody
check "strangers do not get into the team of a company" refuses "do not go together" make setup NAME=$name SIGN_UP=open NEW_USERS=shared-team
check "the template cannot be protected as an app" refuses "does not have your app yet" make protect
echo draft >draft.txt
check "setup does not touch unfinished work" bash -c '! make setup NAME=x-app && [[ $(git status --porcelain) == "?? draft.txt" ]]'
rm draft.txt

# With questions: a wrong name, a right one, how to sign in, and yes to protecting the main branch.
check "make setup with questions" bash -c "printf 'My App\n$name\nboth\ny\n' | NEW_USERS=shared-team make setup"
for file in .env.example dev/dev.env; do
  check "the choices are in $file" [ "$(grep -E '^(SIGN_IN|SIGN_UP|NEW_USERS)=' $file | tr '\n' ' ')" = "SIGN_IN=both SIGN_UP=invite NEW_USERS=shared-team " ]
done
check "it ends without anything to report" bash -c "! grep -E 'must know|FAILED' '$work/log'"
check "everything is in a commit on GitHub" [ "$(git status --porcelain)$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ]
check "GitHub got the rules" python3 -c "import json; rules = json.load(open('$work/rules.json'))['rules']; assert rules[-1]['parameters']['required_status_checks'][0]['context'] == 'check'"
check "that check exists" grep -q '^  check:$' .github/workflows/check.yml

# Without questions, from the same start. Then everything of the template must be gone.
git reset -q --hard HEAD~ && git push -qf origin main
check "make setup without questions" make setup NAME=$name
check "people sign in by email, with an invitation" [ "$(grep -E '^(SIGN_IN|SIGN_UP|NEW_USERS)=' .env.example | tr '\n' ' ')" = "SIGN_IN=email SIGN_UP=invite NEW_USERS=own-team " ]
check "it ends without anything to report" bash -c "! grep -E 'must know|FAILED' '$work/log'"
check "nothing of the template is left" nothing git grep -niE 'myapp|template-only|mistakes\.py'
check "no file has the old name" nothing find . -name '*myapp*' -not -path '*/node_modules/*'
check "the app has its own licence" [ ! -e LICENSE ]
check "the version of the template is known" grep -q '"version"' template.json

# The setup itself is no news, but what comes after it is.
echo "// The end." >>internal/core/auth/auth.go
check "a later change is reported" [ "$(scripts/weaker.sh)" = "- security code changed: internal/core/auth/auth.go" ]
git checkout -q internal/core/auth/auth.go

echo "Now make check-full, in the new app:"
make check-full
