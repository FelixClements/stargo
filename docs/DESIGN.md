# Stargo: design

Status: **approved** (2026-12-29). Updated after an independent review by Gemini Neon and a study of Grit, a similar tool. The phase 1 app is in `app/`.

Stargo is a public command-line tool that creates a production-ready web app. The app is built to be extended by coding agents such as Claude Code and Codex.

```sh
npm create stargo@latest my-app -- --db postgres --auth oidc --yes
```

## 1. Goals

The app must be easy for a coding agent to understand, change and check. Three principles decide every trade-off, in this order:

1. **Mistakes are caught automatically.** A forgotten access check, an unvalidated request or a wrong field name fails the build or a test. It does not depend on someone remembering a rule.
2. **Small codebase.** An agent can read everything that matters for a change. A feature that most apps do not need stays out.
3. **One pattern.** There is one way to do each kind of work, and a command that creates the starting files for it.

The app is also ready for production on day one: HTTPS, backups, logs, metrics and migrations are included and tested.

### How we keep it small

- **Size limit:** a new app, including the example, has at most 10,000 lines written by hand. Generated code and the shadcn/ui components do not count. CI fails above the limit.
- **Every addition needs a reason:** it must be needed by most apps, or be hard to add safely later.
- **No admin panel, file storage, billing or AI features** are included. An agent adds them when an app needs them.

For comparison: a new Grit app with one added feature had about 900 files and 158,000 lines, including its own generated code (measured on 2026-12-28).

### What catches which mistake

| Mistake | Caught by |
|---|---|
| Operation without an access rule | TypeSpec build |
| Wrong address, field or type in the frontend | TypeScript, through the generated client |
| Wrong table or column in a query | `sqlc` |
| Handler missing for an operation | Go compiler |
| Response field forgotten | `exhaustruct` linter |
| Text without a maximum length in a request | TypeSpec build |
| Invalid input reaching a handler | Request validation |
| User reaching another user's data | Ownership test, which must prove that it tried. A check that every query filters on the owner |
| Records of every user in a normal operation | Go compiler: the store wants an `Admin`, and only sign-in can say that somebody is one |
| SQL, addresses or settings outside their place, the wrong store in a transaction | `internal/guard` |
| Personal data in the log or in job arguments | `internal/guard` |
| Migration that can lose data, or a change to an old one | `internal/guard`, `make check` |
| Ignored error, unsafe TLS, request without a time limit | `golangci-lint` |
| `any`, direct `fetch`, inserted HTML, forgotten promise | `oxlint` |
| Unused code | `knip` for the frontend, `unused` and `deadcode` for Go, `internal/guard` for queries and store functions |
| Skipped test, silenced warning | `internal/guard` |
| Work finished while the checks fail | A hook for Claude Code and Codex |
| Tests removed, access lowered, checks or security code changed, new public operations and dependencies | `scripts/weaker.sh` |
| Two requests that change the same memory | Go's race detector in `make check-full` |
| Generated code out of date | `make check` |
| A feature using another feature's tables directly | A check that only the owning store file writes to a table |
| App growing too large | Size limit in CI |

A mistake that agents make repeatedly gets a new check, not a new paragraph in `AGENTS.md`. Each check has a mistake in `tests/mistakes.py`: CI makes the mistake and expects the check to notice it. The file also contains correct code that the checks must accept.

The checks cannot know what the user wanted. Wrong calculations, pages that work differently than intended, slow queries and tests that prove nothing can pass. Only a browser test of the feature and a person who tries it notice those.

### How the checks are protected

An agent can also change the checks. Three layers deal with that:

1. **The hook** runs `make check` when an agent wants to finish. With errors, the agent goes back to work. If it stops without changing anything, the user sees that the checks fail.
2. **`scripts/weaker.sh`** compares the work with the main branch and lists what the user must know. `make check` shows the list, and the hook makes the agent report it to the user. It does not fail there, because such a change can be right. Without GitHub, it compares with the last commit that the hook reported about. An old migration that changed always fails.
3. **The `protection` workflow** runs the same script on GitHub, from the main branch, so that a pull request cannot change it. There it fails, and a person decides.

