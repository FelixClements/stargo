# How the app works

For everybody who changes the app. `AGENTS.md` has the steps and the rules, and [production.md](production.md) explains how to run it.

## One request

What happens when somebody saves an item:

1. The page calls `PUT /api/v1/teams/{teamId}/items/{id}` through the client in `web/src/core/client.ts`. Its types come from the contract, so a wrong address or field does not compile.
2. `internal/core/server` gives the request an ID, sets the security headers and refuses requests from other websites.
3. `internal/core/contract` holds the request to the contract, in this order: signed in (401), member of the team (404), high enough role (403), valid request (400). Text that Postgres cannot store is also a 400, for every operation. It leaves the member for the handler.
4. The handler in `internal/features/items/handlers.go` asks `teams.Current(ctx)` who this is, and starts a transaction for that team with `db.InTx`.
5. In that transaction, the handler uses the functions in `store.go` for data and those in `rules.go` for decisions. If one of them returns an error, nothing is saved.
6. `internal/core/contract` turns an error into an answer that the page can show. `db.ErrNotFound` becomes 404, `teams.ErrNotAllowed` 403, and a `db.VersionConflictError` 409. Other errors become 500, and only the log says why.

Somebody without a session gets the sign-in page. `internal/core/auth` handles signing in: with a password in `email.go`, and with single sign-on in `oidc.go`. The rest of the app does not see the difference. An operation with `@needs(Needs.email)` in the contract exists only when the settings turn that on. Otherwise its address gives a 404.

## Core and features

`internal/core` and `web/src/core` came with the app: sign-in, teams, the database, jobs, email. `internal/features` and `web/src/features` are what the app is about. Features use core, and core never uses a feature. `internal/app` puts them together, and `internal/app/features.go` is the list of features.

A feature uses another feature only through its exported functions, with the same `tx`. Its queries are in a folder that Go closes for the others.

## Teams

Every record of a feature belongs to a team. Somebody who works alone is a team of one.

People join a team with an invitation, and everybody can make another team. With `NEW_USERS=shared-team`, only administrators can. `internal/core/members` and the page `/t/<team>/team` do this, for every app.

Somebody can delete their account, and what they made for the team stays, without an author. So a column for a person is `uuid REFERENCES users (id) ON DELETE SET NULL`, without `NOT NULL`, and a page shows something sensible when it is empty. `make check` looks at this.

| Role | In code | May |
|---|---|---|
| Owner | `teams.RoleOwner` | Everything of a manager, and rename or delete the team. Each team has at least one |
| Manager | `teams.RoleManager` | Everything of a member, and invite and remove people up to their own role. In the example, also change the items of others |
| Member | `teams.RoleMember` | Use the features |

`@access(Access.manager)` in the contract is for operations that a member may never do. A rule that depends on the record, such as "only the author or a manager", is in `rules.go`. The administrator of the app is not a role in a team, and gives no access to the data of teams.

### Why one team cannot see the data of another

Postgres checks this for every row, with a policy on each table (row-level security):

- `db.InTx` tells Postgres which team and user the transaction is for. The policy compares `team_id` with that team. A query without a filter returns only the records of the team, and so does a wrong one.
- A new record gets the team and the author by itself: `DEFAULT app_team()` and `DEFAULT app_user()`.
- References between tables of features include `team_id`, so they cannot point to a record of another team.
- The app signs in to Postgres with a user that does not own the tables and cannot skip the policies. It refuses to start with another kind of user. Migrations use the owner, which the policies do not limit.
- Core has transactions of its own (`db.InCore` and `db.DoInCore`), for users, sessions and teams. The tables of features are empty in those. The linter keeps features away from them.
- `internal/core/db/catalog_test.go` reads the structure of the migrated database. It fails when a table lacks one of these protections, or when a view or function goes around them.

In the transaction of a team, `users` and `team_members` have only the people of that team. How they sign in is in other tables, such as `passwords` and `sessions`. In the transaction of a team, those are empty.

## A table of a feature

```sql
CREATE TABLE invoices (
    team_id     uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id          uuid NOT NULL,
    customer_id uuid NOT NULL,
    created_by  uuid DEFAULT app_user() REFERENCES users (id) ON DELETE SET NULL,
    PRIMARY KEY (team_id, id),
    FOREIGN KEY (team_id, customer_id) REFERENCES customers
);
CREATE INDEX invoices_customer ON invoices (team_id, customer_id);
SELECT separate_teams('invoices');
SELECT keep_history('invoices');
```

A reference that may become empty needs `ON DELETE SET NULL (customer_id)`, with the column. A view needs `WITH (security_invoker = true)`.

## History

Postgres itself writes who changed what in a table with `keep_history`, in the same transaction as the change. The app can only read it. Managers see the history of the team, and a page can show that of one record.

The history keeps the old and new values for a year, also of what somebody deleted. Use a hidden column for what must really be gone: `SELECT keep_history('patients', hidden => '{illness,medicine}')`. The history then only tells that it changed. Hide `file_id` when the name of a file says too much. For a table with parts of another record, such as the lines of an invoice, give the column with that record: `SELECT keep_history('invoice_lines', 'invoice_id')`.

## Files

The content of a file is in a folder (`FILES_FOLDER`), under a random name. The table `files` has its name, type and size. A feature connects files to its records in a table of its own, and `owns_files` sees to it that a file goes together with its record.

- **Adding:** `files.Store.Add` checks the size, the type and the space of the team while the file comes in. Then it saves the file and the connection in one transaction. One function of the feature decides whether this person may change the record, before the file comes in and again when it is there. The other one connects the file to the record.
- **Reading:** the feature finds the file through its record, and `files.Store.Open` gives the content. So whoever may not see the record, cannot get the file.
- **Deleting:** the record goes at once, and the content two days later, with the daily job in `internal/app/cleanup.go`. Until then, its name ends with `.gone`. The job does this with every file that the database does not know, so each app needs a folder of its own.

An operation that accepts a file has `...FileUpload` in the contract. `internal/core/contract` then does not read the request in memory, and lets it be larger and take longer.

## Jobs

A job is saved in the transaction of the change that causes it, and remembers the team and the user of that transaction. It runs later, for the same team, with `db.InTx(ctx, job.Team, ...)`. A job of somebody who left the team in the meantime does not run. A job at a fixed time runs once for each team. A job that fails is tried again, so it can run twice.

## What is generated

| From | Made |
|---|---|
| `internal/**/*.tsp` | `spec/openapi.yaml`, `internal/gen/api` for the server, `web/src/core/schema.gen.ts` for the pages |
| `internal/**/*.sql` and `db/migrations` | Go code for the queries, in `internal/queries` next to them |
| `web/src/routes` | `web/src/routeTree.gen.ts` |

`make generate` makes all of it again. The files are in Git, so that you can read them.
