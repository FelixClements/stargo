# Stargo: design

Status: **approved** (2026-12-31). This version replaces the plan for a command-line tool that generates apps. Stargo is now a **GitHub template**: a working app with the parts that most apps need, and a fixed structure for the rest.

Section 11 is the build plan. Until a step there is done, the code can differ from this document.

## 1. Goals

People build their app with coding agents such as Claude Code and Codex. Four principles decide every trade-off, in this order:

1. **Ready-made instead of rebuilt.** An agent cannot get sign-in, teams, uploads or an Excel export wrong when they are already there and tested. It only writes what is unique to the app.
2. **Wrong code is impossible where it can be.** The database refuses to give data to another team. The compiler refuses an operation without an access rule. We prefer such a barrier over a test, and a test over a rule that reads the text of the code.
3. **One place for everything.** Each feature has the same files. There is one way to do each kind of work, and a command that creates the starting files.
4. **Small.** An agent can read everything that matters for a change. What most apps do not need is a guide, not code.

The app is ready for production on day one: HTTPS, staging, backups, logs, alerts and going back to an earlier version are included and tested.

### What a template cannot do

The part that an agent writes can still be wrong. A calculation can be valid code with a wrong result. The structure makes this easier to see and test (section 4), but does not prevent it.

GitHub makes a separate copy of a template. An app does not receive later improvements by itself (section 10).

### What is included

| Area | Included | Guide only |
|---|---|---|
| People | Single sign-on, email with password, teams, invitations, roles, user management, account page | Passkeys, social login |
| Data | Postgres, separation between teams, file uploads, Excel export, history of changes | Search engine, virus scanner |
| Screens | Layout, tables, forms, dialogs, messages, loading and empty states, phone layout, dark mode | More languages |
| Behind the screens | Typed API with validation, jobs, email, logs, metrics, errors from the browser, alerts | API keys, webhooks, live updates, AI features, payments, mobile app |
| Going live | Docker, Linux and Windows servers, staging and production, going back, backups in another place | Kubernetes, cloud-specific services |

Something moves from "guide only" to "included" when most apps need it, or when it is hard to add safely later.

## 2. Using the template

1. **Use this template** on GitHub, or `gh repo create my-app --template FelixClements/stargo`.
2. **`make setup`** asks for the name and how people sign in. It also works without questions, for agents: `make setup NAME=my-app SIGN_IN=email`.
3. **`make dev`** runs the app. An agent builds the features.

`make setup`:

- checks that Go, Node, Docker and Git are ready, and says exactly what is missing;
- starts only when there are no unfinished changes, so that Git can always bring back the start;
- accepts only safe names, and replaces `myapp` and the Go module path everywhere;
- removes everything that is only for the template itself, including itself, and gives the app its own README and workflows;
- keeps the version of the template in `template.json`, and the licence of the template in `docs/`, because the owner of the app decides about the licence of the app;
- saves the result in one commit on the computer, so that `make check` can compare later work with it, and ends with a clean `make check`;
- offers to push that commit and protect the main branch on GitHub, and does so only after a yes, because a template does not copy such settings. GitHub allows this in public repositories, and in private ones with a paid plan. If it is not possible, setup says so. `make protect` does the same later, also for who used setup without questions.

### What the user chooses

| Choice | Options | Default |
|---|---|---|
| `SIGN_IN` | `sso`: single sign-on with any OIDC provider<br>`email`: email with password<br>`both` | `email` |
| `SIGN_UP` | `invite`: only people with an invitation<br>`open`: everyone | `invite` |
| `NEW_USERS` | `own-team`: a new user starts with a team of their own<br>`shared-team`: every new user joins one team, for an app within one company | `own-team` |

These are settings of the running app, so an app can change its mind. The routes of a sign-in method that is off do not exist. The app refuses to start with `SIGN_UP=open` and `NEW_USERS=shared-team` when people can sign up by email, because strangers would then see the company's data. It also refuses to start when people sign in by email and `SMTP_HOST` is empty, because nobody could then finish an account.

With `SIGN_IN=sso`, the provider decides who may enter, so `SIGN_UP` does not apply to those users. A person who makes an account with an invitation starts in the team of the invitation, and only there. So an invitation to another team never opens the shared one. A person of the provider is different: the provider decided that they may come in, so they start as `NEW_USERS` says, and an invitation adds a team.

An account has exactly one way to sign in, for its whole life: a password or single sign-on. The database refuses a second one. So with `SIGN_IN=both`, somebody who uses both has two accounts, also with the same address. An app that moves from passwords to single sign-on uses `both` for a while: people are invited again and accept with single sign-on, the new accounts get the roles of the old ones, and then the setting becomes `sso`. The records stay in the team, with the old account as their author. We first built a way to connect the two, and took it out: most of the risks in the security review of step 3 came from it, and few apps need it.

