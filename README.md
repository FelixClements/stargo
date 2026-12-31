# Stargo

A GitHub template for web apps that are built with coding agents such as Claude Code and Codex. Go, TypeSpec, Postgres and React, with the parts that most apps need already built, and a fixed structure for the rest.

**Status: in development.** A working app with single sign-on is in [`app/`](app/). It is now being turned into the template, with teams, sign-in by email, file uploads and more. The [design](docs/DESIGN.md) has the plan and the reasons behind each choice.

## Try the app

You need Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`.

```sh
cd app
make dev
```

Then read [`app/README.md`](app/README.md). Coding agents start with [`app/AGENTS.md`](app/AGENTS.md).

## Licence

[MIT](LICENSE)
