# Stargo

A GitHub template for web apps that are built with coding agents such as Claude Code and Codex. It is a working app with the parts that most apps need, a fixed structure for the rest, and checks that catch the mistakes that agents make. Go, TypeSpec, Postgres and React.

**Status: in development.** You can use it now for an app in which people work in teams. All parts are there, but coding agents have not tried it enough yet, and there is no first version. An app that you make now does not receive later improvements by itself.

**The tables can still change before the first version.** A database that was made with an earlier copy of the template cannot be updated to this one: the migrations stop with an error, and the data stays as it was. Start with an empty database.

What is in it:

- Sign-in by email with a password, single sign-on (OpenID Connect), or both. A page for your own account
- Teams with roles and invitations. Postgres itself refuses the data of other teams. Administrators find and block users
- Typed API with validation, jobs, email, logs, metrics
- Files with a record, lists as an Excel file, and a history of who changed what
- Ready-made parts for pages: tables, forms, windows and messages, also on a phone and with only a keyboard. Example pages use each part
- `make feature`, `make check` and a hook that keeps an agent from finishing with failing checks
- Docker with HTTPS, Linux and Windows servers, daily backups of data and files, also encrypted in another place. Alerts, and errors of pages in the log. Releases from GitHub to a staging and a production server, and going back to an earlier version

The [design](template/DESIGN.md) has the plan and the reason behind each choice.

## Make an app

You need Git, Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`, on Linux, macOS or WSL2.

1. Copy the files of this repository to a new repository of your own, with the button **Use this template** at the top of this page. This command does the same: `gh repo create my-app --private --clone --template FelixClements/stargo`
2. In the new folder, run `make setup`. It asks for the name of your app and how people sign in, puts that name everywhere, removes what is only for the template, checks the result and saves it in a commit. It can also protect the main branch on GitHub. A coding agent uses `make setup NAME=my-app`, which asks nothing. [These choices](template/DESIGN.md#what-the-user-chooses) can be added:
   - `SIGN_IN=sso` for single sign-on, or `SIGN_IN=both`. Otherwise people sign in with an email address and a password.
   - `SIGN_UP=open` when everybody may make an account. Otherwise people need an invitation.
   - `NEW_USERS=shared-team` for an app within one company: everybody then joins one team, instead of starting with a team of their own.
3. Run `make dev`, and open http://localhost:5173.

Then tell your coding agent what the app must do. It finds its instructions in `AGENTS.md`. The app gets a README of its own, and [docs/production.md](docs/production.md) explains how to put it on a server.

## Try it without making an app

`make dev` also works here. It prints a link with which you make the first account.

## Change the template

[template/README.md](template/README.md) explains how.

## Licence

[MIT](LICENSE)