The first two run on the computer of the agent, so they stop mistakes and shortcuts, not sabotage. The third is a lock only when the main branch requires it, and when the agent does not use the login of the owner.

### Not in v1

- A mobile app with offline use, and multi-tenancy (separate companies in one app). These come first in v2. Section 6 describes how v1 prepares for them.
- Billing, passkeys, magic links and social login. Passkeys are the first of these to add later.
- `add` and `update` commands for existing projects.
- Kubernetes and cloud-specific deployment. Developing on Windows without WSL2.
- Any stack choice other than the two in section 2.

## 2. What the user chooses

| Choice | Options | Default |
|---|---|---|
| Database (`--db`) | `postgres`, `sqlite` | `postgres` |
| Access (`--auth`) | `oidc`: single sign-on with any OIDC provider<br>`accounts`: public sign-up with email and password | `oidc` |

This gives four combinations. All four must pass the full test suite before any release.

SQLite is described to users as "for small, single-server apps". It allows one running copy of the app.

The generated app contains only what was chosen. It has no unused database code and no runtime switch between databases.

## 3. Fixed stack

| Layer | Technology |
|---|---|
| API contract | TypeSpec, compiled to OpenAPI 3.0 |
| Backend | Go, standard `net/http` routing |
| Server code | `oapi-codegen` with `strict-server` |
| Request validation | `oapi-codegen/nethttp-middleware` |
| Database access | `sqlc`, with `pgx/v5` for Postgres or `modernc.org/sqlite` for SQLite |
| Migrations | `goose` |
| Background jobs | River |
| Frontend | React, TypeScript, Vite, TanStack Router, TanStack Query, shadcn/ui |
| API client | `openapi-typescript` and `openapi-fetch` |

Every tool version is pinned in the generated project. Go tools are pinned in a separate `tools.mod`, so their many dependencies stay out of the app's own `go.mod`. npm tools use the lockfile.

## 4. Generated project

```text
my-app/
├── AGENTS.md               # Short guide for coding agents
├── CLAUDE.md               # Points to AGENTS.md
├── Makefile                # Every command
├── stargo.json             # Choices and Stargo version
├── compose.yaml            # Production: app, migrations, Caddy, backups, Postgres if chosen
├── compose.own-proxy.yaml  # Addition for a server that already has a web server
├── compose.dev.yaml        # Development: mail catcher, plus test OIDC provider and Postgres if chosen
├── Dockerfile
├── deploy/                 # Caddy, database roles and backup script
│   ├── linux/              # Install script, systemd services and nginx example
│   └── windows/            # Install script and IIS configuration
├── scripts/                # Checks, restore and other longer commands
├── tools.mod               # Pinned Go tools
├── spec/
│   ├── main.tsp
│   ├── lib/                # The @access rule
│   └── features/items.tsp  # One file per feature
├── cmd/app/                # serve, migrate, health, admin
├── internal/
│   ├── api/                # Handlers, one file per feature
│   │   └── gen/            # Generated
│   ├── auth/               # Sessions and sign-in
│   ├── jobs/               # Background jobs
│   ├── store/              # Database access, one file per feature
│   │   └── gen/            # Generated
│   └── platform/           # Config, logs, metrics, mail
├── db/
│   ├── migrations/
│   └── queries/
├── web/
│   └── src/
│       ├── api/            # Generated types and the client
│       ├── components/     # Shared components; shadcn/ui is in ui/
│       └── features/       # One folder per feature
├── tools/feature/          # Creates the starting files for a feature
└── e2e/                    # Browser tests
```

Generated code is committed, so agents and reviewers can read it. CI fails if it is out of date.

### One pattern per feature

A complete new feature is built in this order:

1. `spec/features/<name>.tsp`
2. `db/migrations/` and `db/queries/<name>.sql`
3. `make generate`
4. `internal/store/<name>.go`
5. `internal/api/<name>.go` and its test
6. `web/src/features/<name>/`
7. `make check`

A smaller change skips the steps it does not need, but always ends with `make check`.

