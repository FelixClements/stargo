# Guide for coding agents

A web app in one Go binary with a React frontend. The contract in `spec/` (TypeSpec) is the source of the API: the Go server code, the request validation and the TypeScript client are generated from it.

**After every change, run `make check` (about 10 seconds after the first run) and fix what it reports.** Before finishing work that touches the database, sign-in or pages, also run `make test-db` and `make test-e2e` (these need Docker). Run `make` for all commands.

## Where things are

| Path | Contents |
|---|---|
| `spec/features/<name>.tsp` | API operations and models |
| `db/migrations/`, `db/queries/<name>.sql` | Tables and SQL |
| `internal/store/<name>.go` | Database access. The only place that uses `store/gen` |
| `internal/api/<name>.go`, `<name>_test.go` | Handlers and their tests |
| `internal/jobs/<name>.go` | Background and scheduled jobs |
| `web/src/features/<name>/`, `web/src/routes/` | Pages and their addresses |
| `e2e/<name>.spec.ts` | Browser tests |
| `deploy/`, `compose.yaml` | Production: Docker, Linux and Windows |
| `internal/platform/`, `web/src/components/` | Code shared by features |

Never edit generated code: every `gen/` folder, `*.gen.ts` and `spec/openapi.yaml`. Run `make generate`.

## A new feature

1. `make feature NAME=invoices` creates a working feature with one text field, owned by a user, with tests and a page.
2. Change the contract, migration and queries to what you need. Then run `make generate`.
3. Change the store, handlers, tests and page. The compiler shows what no longer fits.
4. `make check`

For a smaller change, edit the same files in the same order. `items` is the complete example, if it is still there: paging, a sortable admin table, and an email job.

## Rules that the checks enforce

- Every operation has `@access(Access.public | Access.user | Access.admin)`.
- Every `user` operation has an `ownership["Items_get"]` test: another user gets 404. Exemptions with a reason go in `internal/api/ownership_exemptions_test.go`. Never add one, lower an access level or switch off a check only to make a check pass.
- Models are combined with `...Base`, never with `extends`.
- Every query file starts with `-- owns: <table>`. Only that file writes to the table.
- Handlers set every field of an answer, also when it is nil or empty.

## Rules that you must follow yourself

**Security**
- Every query for a user's data filters on `owner_id`, and store functions receive the `Actor`. Return `store.ErrNotFound` for data of someone else, not "forbidden".
- Never log secrets, session values or personal data. Never put them in job arguments.
- Never add a way around sign-in, not even for development.

**Sharing**
- Look for existing code before writing new code.
- Each table has one owning feature. Others read or change its data through the owner's functions in `internal/store`. They may join its table to read it.
- Move code that several features use to `internal/platform` or `web/src/components`.

**Database**
- Never change a migration that has run in production. Add a new one. `make feature` picks the next number.
- Go creates IDs (`newID()`) and times (`now()`), not the database.
- Changes that belong together use `s.Store.InTx`. Use only the `tx` store inside it.
- Records that users edit have a `version`. An update with an old version returns 409.

**Backend**
- Handlers return errors as they are. `writeError` in `internal/api/server.go` turns them into answers. Add new kinds of errors there.
- Lists use a cursor. Tables with sortable columns use page numbers (`TableQuery`).
- Send email only from a job. Add jobs with `s.Jobs.Enqueue(ctx, tx, ...)` in the transaction of the change that causes them. A job can run twice, so make that harmless. `session_cleanup.go` is an example of a scheduled job.
- Read a new setting in a `LoadConfig` function. Also add it to `.env.example` (in the lower part) and to `compose.yaml`.

**Frontend**
- Server data goes through TanStack Query and the typed client in `web/src/api`. Never call `fetch` directly.
- A route appears in the menu through `staticData: { nav: { label, order, adminOnly } }`. `adminOnly` only hides the link: the protection is `@access(Access.admin)`.
- Show errors with `ErrorMessage`. Use the components in `components/ui` before making new ones.
- The content security policy blocks inline scripts and other websites.

**Production**
- The app must keep working in all four ways that `README.md` describes. `scripts/test-server.sh` and `scripts/test-server.ps1` test the ones without Docker. They change the computer they run on, so run them only on a throwaway machine. The release workflow does that.
- A change to backup or restore belongs in `deploy/backup.sh` with `scripts/restore.sh`, in `deploy/linux/server.sh` and in `deploy/windows/server.ps1`.

## Trying the app

`make dev` runs everything at http://localhost:5173. Sign in as `admin@example.com` or `user@example.com`, password `password`. Sent emails appear at http://localhost:8025.
