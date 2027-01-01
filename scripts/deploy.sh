#!/usr/bin/env bash
# Puts a version of the app on this server. GitHub starts this with a key that can do nothing else:
# see "Staging and production" in docs/production.md. By hand:
#   scripts/deploy.sh deploy 57-1a2b3c4    This version, which GitHub has made
#   scripts/deploy.sh back                 The version that ran before this one
# An older version does not start when a newer one has removed something from the database that it may
# need. With `anyway` at the end, it does.
set -euo pipefail
umask 077

stop() { echo "error: $1" >&2; exit 1; }
setting() { sed -n "s/^$1=//p" .env | tail -n 1; }
compose() { docker compose --progress quiet "$@"; }

# GitHub sends a name and a password for its storage, which work only during the release.
pull() (
  user='' password=''
  [[ -t 0 ]] || read -r -t 10 user password || true
  if [[ -n $password ]]; then
    DOCKER_CONFIG=$(mktemp -d)
    export DOCKER_CONFIG
    trap 'rm -r "$DOCKER_CONFIG"' EXIT
    docker login "${image%%/*}" --username "$user" --password-stdin <<<"$password" &>/dev/null
  fi
  docker pull --quiet "$1" >/dev/null
)

# The image also has the files that belong to this version: compose.yaml, deploy/ and scripts/.
use() {
  local container
  container=$(docker create "$1")
  docker cp --quiet "$container:/server/." .
  docker rm "$container" >/dev/null
  sed -i '/^APP_IMAGE=/d' .env
  echo "APP_IMAGE=$1" >>.env
  compose build --quiet caddy backup
}

main() {
  local command version anyway image old is_first=
  cd "$(dirname "$0")/.."
  # A second release waits for the first one.
  exec 9>.release-lock
  flock 9
  read -r command version anyway <<<"${SSH_ORIGINAL_COMMAND:-$*}"
  image=$(setting IMAGE)
  old=$(setting APP_IMAGE)
  [[ -n $image ]] || stop "fill in IMAGE in .env"
  if [[ $command == back ]]; then
    anyway=$version
    version=$(grep -vxF "${old##*:}" releases | tail -n 1) || stop "no other version has run here"
  fi
  [[ $command =~ ^(deploy|back)$ && $version =~ ^(test-)?[0-9]+-[0-9a-f]{7}$ && $anyway =~ ^(anyway)?$ ]] ||
    stop "use: deploy <version>, or back. Add anyway to go back past a risky migration"
  docker image inspect "$image:$version" &>/dev/null || pull "$image:$version" ||
    stop "version $version is not there. Did it work on staging?"
  exec </dev/null

  [[ -n $old || -e compose.yaml && -n $(compose ps --all --quiet app) ]] || is_first=yes
  if [[ -z $is_first ]]; then
    # What goes wrong can have data of people or the address of a server, so GitHub does not get to see it.
    if [[ $command == deploy ]]; then
      { compose up -d --wait postgres && compose run --rm --no-deps -T backup once; } &>failed-release.log ||
        stop "there is no backup, so nothing was changed. See failed-release.log on the server"
    fi
    use "$image:$version"
    # The old version still runs.
    if ! compose run --rm --no-deps -T migrate migrate ${anyway:+"$anyway"} &>failed-release.log; then
      use "${old:-myapp}"
      grep -o 'Going back.*' failed-release.log >&2 || true
      stop "the database could not be changed, so the old version still runs. See failed-release.log on the server"
    fi
  else
    use "$image:$version"
  fi
  if compose up -d --wait --remove-orphans; then
    echo "$version" >>releases
    echo "Version $version runs.${old:+ The one before was ${old##*:}.}"
    docker images "$image" --format '{{.Repository}}:{{.Tag}}' | tail -n +11 | xargs -r docker rmi &>/dev/null || true
    return
  fi

  compose logs --tail 100 migrate app &>failed-release.log
  [[ -z $is_first ]] || stop "the app does not start. See failed-release.log on the server"
  use "${old:-myapp}"
  compose run --rm --no-deps -T migrate migrate anyway &>>failed-release.log &&
    compose up -d --wait --remove-orphans || stop "the new version does not start, and the old one does not either. See failed-release.log on the server"
  stop "the new version does not start, so the old one is back. See failed-release.log on the server"
}

main "$@"; exit