`make feature NAME=invoices` creates the starting files for all these steps: a working feature with one text field, owned by a user, including its tests, a simple page and a browser test. It passes `make check` immediately. The agent then changes the files to what the app needs.

The command takes only a name. It has no options for fields or types, because editing the files is just as easy and keeps the generator small. It never changes a feature that already exists.

The `items` example shows every step, including an ownership check, a list with paging, a sortable table, a background job, a scheduled job and a browser test. `make remove-example` deletes it. CI verifies that the app still passes afterwards.

### Sharing between features

Features are not isolated from each other. They regularly need the same data, components and rules. These rules prevent copies that drift apart:

1. **Every table has one owning feature.** Other features read or change its data through the owner's functions in `internal/store`. Example: invoices ask the customers feature for a customer's name.
2. **Tables may refer to each other** with foreign keys. A query may join another feature's table to read it, but only the owner writes to it.
3. **Look for existing code before writing new code.**
4. **Code used by several features moves to a shared place:** `internal/platform` for technical code, `web/src/components` for interface parts. Two similar pieces of code may stay separate while it is unclear whether they will remain the same.
5. **Security rules are never copied.** Access, ownership and session checks exist once.

A change that spans several tables runs in one database transaction, started by the handler and passed to each feature's store functions.

### Keeping the two databases alike

`sqlc` generates different Go types for each database. Only `internal/store` may use them. It returns plain Go types, so handlers, jobs and tests are the same for both databases.

To keep the SQL similar, Go creates IDs (UUIDv7) and timestamps (UTC). The database does not. SQLite stores timestamps as whole microseconds in an integer column, because text with a varying number of decimals sorts incorrectly.

## 5. Contract and validation

The TypeSpec files are the only source for the API.

### Routes

| Path | Handled by |
|---|---|
| `/api/v1/...` | Operations from the contract, with access checks and validation |
| `/auth/...` | Sign-in and sign-out, in `internal/auth` |
| `/healthz`, `/readyz` | Health checks |
| Everything else | The frontend |

The version in the address allows a later mobile app to keep working after the API changes, because users do not update apps immediately.

Validation applies only to `/api/`. Applied to the whole server, it would answer 404 for every other route. Because `/auth/...` is outside the contract, its routes have their own tests and rate limits.

### Models

Models are combined with spread (`...Base`), never with `extends`. With closed schemas, `extends` makes inherited fields lose their type in Go. `make generate` fails if the output contains `allOf`, and the message says to use spread.

### Access rules

Every operation must declare who may call it:

```typespec
@access(Access.user)
@post
create(@body body: CreateItem): CreatedItem | Problem;
```

The levels are `public`, `user` (signed in) and `admin`. An operation without `@access` does not compile. The level is written to OpenAPI as `x-access`. At startup, the app turns it into a security requirement for each operation. The app refuses to start if an operation has no level or an unknown one.

Checks run in a fixed order: **signed in (401), allowed (403), valid request (400), then the handler.** Someone who is not signed in learns nothing about the expected request.

### Requests

Middleware validates each request against the contract before the handler runs. It enforces lengths, ranges and required fields, applies defaults, and rejects unknown fields. Request bodies have a size limit.

### Errors

All errors under `/api/` use one `Problem` type marked with `@error`. It follows RFC 9457 (`application/problem+json`) and adds a stable `code` and a `requestId`. Without `@error`, TypeSpec reports errors as HTTP 200.

The validator, the generated server code and the cross-site protection return plain text by default. Each gets a custom error handler, and a test checks that all of them return `Problem`.

### Updates

Records that users can edit have a version number. An update sends the version it is based on. If someone else changed the record in the meantime, the answer is 409 with the current version. This prevents lost changes now and is the basis for offline use later.

### Lists

Lists use cursor paging by default. The cursor is an opaque text value that clients must not interpret. Tables that users can sort by different columns may use page numbers instead. Both have a default and a maximum page size.

## 6. Security

### Threats considered

The app is assumed to be reachable from the internet, even when it is meant for internal use. The design covers anonymous attackers, signed-in users who try to reach other people's data, stolen database copies, malicious websites, compromised packages, and mistakes by coding agents.

