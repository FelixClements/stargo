# Every command of this project. `make` shows the list.
SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

GO_TOOL := go tool -modfile=tools.mod
DEV := docker compose -f compose.dev.yaml
GENERATED := spec/openapi.yaml internal/gen/api/api.gen.go internal/core/internal/queries $(wildcard internal/features/*/internal/queries) web/src/core/schema.gen.ts web/src/routeTree.gen.ts

# Windows sets NAME to the name of the computer, also in WSL. Only `make ... NAME=` counts.
ifneq ($(origin NAME),command line)
NAME :=
endif

include template/template.mk # template-only

.PHONY: help dev services stop generate check check-generated check-full test-e2e test-production test-release scan build package feature remove-example protect

help: ## Show this list
	@grep -hE '^[a-z0-9-]+:.*##' $(MAKEFILE_LIST) | sed -E 's/:.*## /\t/' | expand -t 18

# npm installs again only when a lockfile changed.
%/node_modules: %/package-lock.json
	npm --prefix $* ci --no-audit --no-fund
	@touch $@

dev: services web/node_modules ## Run the app for development at http://localhost:5173
	@set -a; . dev/dev.env; set +a; go run ./cmd/app migrate
	@echo "The app: http://localhost:5173. Its emails: http://localhost:8025"
	@set -a; . dev/dev.env; set +a; \
	[[ $$SIGN_IN == email ]] || echo "Single sign-on: admin@example.com or user@example.com, password: password"; \
	! first=$$(go run ./cmd/app admin create admin@example.com 2>/dev/null) || echo "$$first" # fails when there already is one
	@trap 'kill 0' EXIT; (set -a; . dev/dev.env; set +a; go run ./cmd/app serve) & npm --prefix web run dev & wait -n

services: ## Start the database, test sign-in and mail catcher
	@$(DEV) up -d --wait --quiet-pull
	@$(DEV) exec -T postgres psql -qU postgres -c "DO 'BEGIN CREATE ROLE app_dev LOGIN PASSWORD ''dev''; EXCEPTION WHEN duplicate_object THEN NULL; END'"

stop: ## Stop those services (the data is kept)
	$(DEV) down

generate: spec/node_modules web/node_modules ## Regenerate all generated code
	npm --prefix spec run --silent build
	npm --prefix spec run --silent types
	$(GO_TOOL) oapi-codegen -config internal/gen/api/oapi-codegen.yaml spec/openapi.yaml
	rm -rf internal/core/internal/queries internal/features/*/internal/queries && $(GO_TOOL) sqlc generate
	npm --prefix web run --silent routes

check: check-generated ## Checks with a real database: run after every change
	@scripts/check.sh

check-generated: spec/node_modules web/node_modules
	@before=$$(find $(GENERATED) -type f | sort | xargs sha256sum); \
	out=$$($(MAKE) --no-print-directory generate 2>&1) || { echo "$$out"; exit 1; }; \
	after=$$(find $(GENERATED) -type f | sort | xargs sha256sum); \
	if [[ "$$before" != "$$after" ]]; then echo "error: generated code was out of date. It is up to date now; run make check again." >&2; exit 1; fi

check-full: export RACE := 1
check-full: check test-e2e test-production test-release scan ## All checks: run before a release

test-e2e: services build e2e/node_modules ## Browser tests of the built app
	@scripts/test-e2e.sh

test-production: ## Test compose.yaml here: HTTPS, database roles, backup and restore
	@scripts/test-production.sh

test-release: ## Test releases, going back, and a backup in another place, on a server in a container
	@scripts/test-release.sh

scan: ## Look for known vulnerabilities, secrets, and mistakes in the workflows
	@scripts/scan.sh

build: web/node_modules ## Build one binary with the frontend inside: bin/app
	npm --prefix web run --silent build
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/app ./cmd/app

package: web/node_modules ## Build the downloads for servers without Docker: bin/myapp-*.tar.gz
	npm --prefix web run --silent build
	@mkdir -p bin && scripts/package.sh

feature: ## Create the starting files of a feature: make feature NAME=invoices
	@go run ./tools/feature "$(NAME)"
	@$(MAKE) --no-print-directory generate
	@echo "Done. Now change these files to what you need, and run make check."

remove-example: ## Remove the items example
	@scripts/remove-example.sh
	@$(MAKE) --no-print-directory generate

protect: ## Protect the main branch on GitHub: changes need a pull request that passes the checks
	@scripts/protect.sh
