# Stargo

A starting point for web apps that are built with coding agents such as Claude Code and Codex. Go, TypeSpec, Postgres and React, with one pattern for every feature and checks that catch common mistakes automatically.

**Status: in development.** The complete app for Postgres with single sign-on is in [`app/`](app/). The command `npm create stargo`, public sign-up and SQLite come later. See the [design](docs/DESIGN.md) for the plan and the reasons behind each choice.

## Try the app

You need Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`.

```sh
cd app
make dev
```

Then read [`app/README.md`](app/README.md). Coding agents start with [`app/AGENTS.md`](app/AGENTS.md).

## Licence

[MIT](LICENSE)
