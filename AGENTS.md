# Guide for coding agents

**This is still the template.** To make an app, first run `make setup NAME=my-app`. To change the template itself, first read `template/README.md`. <!-- template-only -->

A web app in one Go binary with a React frontend. The contract in `spec/` (TypeSpec) is the source of the API: the Go server code, the request validation and the TypeScript client are generated from it.

**After every change, run `make check` (about 10 seconds after the first run) and fix what it reports.** It needs Docker, or a Postgres server in `TEST_DATABASE_URL`. In Claude Code and Codex it also runs when you finish, and you get its errors back. Before finishing work that touches sign-in or pages, also run `make test-e2e` (needs Docker). Run `make` for all commands.

## Where things are

| Path | Contents |
|---|---|
| `internal/features/<name>/` | A feature: `<name>.tsp` (contract), `<name>.sql` (queries), `store.go`, `handlers.go`, `jobs.go` |
| `internal/app/` | `features.go` names every feature. The tests of the operations are here too |
| `internal/core/` | Shared by features: `db`, `auth`, `users`, `jobs`, `mail`, `config`, `server`, `contract` |
| `db/migrations/` | Tables |
| `web/src/features/<name>/`, `web/src/routes/` | Pages and their addresses |
| `web/src/core/`, `web/src/components/ui/` | Typed client, layout and components, shared by features |
| `e2e/<name>.spec.ts` | Browser tests |
| `deploy/`, `compose.yaml` | Production: Docker, Linux and Windows. `docs/production.md` explains it |

Never edit generated code: `internal/gen/`, every `internal/queries/` folder, `*.gen.ts` and `spec/openapi.yaml`. Run `make generate`.

## A new feature

1. `make feature NAME=invoices` creates a working feature with one text field, owned by a user, with tests and a page.
2. Change the contract, migration and queries to what you need. Then run `make generate`.
3. Change the store, handlers, tests and page. The compiler shows what no longer fits.
4. `make check`

For a smaller change, edit the same files in the same order. `items` is the complete example, if it is still there: paging, a sortable admin table, and an email job.

## Rules that the checks enforce

- Every operation has `@access(Access.public | Access.user | Access.admin)`.
- Every `user` operation has an `ownership["Items_get"]` test, in which another user really calls that operation for a record of the owner and gets 404, or does not see it in a list. Exemptions with a reason go in `internal/api/ownership_exemptions_test.go`.
- Every query filters on `owner_id = @owner_id`, with other conditions that contain `OR` between parentheses. If a query must reach records of everybody, put `-- all users: <reason>` below its name. For administrators, put `-- for administrators` below its name and give the store function an `Admin` (`actor.AsAdmin()`).
- Models are combined with `...Base`, never with `extends`.
- Every query file starts with `-- owns: <table>`. Only that file writes to the table.
- Handlers set every field of an answer, also when it is nil or empty.
- Text that a client sends has a `@maxLength` or `@format`.
- Features use core, and core never uses a feature. A feature uses another feature only through its exported functions, never through its queries.
- SQL is only in the `.sql` files, addresses only in the `.tsp` files, and settings only in `LoadConfig` functions and `compose.yaml`.
- Queries run in a transaction: `db.InTx`. Changes that belong together use one, with only its `tx` inside it.
- A migration on the main branch never changes: add a new one. `make feature` picks the next number. One that can lose data or fail on existing data needs a line `-- risky: <why this is safe>`.
- The log gets fixed messages and only the values listed in `internal/guard`. Job arguments are IDs, and the job looks up the rest.
- The frontend uses the typed client in `web/src/core/client.ts`, never `fetch`, and has no `any`.
- No unused code, queries or dependencies.

`internal/guard`, the linter settings and the scripts decide what is safe. Never change them, skip a test, add an exemption or lower an access level only to make a check pass. `make check` lists what the user must know: weaker protection, public operations, changed security code and new dependencies. Tell the user about each point.

## Rules that you must follow yourself

**Security**
- Store functions for a user's data receive the `Actor`. Return `db.ErrNotFound` for data of someone else, not "forbidden".
- Never add a way around sign-in, not even for development.

**Sharing**
- Look for existing code before writing new code.
- Each table has one owning feature. Others read or change its data through the exported functions of that feature. They may join its table to read it.
- Move code that several features use to `internal/core` or `web/src/core`.

**Database**
- Go creates IDs (`db.NewID()`) and times (`db.Now()`), not the database.
- Records that users edit have a `version`. An update with an old version returns 409.

**Backend**
- Handlers return errors as they are. `writeError` in `internal/core/contract/contract.go` turns them into answers. Add new kinds of errors there.
- Lists use a cursor. Tables with sortable columns use page numbers (`TableQuery`).
- Send email only from a job. Add jobs with `h.Queue.Enqueue(ctx, tx, ...)` in the transaction of the change that causes them. A job can run twice, so make that harmless. `internal/core/auth/cleanup.go` is an example of a scheduled job.
- Read a new setting in a `LoadConfig` function. Also add it to `.env.example` (in the lower part) and to `compose.yaml`.

**Frontend**
- Server data goes through TanStack Query.
- A route appears in the menu through `staticData: { nav: { label, order, adminOnly } }`. `adminOnly` only hides the link: the protection is `@access(Access.admin)`.
- Show errors with `ErrorMessage`. Use the components in `components/ui` before making new ones.
- The content security policy blocks inline scripts and other websites.

**Production**
- The app must keep working in all four ways that `docs/production.md` describes. `scripts/test-server.sh` and `scripts/test-server.ps1` test the ones without Docker. They change the computer they run on, so run them only on a throwaway machine. The release workflow does that.
- A change to backup or restore belongs in `deploy/backup.sh` with `scripts/restore.sh`, in `deploy/linux/server.sh` and in `deploy/windows/server.ps1`.

## Trying the app

`make dev` runs everything at http://localhost:5173. Sign in as `admin@example.com` or `user@example.com`, password `password`. Sent emails appear at http://localhost:8025.