It does not protect against a compromised server or a malicious administrator.

### Sessions (both access types)

- The server stores sessions in the database. The browser never receives an access token.
- The cookie holds a random 256-bit value. The database stores only its hash.
- The cookie is `HttpOnly`, `Secure` and `SameSite=Lax`, with the `__Host-` prefix in production.
- A new session is created at every sign-in. Sign-out is a POST and deletes the session on the server.
- Go's `http.CrossOriginProtection` blocks cross-site changes.
- Session length is configurable. Default for `oidc`: 12 hours. Default for `accounts`: 30 days, or 7 days without activity.
- The user's role is read from the database on every request, so granting or removing admin rights works immediately.
- A scheduled job deletes expired sessions.
- `/api/v1/me` tells the frontend who is signed in. On a 401, the frontend goes to the sign-in page and returns to the same page afterwards.
- `app admin revoke-sessions <user>` ends all sessions of a user. It accepts a user ID or an email address, and refuses if an email address matches more than one user.

### `oidc`

- Authorization code flow with PKCE, state and nonce, handled by the Go server.
- State, nonce and the PKCE verifier are tied to the browser that started the sign-in, through a short-lived `HttpOnly` cookie. This stops an attacker from signing a victim in to the attacker's account.
- The signature, issuer, audience, expiry and nonce of the ID token are all checked.
- After sign-in, the app redirects only to paths within itself. Values such as `https://...` and `//...` are refused.
- Users are identified by issuer and subject, never by email address.
- A configured claim and value, such as a group or role, grants admin rights. The claim may be a single value or a list. If it is missing from the ID token, the app asks the provider's UserInfo endpoint.
- Admin rights are updated at every sign-in, so they are also **removed** when the claim is gone.
- Known limit: claims are read only at sign-in. A user disabled at the provider keeps access until the session ends or an administrator revokes it.

### `accounts`

**Passwords**

- Hashed with argon2id. Length from 12 to 128 characters, without composition rules.
- The number of hashes computed at the same time is limited, because each one uses a lot of memory.

**Email links**

- Email verification is required before the account can be used.
- Links hold a random 256-bit token, stored as a hash and usable once. Verification links last 24 hours and reset links 1 hour.
- Opening a link never uses it up, because mail scanners open links automatically. The page asks the user to confirm, which sends a POST.
- The token is in the part of the link after `#`, which browsers do not send to servers. This keeps it out of logs.
- A password reset ends all sessions.

**Abuse**

- Sign-up, sign-in, reset, resending of emails and token checks are all limited, per IP address and per email address.
- Repeated failures slow sign-in down but never lock an account completely. Otherwise, an attacker could lock out any user.
- Limits are stored in the database, so they hold across restarts.
- Responses do not reveal whether an address is registered. Sign-in does the same hashing work for unknown addresses, so response time does not reveal it either.
- Email addresses are trimmed, lowercased and unique.
- Signing up again with an unverified address replaces the earlier password and link. Unverified accounts are deleted after 7 days.

**First administrator**

- Created on the server with `app admin grant <email>`. Signing up first never grants admin rights.

### Ownership

`@access` cannot express "only the owner may edit this item". Store functions therefore receive the signed-in user, and another user's item returns 404.

One contract test covers this for the whole app:

- **Every** `user` operation must have an ownership test or an exemption with a reason. It does not matter whether an ID is in the path, the query or the request body.
- An ownership test uses two users: the first creates something, and the second must get 404 when trying to reach it.
- For lists, the second user's list must not contain it.
- All exemptions are in one short file, so a reviewer notices each new one. `/api/v1/me` is an example.

The same test calls every non-public operation without a session and expects 401. It calls every admin operation as a normal user and expects 403.

### Prepared for v2

Mobile apps, offline use and separate companies are not built in v1. These choices prevent a rewrite later:

- **Mobile sign-in:** one function finds the signed-in user for a request. In v2, it also accepts device tokens. Handlers do not change.
- **Mobile client:** the contract can also generate the API client for a mobile app.
- **Offline use:** IDs are UUIDs, so a phone can create them, and records have version numbers.
- **Separate companies:** store functions receive an `Actor` value instead of only a user ID. In v2, it also holds the company.

