# The commands that only the template has.
.PHONY: setup

setup: ## Turn this template into your own app: make setup NAME=my-app
	@template/setup.sh
