# Stargo

A GitHub template for web apps that are built with coding agents such as Claude Code and Codex. It is a working app with the parts that most apps need, a fixed structure for the rest, and checks that catch the mistakes that agents make. Go, TypeSpec, Postgres and React.

**Status: in development.** You can use it now for an app in which people sign in with single sign-on. Much of the plan is not built yet, and there is no first version. An app that you make now does not receive later improvements by itself.

**The tables can still change before the first version.** A database that was made with an earlier copy of the template cannot be updated to this one: the migrations stop with an error, and the data stays as it was. Start with an empty database.

| Works now | Not built yet |
|---|---|
| Single sign-on (OpenID Connect), sessions, administrators | Sign-in by email with password, account page |
| Teams with roles. Postgres itself refuses the data of other teams | Inviting and managing the people in a team |
| Typed API with validation, jobs, email, logs, metrics | File uploads, Excel export, history of changes |
| Example pages: a table with search and pages, and a form | More ready-made parts for pages, a menu for phones |
| `make feature`, `make check` and a hook that keeps an agent from finishing with failing checks | |
| Docker with HTTPS, Linux and Windows servers, daily backups | Staging, going back to an earlier version, alerts, backups in another place |

The [design](template/DESIGN.md) has the plan and the reason behind each choice.

## Make an app

You need Git, Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`, on Linux, macOS or WSL2.

1. Copy the files of this repository to a new repository of your own, with the button **Use this template** at the top of this page. This command does the same: `gh repo create my-app --private --clone --template FelixClements/stargo`
2. In the new folder, run `make setup`. It asks for the name of your app, puts that name everywhere, removes what is only for the template, checks the result and saves it in a commit. It can also protect the main branch on GitHub. A coding agent uses `make setup NAME=my-app`, which asks nothing. For an app within one company, add `NEW_USERS=shared-team`: everybody then joins one team, instead of starting with a team of their own.
3. Run `make dev`, and open http://localhost:5173.

Then tell your coding agent what the app must do. It finds its instructions in `AGENTS.md`. The app gets a README of its own, and [docs/production.md](docs/production.md) explains how to put it on a server.

## Try it without making an app

`make dev` also works here. Sign in as `admin@example.com` or `user@example.com`, password `password`.

## Change the template

[template/README.md](template/README.md) explains how.

## Licence

[MIT](LICENSE)