### Other measures

- A strict Content Security Policy: only the app's own scripts, and no `unsafe-eval`. Inline styles are allowed only if a component needs them. The Vite development server uses a looser policy, which the production build never contains.
- Client IP addresses come from `X-Forwarded-For` only when the request arrives from a configured proxy, and are read from right to left. The Compose file configures this for Caddy. Without it, all users would share one IP address and one rate limit.
- Secrets come from environment variables or files, and are never logged. The app refuses to start with missing or example secrets.
- The app has no "skip login" setting, not even for development.
- With Postgres, the Compose file sets up two roles: an owner for migrations, and an app role that cannot change the schema. `app migrate` grants the app role what it needs. A single database URL also works, because many hosted Postgres services provide only one. The app then logs a warning.
- The runtime image is distroless and runs as a non-root user.

Restricting an app to an internal network belongs in the firewall or Caddy. The documentation includes a Caddy example. An in-app IP check is left out because, behind a proxy, it sees only the proxy's address.

## 7. Background jobs

Jobs are always included and stored in the app's own database. A job is added in the same transaction as the change that caused it, so neither can exist without the other.

Emails are always sent through a job. Jobs run inside the app process. Scheduled jobs, such as deleting expired sessions, use River's periodic jobs.

Both access types include email over SMTP with TLS, configured through environment variables. It is required for `accounts` and optional for `oidc`.

River has its own migrations, so `app migrate` runs both `goose` and River's migrator. River's SQL is never copied into `db/migrations/`.

With SQLite, the app uses WAL mode, a 5-second busy timeout, foreign keys and a single write connection. Rate limits, jobs and normal requests share that connection, which is one reason SQLite is only for small apps.

River's SQLite support is officially experimental and its schema may still change. We pin River's version and run the same job tests on both databases. **If SQLite fails these tests, it moves to v2 and does not delay v1.**

## 8. Commands

| Command | What it does |
|---|---|
| `make dev` | Starts everything for local development |
| `make generate` | Regenerates all code |
| `make check` | Generated code, lint, types and tests with a real database. Target: under 60 seconds |
| `make check-full` | Adds browser tests, a test of the production setup, and vulnerability and secret scans |
| `make test-e2e`, `make test-production`, `make scan` | The separate parts of `make check-full` |
| `make build` | Builds the frontend, then one Go binary containing it |
| `make package` | Makes the downloads for Linux and Windows servers without Docker |
| `make feature NAME=...` | Creates the starting files for a new feature |
| `make remove-example` | Removes the example feature |

CI runs both checks. SQLite database tests already run in `make check`, because they need no server.

Three details from the original guide are corrected here:

- The frontend type check uses `tsc -b --noEmit`. With Vite's standard React template, `tsc --noEmit` checks no files.
- The embedded frontend folder has a committed placeholder, so Go checks work on a fresh clone.
- A linter (`exhaustruct`) reports response fields that a handler forgot to set. It checks only the generated API types, because elsewhere it would demand dozens of irrelevant fields.

### Signing in during development

`make dev` always starts a mail catcher. For `oidc`, it also starts a small test OIDC provider with ready-made admin and normal users. Agents and browser tests sign in the same way a real user does.

Vite forwards `/api` and `/auth` to the Go server, so the browser sees one address and cookies work as in production.

### Guidance for agents

`AGENTS.md` stays under about 100 lines. It contains the feature pattern, the rules for sharing between features, the commands and the few rules that tools cannot enforce. If a rule can be a check, it becomes a check and leaves the file.

## 9. Production

The same binary runs in four ways. This is not a choice in the command-line tool: every app contains all of them, because the difference is a few files.

| Way | HTTPS | Service and backups |
|---|---|---|
| Docker | Caddy, included | Compose |
| Docker behind another web server | That web server | Compose |
| Linux without Docker | nginx example | systemd |
| Windows without Docker | IIS | Windows service and Task Scheduler |

