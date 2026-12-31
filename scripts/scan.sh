#!/usr/bin/env bash
# Looks for known vulnerabilities in the dependencies and for secrets in the files.
# Runs every scan, also after one has failed.
set -euo pipefail
cd "$(dirname "$0")/.."

failed=0
go tool -modfile=tools.mod govulncheck ./... || failed=1
npm --prefix web audit --omit=dev --audit-level=moderate || failed=1
docker run --rm -v "$PWD:/app:ro" ghcr.io/gitleaks/gitleaks:v8.30.0 dir /app --config /app/.gitleaks.toml --no-banner --redact || failed=1
exit $failed
