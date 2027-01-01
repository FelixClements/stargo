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

# The image also has the files that belong to this version: compose.yaml, deploy/ and scripts/. Everything
# that can fail happens in the folder .next, so a release that stops here has changed nothing.
prepare() {
  local container next=(docker compose --project-directory .next --file .next/compose.yaml)
  rm -rf .next && mkdir .next && container=$(docker create "$1") || return 1
  docker cp --quiet "$container:/server/." .next || return 1
  docker rm "$container"
  { grep -v '^APP_IMAGE=' .env; echo "APP_IMAGE=$1"; } >.next/.env || return 1
  "${next[@]}" pull --quiet --policy missing --ignore-buildable || return 1
  docker image inspect "$1-caddy" "$1-backup" >/dev/null || "${next[@]}" build --quiet caddy backup
}

# switch .next .before: puts the files of .next in use, and keeps the ones of now in .before. The other way
# around goes back. It only gives files another name, which needs no network and no space on the disk.
switch() {
  local path file
  rm -rf "$2" && mkdir "$2"
  for path in "$1"/* "$1/.env"; do
    file=${path##*/}
    [[ ! -e $file ]] || mv "$file" "$2"
    mv "$path" .
  done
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
  # What goes wrong can have data of people or the address of a server, so GitHub does not get to see it.
  if [[ -z $is_first && $command == deploy ]]; then
    { compose up -d --wait postgres && compose run --rm --no-deps -T backup once; } &>failed-release.log ||
      stop "there is no backup, so nothing was changed. See failed-release.log on the server"
  fi
  prepare "$image:$version" &>failed-release.log ||
    stop "the version could not be prepared, so nothing was changed. See failed-release.log on the server"
  switch .next .before
  # The old version still runs.
  if [[ -z $is_first ]] && ! compose run --rm --no-deps -T migrate migrate ${anyway:+"$anyway"} &>failed-release.log; then
    switch .before .next
    grep -o 'Going back.*' failed-release.log >&2 || true
    stop "the database could not be changed, so the old version still runs. See failed-release.log on the server"
  fi
  if compose up -d --wait --remove-orphans; then
    echo "$version" >>releases
    echo "Version $version runs.${old:+ The one before was ${old##*:}.}"
    docker images "$image" --format '{{.Repository}}:{{.Tag}}' | tail -n +31 | xargs -r docker rmi &>/dev/null || true
    return
  fi

  compose logs --tail 100 migrate app &>failed-release.log
  [[ -z $is_first ]] || stop "the app does not start. See failed-release.log on the server"
  switch .before .next
  compose run --rm --no-deps -T migrate migrate anyway &>>failed-release.log &&
    compose up -d --wait --remove-orphans || stop "the new version does not start, and the old one does not either. See failed-release.log on the server"
  stop "the new version does not start, so the old one is back. See failed-release.log on the server"
}

main "$@"; exit