The database is Postgres in each of them. SQLite will also make sense on servers without Docker, once phase 5 has built it.

### Docker

The Compose file runs:

1. **Migrate**: runs `app migrate` once. The app starts only if it succeeds.
2. **App**: refuses to start if the app's or River's migrations are behind.
3. **Caddy**: provides HTTPS.
4. **Postgres**, if chosen.
5. **Backup**:
   - Postgres: a separate container with the matching Postgres client runs `pg_dump` on a schedule, with a read-only role.
   - SQLite: a scheduled job inside the app makes a consistent copy. The app image has no shell or scheduler, and a second container could cause file permission problems.

With a web server that is already there, `compose.own-proxy.yaml` leaves out Caddy and opens the app only to the server itself.

### Without Docker

One script per system does all the work: `server.sh` on Linux and `server.ps1` on Windows, each with `install`, `backup` and `restore`. `server.ps1 iis` also sets up IIS.

- **`install` also updates.** The first run creates the database and a settings file. After filling in that file, the same command starts the app. An update makes a backup and runs the migrations with the new version before it replaces the old one. If one of these steps fails, the old version keeps running.
- **Everything is in one folder:** `/opt/myapp` or `C:\Program Files\myapp`. The app reads its settings from `app.env` in that folder, also for commands that an administrator types.
- **The app has its own account**, which can read its program and settings but not change them. The passwords of the owner and backup roles are in a file that only administrators can read.
- **The app listens only on `127.0.0.1`.** The web server in front of it provides HTTPS.
- On Windows, the app writes a log file of at most 20 MB and keeps one older file. On Linux, the system keeps the log.
- The scripts need a Postgres on the same server. They do not install Postgres or the web server.

Pushing a version tag makes a release: GitHub builds the downloads, installs them on a Linux and a Windows server, runs the tests, and only then publishes them.

### All ways

Backup files are readable only by their owner. Old backups are deleted after a configurable time (default: 14 days).

Also included:

- JSON logs with request IDs.
- `/healthz` (process is running) and `/readyz` (database is reachable).
- Prometheus metrics on a separate port that is not published. This is one small file, and a monitoring server is not included.
- Clean shutdown that finishes open requests and running jobs.
- A restore script. It keeps the replaced data in a second database until the next restore. CI makes a backup, restores it and checks the data.

Backups stay on the same server unless the user configures another location. The documentation says this clearly.

## 10. Measuring the agent experience

Five standard tasks run in a freshly generated app:

1. Add a comments feature to items.
2. Add a filter and sorting to a list.
3. Add an admin-only page.
4. Add a scheduled email job.
5. Fix a planted bug.

These five are **development tasks**. We improve the template until agents do them well. Three more **release tasks** are kept aside and used only for the release decision. Otherwise, we would tune the template to its own exam. One release task adds a feature after `make remove-example`, when there is no example left to copy.

Hidden tests decide whether a task passed, including whether users can reach each other's data. A run also fails if the agent weakens a check, for example with an unjustified ownership exemption, a lower `@access` level or a disabled linter.

We record pass rate, time and tokens. The first results from phase 2 are the baseline for later versions.

In phase 2, the same agent also does the five development tasks in a new Grit app. This shows whether a small, strict codebase really helps agents. Grit is probably faster for standard screens, because it generates more. We publish the results either way. If Grit does better on most tasks, we stop and reconsider before building the command-line tool.

Each task runs three times in an isolated container, by hand, because runs cost money. All tasks run on Postgres + `oidc`. The other combinations get one run of two tasks each, to find problems specific to them.

**Release bar for v0.1, with Claude Code on Postgres + `oidc`:**

- At least 13 of 15 development runs pass.
- At least 7 of 9 release runs pass.
- No run has an access-control failure.

Codex runs the same tasks. Its results are published but do not block v0.1.

## 11. The command-line tool

- Published on npm as `create-stargo`, written in TypeScript with few dependencies and no install scripts.
- Checks for Node, Go, Docker and `make`, including minimum versions, and says exactly what is missing. Go must be 1.25 or newer, for `http.CrossOriginProtection`.
- Supports Linux, macOS and Windows through WSL2.
- Refuses to write into a folder that is not empty.
- Accepts only safe project names, because the name becomes part of paths and code.

