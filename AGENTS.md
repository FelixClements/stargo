# Guide for coding agents

**This is still the template.** To make an app, first run `make setup NAME=my-app`. To change the template itself, first read `template/README.md`. <!-- template-only -->

A web app in one Go binary with a React frontend. People work in teams, and Postgres itself refuses the data of other teams. The API is described in TypeSpec, and the server code, the validation and the TypeScript client are generated from that.

**After every change, run `make check` (about 20 seconds) and fix what it reports.** It needs Docker, or a Postgres server in `TEST_DATABASE_URL`. In Claude Code and Codex it also runs when you finish, and you get its errors back. After a change to pages or sign-in, also run `make test-e2e` (needs Docker). Run `make` for all commands.

## Where things are

| Path | Contents |
|---|---|
| `internal/features/<name>/` | A feature: `<name>.tsp` (contract), `<name>.sql` (queries), `rules.go` (calculations and decisions), `store.go` (data), `handlers.go`, `jobs.go`, and tests |
| `internal/app/features.go` | The list of features |
| `internal/core/` | Shared by features: see below |
| `db/migrations/` | Tables |
| `web/src/features/<name>/` | Pages of a feature. Their addresses are in `web/src/routes/t/$teamId/` |
| `web/src/core/`, `web/src/components/ui/` | Client, layout and components, shared by features |
| `e2e/<name>.spec.ts` | Browser tests |

[docs/architecture.md](docs/architecture.md) explains how a request, a team and a job work, with an example of a table. [docs/production.md](docs/production.md) is about servers.

Never edit generated code: `internal/gen/`, each `internal/queries/`, `*.gen.ts` and `spec/openapi.yaml`. Run `make generate`.

## A new feature

1. `make feature NAME=invoices` creates a working feature with one text field, that belongs to a team, with tests and a page.
2. Change the contract, the migration and the queries to what you need. Then run `make generate`.
3. Write each calculation and each decision as a function in `rules.go`, with a table of exact examples in `rules_test.go`. Ask the user when you are not sure about an outcome.
4. Change the store, handlers, pages and tests. The compiler shows what no longer fits. The browser test does the main task and checks the exact outcome on the screen.
5. `make check` and `make test-e2e`

For a smaller change, edit the same files in the same order. `items` is the complete example, if it is still there: a table with search, sorting and pages, a form, a rule, and an email job.

## What core offers

| Need | Use |
|---|---|
| Who asks, in which team, with which role | `teams.Current(ctx)`, and `role.AtLeast(teams.RoleManager)` |
| A transaction | `db.InTx(ctx, member.Team, func(tx db.Tx) ...)`. One for changes that belong together |
| A new ID, the time | `db.NewID()`, `db.Now()` |
| Nothing found, not allowed, changed by somebody else | Return `db.ErrNotFound`, `teams.ErrNotAllowed` or `db.VersionConflictError` |
| Another problem that the user can solve | Return `problem.New(status, code, text)`, or `problem.Invalid(text)`. The page shows the text |
| A person in the team | `users.Get(ctx, tx, id)` |
| Work in the background, also at fixed times | `jobs.Register`, `Queue.Enqueue` and `jobs.EveryTeam`: see the top of `internal/core/jobs/jobs.go` |
| Email | `job.Mail.Send`, only in a job. Text that a user typed goes through `mail.Text`, and the link in `Message.Link` starts with `job.PublicURL` |
| Files with a record | A table with `SELECT owns_files(...)`, `files.Store`, and `<Files>` in `web/src/core/files.tsx`. Copy `item_files` of the example |
| An Excel file | `excel.New`, and `save` in `web/src/core/files.tsx` |
| Who changed what | `SELECT keep_history(...)` in the migration, required for each table. `history.OfRecord` and `<History>` show it |
| Money | Whole cents: `money.Percent`, `formatMoney` and `parseMoney` |
| Dates, numbers and amounts in a page | `web/src/core/format.ts`: the language and time zone of the app, not of the browser |
| Lists | `...TableQuery` for a table that people sort, `...CursorQuery` with `db.DecodeCursor` for a long list. `keepRowsOf(teamId)` keeps the rows in sight while the next page comes |
| The team, the title, and no data yet in a page | `useTeam()`, `<Title>`, `<Waiting>` and `<Empty>` |
| A form | `<Form>` and `<Field>`. They show what is wrong and send once |
| Another change, such as a button | `useChange`, `<ErrorMessage>`, and `<ConfirmButton>` before deleting. `say` shows a short message |
| A table | `<DataTable>` with `inAddress` in the route: search, sorting and pages. `<Rows>` is only the table |
| A page without signing in | `staticData: { public: true }` in its route |
| Tests of operations | `apptest.New(t)`: an app with an owner, manager, member, colleague and stranger. `app.StartJobs()` also runs the jobs, and `app.Mail` has the emails |

## Rules

The checks enforce most rules, and their messages say what to do. `make check` also lists what the user must know: weaker protection, public operations, changed core and new dependencies. **Tell the user about each point.** Never change a check, its settings, a test or an access level only to make a check pass.

These you must follow yourself:

- Look for existing code before writing new code. Move code that several features use to `internal/core` or `web/src/core`.
- Never add a way around sign-in, not even for development.
- A record that somebody may see but not change gives `teams.ErrNotAllowed`. The page hides the button, but the handler decides.
- Each table has one owning feature, named in `-- owns:` at the top of its `.sql` file. Others may join it to read, and change it only through functions of that feature.
- Records that people edit have a `version`. An update with an old version returns 409.
- A job can run twice, so make that harmless. Its arguments are IDs: it looks up the rest.
- A migration on the main branch never changes: add a new one. One that can lose data or fail on existing data needs a line `-- risky: <why this is safe>`. The version before must keep working with it: first add, and remove only in a later release.
- Read a new setting in a `LoadConfig` function. Also add it to `.env.example` (in the lower part) and `compose.yaml`.
- Put a page in the menu with `staticData: { nav: { label, order } }` in its route. Use the components in `components/ui` before making new ones.
- The app must keep working in all four ways of `docs/production.md`. A change to the backup belongs in `deploy/backup.sh` (Docker and Linux) and in `deploy/windows/server.ps1`, and one to restoring in `scripts/restore.sh`, `deploy/linux/server.sh` and `deploy/windows/server.ps1`. After a change to these, to `compose.yaml` or to `scripts/deploy.sh`, also run `make test-production` and `make test-release`. `scripts/test-server.*` changes the computer that it runs on, so run it only on a throwaway machine.

## Trying the app

`make dev` runs everything at http://localhost:5173. The first time, it prints a link to make the account of `admin@example.com`. With single sign-on, sign in as `admin@example.com` or `user@example.com`, password `password`. Sent emails appear at http://localhost:8025. In a browser test, `signInAs(page, "Uma User")` makes a real account.