With `shared-team`, only an administrator makes more teams. Its owner can invite strangers, and with that hand out accounts of an app that is for one company. [Section 7](#teams) tells what to do with teams from before this setting.

## 3. Fixed stack

| Layer | Technology |
|---|---|
| API contract | TypeSpec, compiled to OpenAPI 3.0 |
| Backend | Go, standard `net/http` routing |
| Server code | `oapi-codegen` with `strict-server` |
| Request validation | `oapi-codegen/nethttp-middleware` |
| Database | Postgres, with `sqlc` and `pgx/v5` |
| Migrations | `goose` |
| Background jobs | River |
| Frontend | React, TypeScript, Vite, TanStack Router, TanStack Query, shadcn/ui |
| API client | `openapi-typescript` and `openapi-fetch` |

Every tool version is pinned. Go tools are pinned in a separate `tools.mod`, so their many dependencies stay out of the app's own `go.mod`. npm tools use the lockfile. Automated pull requests update dependencies.

Postgres is the only database. Row-level security, which separates the teams, does not exist in SQLite, and one database keeps the template half as complicated.

## 4. Structure

```text
my-app/
├── AGENTS.md               # Short guide for coding agents
├── Makefile                # Every command
├── template.json           # Version of the template
├── compose.yaml            # Production with Docker
├── docs/
│   ├── architecture.md     # How the parts fit together
│   ├── production.md       # Installing, updating, what to do when something breaks
│   ├── updating.md         # Taking over improvements of the template
│   └── guides/             # Payments, API keys and other things that are not included
├── cmd/app/                # serve, migrate, health, admin
├── internal/
│   ├── core/               # From the template: ready, tested, rarely changed
│   │   ├── auth/           # Sign-in, sessions, passwords
│   │   ├── teams/  users/  # Teams, members, invitations, administration
│   │   ├── files/  excel/  history/
│   │   ├── jobs/  mail/  alerts/  money/
│   │   └── db/  contract/  server/  config/  logfile/
│   ├── features/           # What the app is about, one folder per feature
│   │   └── items/          # The example
│   ├── app/                # Puts core and the features together
│   └── gen/                # Generated from the contract: api/
├── spec/                   # main.tsp and the rules for contracts
├── db/migrations/
├── web/src/
│   ├── core/               # Layout, sign-in, tables, forms, API client
│   ├── components/ui/      # shadcn/ui
│   ├── features/items/     # Pages of a feature
│   └── routes/             # Addresses of pages
├── e2e/                    # Browser tests, one file per feature
├── deploy/                 # docker, linux, windows
├── scripts/  tools/        # Checks and the feature command
└── template/               # Only for the template itself; `make setup` removes it
```

Generated code is committed, so agents and reviewers can read it. CI fails if it is out of date.

The template itself runs as an app, from the top folder. There are no placeholders that make it unreadable or untestable.

### Core and features

- **Features use core. Core never uses features.** `internal/app` connects them.
- **A feature uses another feature only through its exported functions**, never through its queries. The generated Go code of its queries is in `internal/queries` in the folder of the feature, which Go itself closes for the others. The queries of core are together in `internal/core/internal/queries`.
- The linter guards both borders (`depguard` for Go, and its counterpart for TypeScript). Go itself refuses circular imports.
- An app may change core. `make check` then tells the user, because core contains the security of the app.

### One feature

```text
internal/features/invoices/
├── invoices.tsp        # What the API accepts and returns
├── invoices.sql        # Queries
├── rules.go            # Calculations and decisions: no database, no HTTP
├── store.go            # Reads and writes data
├── handlers.go         # Connects the API to the rules and the store
├── jobs.go             # Only when needed
├── rules_test.go       # Exact examples: 7.5 hours at 80 euro is 600 euro
└── invoices_test.go    # The operations, with a real database
```

The other places are a migration, `web/src/features/invoices/`, its address in `web/src/routes/`, and `e2e/invoices.spec.ts`.

`rules.go` exists because the worst mistakes are valid code that does the wrong thing. Without a database around it, a rule is easy to read and takes one line to test. The tests are a table of input and exact outcome, which the user can also read and correct.

Each feature has a browser test of its main task that checks the exact outcome on the screen.

`make feature NAME=invoices` creates all these files: a working feature with one text field that belongs to a team, with its tests, pages and history. It passes `make check` immediately. The agent then changes the files to what the app needs. The command takes only a name, because editing the files is just as easy. It never changes a feature that exists.

The `items` example shows every step: a table with search, sorting and pages, a form, a file, an export, a rule, a background job, and a browser test. `make remove-example` deletes it. CI checks the app as it is, after `make feature`, without the example, and after `make setup`.

### Shared code

1. **Look for existing code before writing new code.**
2. Code that several features use moves to core. Two similar pieces of code may stay separate while it is unclear whether they will remain the same.
3. A change that spans several features runs in one database transaction, started by the handler and passed on.
4. Go creates IDs (UUIDv7) and times (UTC), not the database.
5. Money is stored in whole cents and time in whole minutes or seconds. Core has the functions to calculate with them, round them and show them.

## 5. Teams and the separation of data

Every record of a feature belongs to a team. Somebody who works alone is a team of one. A user can be in several teams.

This is in the template from the start, because adding it later changes almost every table, query and page.

### Roles

| Role | May |
|---|---|
| Owner | Everything, including deleting the team and appointing owners |
| Manager | Invite and remove people, change roles below owner, see the history |
| Member | Use the features |

A team always has an owner. The administrator of the app is something else: a role for user management, without access to the data of teams.

### In the address

Operations of a team are under `/api/v1/teams/{teamId}/...` and its pages under `/t/{teamId}/...`. Links in emails and several open tabs then always show the right team. Someone who is not a member gets 404.

The menu shows the choice between teams only to users with more than one.

### In the database

Postgres refuses the data of other teams, with row-level security:

- Each table of a feature has a `team_id` and a policy that compares it with the team of the current transaction. A migration makes that policy with one function, `separate_teams`. The primary key is `(team_id, id)`, which is also the index that the policy needs.
- `internal/core/db` opens the transaction and sets the team and the user. A feature gets its queries only from there. Without a team, a query returns nothing.
- References between such tables include `team_id`, so a record cannot point to one of another team.
- Core has transactions of its own, for users, sessions and teams. In those, the tables of features are empty, and the linter keeps features away from them.
- **There is no way around it.** Jobs and scheduled work also run for one team at a time.
- The running app uses a role that does not own the tables and cannot skip the policies. The app refuses to start with another kind of role, so two roles are required.
- The owner role, which runs migrations, is not limited by the policies. Otherwise a migration that corrects data would silently change nothing.

A test reads the catalog of the migrated database. It fails for each table without a policy, `team_id`, safe references or history, unless it is on a short list of tables of core. It also refuses what works with the rights of the owner of the tables, such as an ordinary view or a `SECURITY DEFINER` function. This is a check of what the database really does, not of how a query is written.

Rules within a team, such as "only the author may change this", are part of a feature. The example shows one, with its test.

An administrator of the app sees no records of teams, so the example has no page for administrators.

## 6. Contract and validation

The TypeSpec files are the only source for the API.

### Routes

| Path | Handled by |
|---|---|
| `/api/v1/...` | Operations from the contract, with access checks and validation |
| `/auth/...` | Sign-in and sign-out, in `internal/core/auth` |
| `/healthz`, `/readyz` | Health checks |
| Everything else | The frontend |

The version in the address allows a later mobile app to keep working after the API changes, because users do not update apps immediately.

Validation applies only to `/api/`. Applied to the whole server, it would answer 404 for every other route. Because `/auth/...` is outside the contract, its routes have their own tests and rate limits.

### Models

Models are combined with spread (`...Base`), never with `extends`. With closed schemas, `extends` makes inherited fields lose their type in Go. `make generate` fails if the output contains `allOf`, and the message says to use spread.

### Access rules

Every operation must declare who may call it. An operation without `@access` does not compile.

| Level | Who |
|---|---|
| `public` | Everyone |
| `user` | Signed in: the own account, the own teams |
| `member` | Member of the team in the address |
| `manager`, `owner` | That role in the team, or a higher one |
| `admin` | Administrator of the app |

`member`, `manager` and `owner` need `{teamId}` in the address, and an operation with `{teamId}` needs one of them. The build fails otherwise.

The level is written to OpenAPI as `x-access`. At startup, the app turns it into a security requirement for each operation. The app refuses to start if an operation has no level or an unknown one.

Checks run in a fixed order: **signed in (401), member of the team (404), allowed (403), valid request (400), then the handler.** Someone who may not call an operation learns nothing about the expected request.

One contract test calls every operation without a session, as a member of another team, and with each lower role. It needs no list of operations, so a new operation is covered by itself.

### Requests

Middleware validates each request against the contract before the handler runs. It enforces lengths, ranges and required fields, applies defaults, and rejects unknown fields. Request bodies have a size limit.

### Errors

All errors under `/api/` use one `Problem` type marked with `@error`. It follows RFC 9457 (`application/problem+json`) and adds a stable `code` and a `requestId`. Without `@error`, TypeSpec reports errors as HTTP 200.

An invalid request also returns the fields that are wrong, each with a message that a person understands. The form shows it at the field. Users never see the text of the validator, such as a regular expression.

The validator, the generated server code and the cross-site protection return plain text by default. Each gets a custom error handler, and a test checks that all of them return `Problem`.

### Updates

Records that users can edit have a version number. An update sends the version it is based on. If someone else changed the record in the meantime, the answer is 409 with the current version. This prevents lost changes now and is the basis for offline use later.

The form keeps what the user typed, shows that somebody else changed the record, and lets the user choose.

### Lists

Lists have a default and a maximum page size. Tables that users can search and sort use page numbers. Long lists without sorting use a cursor, an opaque text value that clients must not interpret.

## 7. Security

### Threats considered

The app is assumed to be reachable from the internet, even when it is meant for internal use. The design covers anonymous attackers, signed-in users who try to reach other people's data, stolen database copies, malicious websites, compromised packages, and mistakes by coding agents.

It does not protect against a compromised server or a malicious administrator.

### Sessions

- The server stores sessions in the database. The browser never receives an access token.
- The cookie holds a random 256-bit value. The database stores only its hash.
- The cookie is `HttpOnly`, `Secure` and `SameSite=Lax`, with the `__Host-` prefix in production.
- A new session is created at every sign-in. Sign-out is a POST and deletes the session on the server.
- Go's `http.CrossOriginProtection` blocks cross-site changes.
- A session lasts 12 hours after single sign-on, and 30 days after a password. A session that nobody uses for 7 days always ends.
- Roles are read from the database on every request, so a change or a block works immediately.
- A scheduled job deletes expired sessions.
- Browsers do not keep the pages (`no-store`), so the back button after signing out shows nothing. A tab that still shows somebody else starts again when it comes to the front.
- `/api/v1/me` tells the frontend who is signed in and in which teams. On a 401, the frontend goes to the sign-in page and returns to the same page afterwards.
- A session remembers when somebody last showed in it who they are. Important changes need that to be at most 10 minutes ago: see [recent sign-in](#recent-sign-in).
- The account page shows where the user is signed in, and can end everything except this one session. An administrator can end all sessions of a user.

### Single sign-on

- Authorization code flow with PKCE, state and nonce, handled by the Go server.
- A start of a sign-in is a record in the database: what it is for, for which session, the nonce, the PKCE verifier and when it ends (10 minutes). The browser only gets a random secret in an `HttpOnly` cookie, of which the database keeps the hash, and state must fit that secret. This stops an attacker from signing a victim in to the attacker's account, and nobody can turn the start of one thing into another. A start works once, also when the sign-in fails after it.
- The signature, issuer, audience, expiry and nonce of the ID token are all checked.
- After sign-in, the app redirects only to paths within itself. Values such as `https://...` and `//...` are refused.
- Users are identified by issuer and subject, never by email address.
- A configured claim and value, such as a group or role, grants admin rights. The claim may be a single value or a list. If it is missing from the ID token, the app asks the provider's UserInfo endpoint.
- Admin rights are updated at every sign-in and every [recent sign-in](#recent-sign-in), so they are also **removed** when the claim is gone. They count only while the app uses the provider that gave them, and while the setting for them is there.
- The app asks the provider whether it checked the email address: first in the ID token, then with UserInfo. Everything that is present and not clearly true counts as not checked. The same is true when UserInfo fails, or when the answer is about another address than the one that the app uses. When UserInfo fails, signing in goes on, unless the app needs that answer for the address itself or for the rights of an administrator. Several providers say nothing. That is enough to accept an invitation for that address, because its secret was also sent there. It is not enough for `app admin grant <email>`, which then asks for the ID of the user.
- Addresses are only compared in the one form that the app uses: small letters without accents or other alphabets. An address of a provider that cannot have that form matches nothing.
- An answer of UserInfo that is a signed token (JWT) is not supported. It then counts as an answer that failed.
- Known limit: claims are read only at sign-in. A user disabled at the provider keeps access until the session ends or an administrator revokes it.

### Email with password

**Passwords**

- Hashed with argon2id. Length from 12 to 128 characters, without composition rules.
- The number of hashes computed at the same time is limited, because each one uses a lot of memory.

**Email links**

- Signing up asks only for the address. The name and the password come after opening the link in the email, so an account with an address that nobody checked does not exist, and nobody can leave a password behind for the real owner of an address.
- Links hold a random 256-bit token, stored as a hash and usable once. Links to finish an account last 24 hours and reset links 1 hour.
- Opening a link never uses it up, because mail scanners open links automatically. The page asks the user to confirm, which sends a POST.
- The token is in the part of the link after `#`, which browsers do not send to servers. This keeps it out of logs. The page takes it out of the address before it shows anything, so that it does not stay in the address bar or the history. After loading the page again, the link must be opened again. Only the secret of an invitation is kept, in the tab, because somebody may have to sign in first.
- A password reset ends all sessions.

**Abuse**

- Sign-up, sign-in, reset, resending of emails and token checks are all limited, per visitor and per email address. All addresses in one IPv6 network (/64) are one visitor. For the limits about one account, a /48 is, because one connection can have many /64 networks.
- The limits of one attempt are counted together. When one of them is reached, the attempt counts for none, so somebody who is refused cannot use up the limit of an account or an address.
- One visitor gets 10 tries in an hour for an account, and can never lock it for others. After 100 tries from everywhere, the password of that account does not work until the hour is over. Choosing a new password by email makes it work again at once.
- What remains: somebody with about ten networks or more can stop the password of an account for an hour, again and again. The same is true for emails to one address (3 for each visitor and 20 together in an hour), but those emails still arrive. And somebody on the same network, such as a colleague in the office, can stop the password of an account there for an hour. Elsewhere, and with a new password by email, the owner still gets in.
- An attempt counts before the password is checked. Signing in takes back that one attempt, so the people in an office do not use up the limit of their network. Earlier attempts go on counting. Otherwise, somebody with an account could sign in between guesses to start again.
- Limits are stored in the database, so they hold across restarts.
- Responses do not reveal whether an address is registered. Sign-in does the same hashing work for unknown addresses, so response time does not reveal it either.
- Email addresses are trimmed, lowercased and unique.
- The answer to a request for an email comes before the app looks whether there is an account. Only the job that sends the email knows.
- Text that users typed, such as the name of a team, loses the signs that can make a link before it goes into an email. Links start with `PUBLIC_URL`, never with an address from the request. What remains: such a text can still have a phone number or a sentence, for example in the name of a team in an invitation.

**One person, two methods**

- With `SIGN_IN=both`, an account of the provider and one with a password are never joined because their email addresses are the same. Otherwise, somebody who controls an address at one of them could take over the other. They stay two accounts: see [section 2](#what-the-user-chooses).
- One function decides who may have an address, and every way to get one uses it: a new account, an invitation, another address, and single sign-on. An address has at most one account with a password. An address of somebody who is blocked gives no new account at all. But choosing a new password looks only at the account with that password, because another account with the same address can be of somebody else.

### First administrator

Created on the server with `app admin create <email>`, which prints a link to set a password, or `app admin grant <email>`. The app must have started once, because that makes the tables. Signing up first never grants administrator rights. With single sign-on, the claim can grant them.

### Invitations

- A manager invites an email address for a role. The link holds a random 256-bit token, stored as a hash, usable once and valid for 7 days. It can be withdrawn.
- Only the invited address can accept: the signed-in user must have that address, verified.
- An invitation never grants more than the role of the person who sent it.
- With `SIGN_UP=invite`, the invitation is also the permission to make an account. Links from a time when everybody could sign up stop working.
- Invitations are limited per user and per team, for each address and in total. For one address there is also a higher limit for all teams together. Only an invitation that is really sent counts.
- The invitations of somebody who leaves the team, or who gets a role that could not send them, stop working.
- Without `SMTP_HOST`, which is possible with only single sign-on, there are no invitations.

### Teams

Everybody can make another team, except in an app with a shared team: see section 2. The page of a team shows the people in it, with their roles. Managers invite and remove people and change roles, up to their own role. Owners also rename the team, or delete it when it is not the shared team. Everybody can leave. A team always has an owner: the database refuses the change that takes the last one away, also when two owners leave at the same moment.

An app that changes to a shared team keeps the teams from before, and their owners can go on inviting strangers. The app has no page for this, because it happens once. The person who runs the app looks at these teams as the owner of the database, and deletes what must go, with all its data:

```sql
SELECT teams.id, teams.name, count(user_id) AS people
FROM teams LEFT JOIN team_members ON team_id = teams.id WHERE NOT is_shared GROUP BY teams.id;
DELETE FROM teams WHERE id = '...';
```

### User management

For administrators: find users, block and unblock them, end their sessions, and grant or remove administrator rights. Administrators see who is in which team, but not the data of the teams. They cannot sign in as somebody else, choose a password for them or change their address. Every change needs a recent sign-in, and is in the log with the IDs of both.

**Blocking** works at once. It ends the sessions, the links in emails and the invitations that this person sent. Jobs that wait for them do nothing. Whatever somebody does for themselves, such as signing in, accepting an invitation or choosing a password, first locks their record. So it is either finished before the block, and then ended by it, or it is refused. Somebody who is blocked cannot start again with the same address or the same account of single sign-on. Only somebody with the right password, or who reads the email to that address, hears that the account is blocked.

What remains: a request that already runs when the block comes can still finish. When everybody may sign up, a blocked person can come back with another address. With `SIGN_IN=both`, somebody can already have a second account: that one goes on working until it is blocked too, and a search for the address shows both. A team whose only owner is blocked has nobody who can manage it, and the page warns about that.

**The last administrator** cannot give up their own rights, block themselves or delete their account. Rights that come from single sign-on can be gone at the next sign-in. So they do not count when somebody goes who has the rights of the app itself. When somebody goes who only has rights from single sign-on, every other administrator counts. This is only about yourself. An administrator can always block somebody else or take their rights away, because the one who does it is still there. Otherwise, somebody who got these rights by mistake could never lose them. Two administrators who do this to each other at the same moment take turns, so one of them stays.

Taking rights away also ends the sessions of that person. It works for rights from single sign-on too, but only until the provider says it again at the next sign-in. So they must also change there, and the page says that. When the provider takes the last ones away, nobody is administrator. `app admin grant` on the server is always the way back, and `app admin revoke` and `app admin unblock` also work without an administrator.

### Account page

Name, email address, password, appearance, teams, sessions, and deleting the account.

#### Recent sign-in

Changing the address or the password, deleting the account, and everything that an administrator changes need a sign-in of at most 10 minutes ago in the same session. So an open session that somebody finds or steals is not enough. Otherwise the page asks for the password, or sends the user to the provider, which must ask again who is there (`prompt=login` and `max_age=0`).

A provider tells with `auth_time` when it last asked. When it leaves that out, only a sign-in for which the app asked counts. Known limit: a provider that leaves it out and also does not ask again cannot be noticed. The same is true when somebody takes `prompt=login` out of the address on the way to a provider that leaves out `auth_time`.

Only an account of single sign-on can start this. A session has one start at a time, and starts count for the same limit as signing in at the provider.

#### Address and password

- A new address works after opening a link that was sent to it, in the session of the account that asked for it. The link does nothing for anybody else, so nobody can give their address to the account of another person.
- The page never says that an address already has an account. Only the email to that address says so.
- Then the old address gets a message with what to do when it was not you. Open links and invitations for the old address stop working.
- A new password ends all other sessions and open links. The owner gets a message.
- An account of single sign-on has no password. Its name and address follow the provider.
- Somebody can choose a new password 5 times in an hour, and ask for another address as often. This counts before the slow work of a password, for which everybody who signs in has to wait.
- The check, the link and the job that sends it are one transaction, and that job looks again whether the person is blocked. So a block or a deletion in between leaves no link that works.

#### Deleting an account

- The records that somebody made for a team stay, without an author. The database checks that each table of a feature allows this.
- A team in which nobody else is goes too, with all its data. The page names these teams first. When somebody else leaves in the meantime, and with that another team would go, the user is asked again.
- Invitations for the address stop working, unless somebody else has the same one.
- The only owner of a team with other people first makes somebody else owner, or deletes the team.

### Other measures

- A strict Content Security Policy: only the app's own scripts, and no `unsafe-eval`. The Vite development server uses a looser policy, which the production build never contains.
- Client IP addresses come from `X-Forwarded-For` only when the request arrives from a configured proxy, and are read from right to left. Without this, all users would share one IP address and one rate limit. This also works for IPv6.
- Secrets come from environment variables or files, and are never logged. The app refuses to start with missing or example secrets.
- The app has no "skip login" setting, not even for development.
- The runtime image is distroless and runs as a non-root user.

Restricting an app to an internal network belongs in the firewall or the web server. An in-app IP check is left out because, behind a proxy, it sees only the proxy's address.

## 8. Building blocks

A feature uses these from core. Each has a short example at the top of its package.

### Files

- A feature adds a file to a record with one function and one component. Files belong to a team, as all other data.
- They are stored in a folder on the server. Backups include the folder. Storage such as S3 is not built: a backup and a restore would then need a second way of working, in all four ways to run the app, and few apps of this kind need it. Only `internal/core/files` knows where the files are, so an app that grows out of its server can change it there.
- The name on disk is random. The name that the user gave is only data, so it cannot point to another folder.
- There is a list of allowed types, checked by content and not only by name. HTML and SVG are not on it, because a browser can run them. A file can be 25 MB, and the server counts while it comes in. A team has space for 5 GB (`FILES_PER_TEAM_GB`). The server looks at the rights before the content comes in, and again when it is there.
- Deleted files do not count for that space, but stay on the disk for two days. So there is also a limit per day: 300 files and 1,000 MB for a person, and 3,000 MB for a team. One thing remains: with open sign-up, somebody can make many accounts (one network at most 30 in an hour), and fill a disk with all of them. So an app that everybody can join needs a check on free space from the hosting provider.
- The app itself serves each file after the access check for its record, as a download. Only PNG, JPEG, WebP and GIF are shown in the page.
- The content is saved before the record, and deleted after it. So when something fails halfway, there can be content without a record, and never a record without content. A scheduled job gives such content, and that of deleted records, another name, and deletes it two days later. Those days count from when the file was no longer used. So a backup from just before has the file, and somebody who restored the wrong backup can go back. When the database knows the file again, it gets its name back.

### Excel export

One function takes columns with a type and writes a real `.xlsx` file: numbers are numbers and dates are dates. Text is always text, so a value that starts with `=` never becomes a formula. The export uses the same filters as the table on the screen. Times are in the time zone of the app (`TIME_ZONE`), because Excel knows no time zones. A file has at most 10,000 rows, and the app makes at most two at the same moment: with 5,000 signs in each row, those two take about 550 MB together, and with usual texts about 80 MB. A third person hears to try again in a moment. There is no CSV export, because opening CSV in Excel is unsafe and depends on the language of the computer.

### History

A database trigger on each table of a feature records who changed what and when, with the old and new values, in the same transaction. A feature cannot forget it, because the catalog test in section 5 requires the trigger. Managers can see the history of the team, and each record can show its own. The app can read the history, and Postgres refuses every change of it by the app.

- **What is not in it:** tables of core, so no passwords, sessions or links. A column with data that must really be gone after somebody deletes it, such as medical data, is a hidden column: the history then only tells that it changed. When `file_id` is hidden, so is the name of the file.
- **People:** the history has the ID of the person, not the name. After somebody deletes their account, what they did stays, without who did it. A job works for the person who caused it, and that person is in the history. A job at a fixed time is "the app".
- **A team that is deleted** takes its history with it.
- Entries are deleted after one year. This is not a setting, because Postgres itself limits what the app can delete. A migration can change it.

### Screens

- **Table** with search, sorting and pages. These are also in the address, so a link and the back button work. On a phone, the columns of a row are below each other.
- **Form** with a message next to each field, and protection against sending twice. The browser checks the fields with the same limits as the contract, and the page shows what is wrong in the language of the app. What only the server knows is above the button.
- **Confirmation** before deleting, and a short message after an action. An error is never a short message: it stays on the page.
- **States** for loading, for nothing to show, and for an error, with a button to try again when that can help.
- **Phone** layout with a menu, and **dark mode**.

All of these work with a keyboard. Each page that a browser test visits is checked for accessibility problems with axe, in light and in dark, on a computer and on a phone. Such a check finds only part of the problems: it cannot tell whether a text is clear.

The windows over the page are the `<dialog>` of the browser, which already keeps the keyboard inside and closes with Escape. The short messages are from Radix. Libraries that add their own styles while they run, such as Sonner and the dialogs of Radix, would need a weaker Content Security Policy.

Dates, numbers and amounts are shown through core, and the linter refuses other ways. The language is that of `web/index.html`, and the time zone is `TIME_ZONE`. An app has one language. Another one means changing its texts, which coding agents do well.

### Jobs and email

Jobs are stored in the app's own database. A job is added in the same transaction as the change that caused it, so neither can exist without the other. Jobs run inside the app process. River has its own migrations, so `app migrate` runs both `goose` and River's migrator.

Emails are always sent through a job, over SMTP with TLS, with one layout. SMTP is required for sign-in by email and for invitations.

### Errors and alerts

- JSON logs with request IDs, and Prometheus metrics on a separate port that is not published.
- Errors in the browser are sent to the app and end up in the same log, limited in size and number, without what the user typed. The app sends only messages that browsers write themselves about a mistake in the code. Of other errors, it sends the kind and the place in the code. Everybody can send these errors, because pages without signing in also break, so there is a limit for each visitor and one for all.
- An alert goes to an email address or a web address when a job goes on failing (after 10 attempts, and after the last one), when many requests fail, or when a backup fails or is missing. The same alert is sent at most once an hour, and one about backups once a day.
- An app that is down cannot send an alert. `docs/production.md` explains how to watch `/readyz` from another place.

## 9. Production

### Ways to run

The same binary runs in four ways. Every app contains all of them, because the difference is a few files.

| Way | HTTPS | Service and backups |
|---|---|---|
| Docker | Caddy, included | Compose |
| Docker behind another web server | That web server | Compose |
| Linux without Docker | nginx example | systemd |
| Windows without Docker | IIS | Windows service and Task Scheduler |

### Docker

The Compose file runs:

1. **Migrate**: runs `app migrate` once. The app starts only if it succeeds.
2. **App**: refuses to start if the app's or River's migrations are behind.
3. **Caddy**: provides HTTPS. Its network also has IPv6. Otherwise Docker replaces the address of every visitor over IPv6 with its own, and all of them share one rate limit.
4. **Postgres**, with a role that owns the tables, one for the app and one for backups.
5. **Backup**: a separate container with the matching Postgres client and restic, on a schedule. Its role can only read, but reads every team. Otherwise, a backup would be empty or fail.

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

### Staging and production

For apps with Docker. Without servers in the settings of the repository, this does nothing.

1. A merge to the main branch passes all checks. GitHub builds one image and stores it, with a proof of the commit that it was made from. GitHub has not signed that proof, because it does so for private repositories only with its most expensive plan.
2. **Staging** gets that image, and GitHub looks whether the app answers there. Only then the image gets the name that production accepts.
3. **A person** starts the release to production, by choosing a version that worked on staging. Production gets the same image, not a new build. A server refuses what has not been on staging, unless its own settings say that it is the staging server. This is a workflow that somebody starts by hand, because GitHub offers approval in private repositories only with its most expensive plan.
4. On the server: a backup, the migrations, the new version, and a check. If one fails, the old version keeps running or comes back.

The image also has `compose.yaml`, `deploy/` and the scripts of its version, so the server needs only the settings and one script. GitHub signs in to the server with a key that can only run that script, `scripts/deploy.sh`. The password for the images comes along with each release, can only read, and the server does not keep it. The script first prepares everything in a folder next to the files in use, so a release that stops halfway changes nothing.

**Going back** is one command or one workflow. It starts the earlier image and leaves the database alone. That works because a migration must also suit the version before it: first add, and remove only in a later release. `make check` stops a migration that removes or renames something, unless it says why that is safe, in a line `-- risky:`. Each version leaves those lines in the database. So an older version, which does not have that migration, sees them and refuses to start, until somebody decides that it may: it cannot know whether it still needs what is gone. That decision counts for that version only. When a new version fails halfway, the old one comes back by itself, also after such a migration, because an app that is off is worse. The message then shows those lines and asks to try the app at once. This works in all four ways to run. Restoring data is a separate decision, because it loses what users did since the backup.

### Backups

- Daily, including the files, and before each release. Readable only by their owner. The last 14 days that have a backup stay (`BACKUP_DAYS`). Age does not count: otherwise the first backup after weeks without one removes all others.
- **In another place:** with a few settings, each backup is also stored in S3-compatible storage or on another server. [restic](https://restic.net) (version 0.20, BSD 2-Clause) encrypts it before it leaves the server. Only the owner has the key, and without it the backups are worthless. Without these settings, the log of the app says that the backups are on the same server only. A failed copy is a failed backup: it gives an alert, and stops a release. Each backup has the time when its database was made, and a server cleans up only those of its own database. So a new server with an empty database never removes the backups of the old one. That time is in the database itself, so after a restore the server knows its old backups again.
- The restore script works with both, also on an empty server. It keeps the replaced data in a second database until the next restore. CI makes a backup, restores it and checks the data and files.

### All ways

`/healthz` (process is running) and `/readyz` (database is reachable). Clean shutdown that finishes open requests and running jobs.

## 10. Checks and upkeep

### Commands

| Command | What it does |
|---|---|
| `make setup` | Turns the template into an app, once |
| `make dev` | Starts everything for local development |
| `make generate` | Regenerates all code |
| `make check` | Generated code, lint, types and tests with a real database. Target: under 60 seconds |
| `make check-full` | Adds browser tests, a test of the production setup, a test of releases on a server in a container, and scans for vulnerabilities, secrets and mistakes in workflows |
| `make build`, `make package` | One Go binary with the frontend inside, and downloads for servers without Docker |
| `make feature NAME=...`, `make remove-example` | Starts a feature, removes the example |
| `make protect` | Protects the main branch on GitHub |

`make dev` also starts a mail catcher and a small test OIDC provider with ready-made users. Agents and browser tests sign in the same way a real user does.

### What catches which mistake

| Mistake | Caught by |
|---|---|
| Data of another team | Postgres |
| Table without that protection, or without history | Test of the database catalog |
| Operation without an access rule | TypeSpec build |
| Access rule that does not work | Contract test, for every operation |
| Wrong address, field or type in the frontend | TypeScript, through the generated client |
| Wrong table or column in a query | `sqlc` |
| Missing handler or forgotten response field | Go compiler, `exhaustruct` |
| Invalid input reaching a handler | Request validation |
| Core that uses a feature, or a feature that uses another one's queries | Linter |
| Ignored error, unsafe TLS, path from user input | `golangci-lint` |
| `any`, direct `fetch`, inserted HTML, forgotten promise | `oxlint` |
| Unused code | `knip`, `unused`, `deadcode` |
| Migration that breaks the version before it | `make check` |
| Wrong calculation | Tests of `rules.go` and the browser test, if their examples are right |
| Work finished while the checks fail | A hook for Claude Code and Codex, and GitHub |

**Rules that read the text of code** are the last choice. Agents get around them without noticing, and they reject good code. Such a rule stays only when the database, a compiler or a standard linter cannot do the same, and it must be short. Each check that we wrote ourselves has a mistake in `template/mistakes.py`: CI makes the mistake and expects the check to notice it, in several parts at the same time. The file also contains correct code that the checks must accept.

`make check` tells the user when a change touches core, weakens a check, removes tests, adds a dependency or opens an operation to everyone. It does not fail, because such a change can be right. These checks stop mistakes and shortcuts, not sabotage.

### Size

`make check` fails when the app has more than 13,500 lines written by hand. That is what somebody has to read to understand it and change it. Generated code and the shadcn/ui components do not count.

Tests, their helpers and the folder `template/` are counted and shown, but have no limit. Otherwise a test for security would have to compete with the code that it protects. `.github/` of the template has no limit either, because `make setup` removes it: no app gets it.

This is how the limit came about. After everything that could go was gone, the app had 10,933 lines. Files, history, Excel and the screens of step 4 added 1,586, and step 5 needs about 400. The limit is for the template itself. So GitHub counts the template as it is, and not again in the job that first adds a sample feature of about 450 lines. After `make setup`, the limit is gone.

### Guidance for agents

`AGENTS.md` stays under about 100 lines: where things are, the steps for a feature, what core offers, the commands and the few rules that tools cannot enforce. If a rule can be a barrier or a check, it leaves the file.

### Taking over improvements

Each version of the template has release notes that say what changed in core and whether it matters for security. `docs/updating.md` has a text for a coding agent, which compares the version in `template.json` with the new one and takes over the changes of core. It is not automatic. The separation of core and features makes it possible.

## 11. Build plan

One or more pull requests per step. After each step, the template works and all checks pass.

| Step | Result | Done when |
|---|---|---|
| 1. Template | The app is in the top folder. `make setup`, the parts for only the template in `template/`, new README | A repository made from the template passes `make check-full` after `make setup` |
| 2. Structure | Core and features, teams, roles, separation in the database, `make feature` and the example in the new form. Rules that this replaces are gone | The leaks in `template/mistakes.py` are refused by Postgres. Every operation passes the contract test |
| 3. People | Email with password, invitations, user management, account page | Browser tests of each task, and a security review of sign-up, reset and invitations by somebody who did not build it |
| 4. Building blocks | Files, export, history, screens | The example uses each of them, with browser tests, also on a phone screen |
| 5. Going live | Staging and production, going back, alerts, browser errors, backups in another place, guides | CI releases to a test server, goes back, and restores a backup from another place |
| 6. Proof | Coding agents build the same apps with the template and with a common starter. The requests need teams, roles, files, and a change to an app with data. Hidden tests score the results | The results are recorded. **Without a clear benefit, we stop and reconsider** |
| 7. Version 1.0 | A release with notes | The owner decides |

## 12. Evidence and risks

### Tried in small prototypes

| Claim | Result |
|---|---|
| Row-level security refuses a query without a filter, with `OR true`, through a `LEFT JOIN`, a change of another team's record and an upsert over it | Confirmed with Postgres 18, 2026-12-31 |
| Without a team, a query returns nothing | Confirmed, same test |
| `sqlc` reads queries from one folder per feature | Confirmed with a pattern (`internal/features/*/*.sql`). The files need different names, because the generated code uses the same names |
| An operation without `@access` fails the build | Confirmed with TypeSpec 1.19.0 |
| Validation rejects empty, missing and out-of-range values, and applies defaults | Confirmed with `nethttp-middleware` 1.3.1 |
| Cross-site POST requests are blocked | Confirmed, returns 403 |
| With closed schemas, `extends` turns an inherited `id` into Go's `any`, and spread keeps `string` | Confirmed with `oapi-codegen` 2.9.0 |
| Go tools in `tools.mod` leave the app's `go.mod` unchanged | Confirmed with `sqlc` 1.32.0 |

**Workaround for unknown fields:** TypeSpec's `seal-object-schemas` option writes a form that `oapi-codegen` misreads, so unknown fields still pass. Rewriting it to `additionalProperties: false` during `make generate` fixes this.

**`exhaustruct`:** its option to check only some types does not work in version 4.0.0. `make check` filters its output instead.

### Tested on a real server on 2026-12-29

A server with 1 processor and 843 MB of memory (plus swap), with Authentik as the sign-in provider:

- Installing by following the README, a reboot, a restore and an update with a new table all worked. The updates made the app unreachable for 2 to 8 seconds.
- Sign-in, granting and removing admin rights through a group, revoking sessions, sign-out, and the message when the provider is down all worked.
- Building needs about 1.1 GB of memory, so a small server needs swap.
- A public certificate worked at the first try, over IPv6 (2026-12-30). Its renewal was not tested.

### Risks

| Risk | Response |
|---|---|
| The template gives no better apps than a common starter | Step 6 tests it, and we stop if so |
| Core grows until an agent cannot oversee it | Size limit, and guides instead of code |
| A mistake in core is in every app | Security review in step 3, release notes, `docs/updating.md` |
| Many tables and policies make queries slow | An index on `team_id` in each table, which the catalog test requires |
| `make feature` and the example drift apart | CI runs the full checks after `make feature` |
| `make check` grows past 60 seconds | CI reports its duration |
| Code generators break on updates | Pinned versions and weekly full tests |

## 13. Decisions

| Decision | Reason | By |
|---|---|---|
| GitHub template instead of `npm create stargo` | Usable today, nothing to maintain besides the app | Owner |
| Only Postgres | Row-level security, half the work | Owner |
| Teams from the start | Too hard to add later | Owner |
| Both sign-in methods, chosen in `make setup` | Companies need the first, public apps the second | Owner |
| Team in the address, not in the session | Links and tabs show the right team | Design |
| No way around the separation, also not for administrators | A bypass is what agents would use when something does not work | Design |
| History by database trigger | It cannot be forgotten | Design |
| Production starts by hand, not with GitHub's approval | Works in every kind of repository | Design |
| No `protection` workflow | GitHub blocks its trigger in public repositories by default since December 2026, so it did not run. `make check` shows the same list | Design |
| Another user's or team's record returns 404, not 403 | It does not reveal that the record exists | Earlier version |
| `make` and `npm` as standard tools | Everyone has them | Earlier version |
| Sessions, password length, backup retention | See sections 7 and 9 | Earlier version |