| Flag | Meaning |
|---|---|
| `--db`, `--auth` | The two choices |
| `--module` | Go module path |
| `--yes` | Accept defaults for everything not given |
| `--json` | Machine-readable result |
| `--no-git`, `--no-install` | Skip those steps |

Without a terminal, it never asks questions. If a choice is missing and `--yes` is not set, it exits with an error that lists the missing flags.

### Repository

```text
stargo/
├── packages/create-stargo/   # The tool
├── template/
│   ├── base/                   # Shared by every app
│   ├── db-postgres/  db-sqlite/
│   ├── auth-oidc/    auth-accounts/
│   └── combinations/           # Only files that truly depend on both choices, mainly auth SQL
└── evals/                      # Tasks from section 10
```

Layers add whole files. Template files contain no `if` blocks, only the project name and module path as placeholders. This keeps them readable and testable as normal code.

Large files that depend on a choice are split, so that nobody maintains four copies of them:

- Go: each layer adds a small file, such as `db_postgres.go` or `auth_oidc.go`. `main.go` stays the same.
- Compose and `Makefile`: the main file includes a small file from each layer.
- `go.mod`: created by the tool from the dependencies each layer lists.

Phase 1 already uses this split, so that phases 3 to 5 do not have to rewrite it.

### Releases and upkeep

- MIT licence, hosted on GitHub.
- CI generates and fully tests all four combinations on every change to the template, and every week.
- Automated pull requests update dependencies.
- The owner approves every npm release. CI publishes it with provenance.

## 12. Build plan

Each phase ends with something that can be checked.

| Phase | Result | Done when |
|---|---|---|
| 1 | Postgres + `oidc` app, written by hand, including `make feature` | `make check-full` passes on a fresh clone and after `make feature`, the app deploys with Compose, and it is within the size limit |
| 1b | The app also runs behind another web server, and on Linux and Windows without Docker | The tests pass on a Linux and a Windows server in CI |
| 2 | The five development tasks, in our app and in Grit | Results recorded, weak spots fixed, and a decision to continue |
| 3 | The command-line tool | It reproduces the phase 1 app, and works without a terminal |
| 4 | `accounts` | Postgres + `accounts` passes, including a security review of sign-up and reset |
| 5 | SQLite, also on servers without Docker | Both SQLite combinations pass, or SQLite moves to v2 |
| 6 | Release v0.1 | Every shipped combination passes and the release bar in section 10 is met |

The owner reserves `create-stargo` on npm and a GitHub name, because this needs their accounts. `npm create stargo` installs `create-stargo`, so that is the only npm name the project needs. On 2026-12-29 it was free, but `stargo` was taken on both npm and GitHub. `stargostack` was free on GitHub.

## 13. Evidence and risks

### Tested in small prototypes on 2026-12-28

| Claim | Result |
|---|---|
| An operation without `@access` fails the build | Confirmed with TypeSpec 1.19.0 |
| Validation rejects empty, missing and out-of-range values, and applies defaults | Confirmed with `nethttp-middleware` 1.3.1 |
| Cross-site POST requests are blocked | Confirmed, returns 403 |
| Access is checked before validation: 401, then 403, then 400 | Confirmed, by turning `x-access` into security requirements at startup |
| Validation errors can use the `Problem` content type, and `/healthz` stays outside validation | Confirmed |
| With closed schemas, `extends` turns an inherited `id` into Go's `any`, and spread keeps `string` | Confirmed with `oapi-codegen` 2.9.0 |
| Go tools in `tools.mod` leave the app's `go.mod` unchanged | Confirmed with `sqlc` 1.32.0 |
| Unknown request fields are rejected | Works, with a workaround (see below) |
| River on SQLite retries failed jobs and respects rollbacks | Confirmed with River 0.51.3 |

**Workaround for unknown fields:** TypeSpec's `seal-object-schemas` option writes a form that `oapi-codegen` misreads, so unknown fields still pass. Rewriting it to `additionalProperties: false` during `make generate` fixes this.

