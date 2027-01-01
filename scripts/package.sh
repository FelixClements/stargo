#!/usr/bin/env bash
# Makes the downloads for servers without Docker in bin/. Run through `make package`.
set -euo pipefail
cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for target in linux-amd64 linux-arm64 windows-amd64; do
  system=${target%-*} folder=$work/myapp-$target program=app
  [[ $system != windows ]] || program=app.exe
  cp -R "deploy/$system" "$folder"
  [[ $system != linux ]] || cp deploy/backup.sh "$folder"
  sed '1,/^# --- /d' .env.example | sed '1{/^$/d}' >"$folder/settings.env.example"
  CGO_ENABLED=0 GOOS=$system GOARCH=${target#*-} go build -trimpath -ldflags="-s -w" -o "$folder/$program" ./cmd/app
  tar -C "$work" -czf "bin/myapp-$target.tar.gz" "myapp-$target"
  echo "bin/myapp-$target.tar.gz"
done