### Decided while building phase 1

- **Test OIDC provider:** Dex. Its users and groups come from one file, and it has a simple sign-in form.
- **Only the owner writes to a table:** each query file starts with `-- owns: <table>`. A test fails when another file writes to that table, or when a table has no owner.
- **`exhaustruct`:** its option to check only some types does not work in version 4.0.0. `make check` filters its output instead. It runs as part of `golangci-lint`.
- **Size:** about 5,400 lines written by hand, of at most 10,000.

### Tested on a real server on 2026-12-29

A server with 1 processor and 843 MB of memory (plus swap), with Authentik as the sign-in provider:

- Installing by following the README, a reboot, a restore and an update with a new table all worked. The updates made the app unreachable for 2 to 8 seconds.
- Sign-in, granting and removing admin rights through a group, revoking sessions, sign-out, and the message when the provider is down all worked.
- Building needs about 1.1 GB of memory, so a small server needs swap.
- Not tested yet: a public certificate, because the hosting provider blocked ports 80 and 443.

### Decided for the ways without Docker on 2026-12-29

- **Postgres, not SQLite,** is the database on servers without Docker. The owner chose this. SQLite stays in phase 5.
- **IIS** is the web server on Windows, and nginx is the example on Linux.
- **IIS adds the visitor's port to `X-Forwarded-For`.** The app reads that form too. Otherwise, all visitors would share one rate limit.
- **Memory and disk,** measured once on the test server: about 80 MB and 130 MB without Docker, including Postgres. With Docker about 120 MB and 900 MB.

### Risks

| Risk | Response |
|---|---|
| River's SQLite support changes | Pinned version, shared tests, SQLite can move to v2 |
| `sqlc` handles SQLite less well than Postgres | Only `internal/store` depends on it |
| `sqlc` is awkward for optional filters and sorting | Task 2 in section 10 tests this. The example shows one approved approach |
| `make check` grows past 60 seconds | CI reports its duration |
| Grit already exists and has far more features | We do not compete on features. Phase 2 tests whether our approach is better for agents |
| `make feature` and the example drift apart | CI runs `make feature` in every combination and then the full checks |
| Three code generators can break on updates | Pinned versions and weekly full tests |

### Still to verify

- Whether `sqlc` handles the example's sortable table on SQLite. It does on Postgres.
- Trademarks and domain availability for "Stargo".

## 14. Choices made while writing this document

The owner did not choose these in the interview. Approving this document approves them. "Review" is Gemini Neon's opinion.

| # | Choice | Review |
|---|---|---|
| 1 | Sessions last 12 hours for `oidc`. For `accounts`: 30 days, or 7 days without activity | Agrees; inactivity limit added |
| 2 | Passwords have 12 to 128 characters | Agrees; maximum added |
| 3 | Two Postgres roles in Compose, with a single URL also allowed | Preferred one role in v1. Kept, but made optional |
| 4 | Release bar: 13 of 15 development runs and 7 of 9 release runs | Asked for separate release tasks (added) and for Codex to count too (not adopted for v0.1) |
| 5 | No in-app internal network check, unlike the original guide | Agrees |
| 6 | Another user's item returns 404, not 403 | Agrees |
| 7 | Cursor paging by default, page numbers for sortable tables | Asked for this exception |
| 8 | `make` and `npm` as the standard tools | Agrees |
| 9 | Metrics stay in v1 | Suggested cutting them. Kept, because the owner had already chosen them |
| 10 | Old backups are deleted after 14 days, and unverified accounts after 7 days | Not reviewed; added afterwards |
| 11 | Size limit of 10,000 lines written by hand | Not reviewed; the phase 1 app has about 5,400 |
| 12 | `make feature` takes only a name, without field options | Not reviewed; idea taken from Grit |
| 13 | Version numbers on editable records, and `/api/v1/` addresses | Not reviewed; prepares for mobile and offline use |
| 14 | The project stops for reconsideration after phase 2 if Grit does better on most tasks | Not reviewed |
