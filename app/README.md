# myapp

Made with Stargo. `AGENTS.md` explains how the code is organised, for people as well as coding agents.

## Develop

You need Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`, on Linux, macOS or WSL2.

```sh
make dev              # run the app at http://localhost:5173
make feature NAME=invoices
make check            # after every change
make check-full       # before a release
make remove-example   # when you no longer need the items example
```

Sign in as `admin@example.com` or `user@example.com`, password `password`. These users exist only in the test sign-in service.

## Put it in production

You need a server with Docker, a DNS name that points to it, and ports 80 and 443 open, also in the firewall of your hosting provider. Building the app needs about 1.5 GB of memory. On a smaller server, add swap first; running the app needs far less.

1. Register the app at your sign-in provider (OpenID Connect), with the redirect address `https://<your domain>/auth/callback`.
2. Copy `.env.example` to `.env` on the server and fill it in. Run `chmod 600 .env`.
3. Start it: `docker compose up -d --build --wait`
4. Open the address in a browser. The command in step 3 also succeeds when nobody can reach the server. If the page does not open, `docker compose logs caddy` shows why there is no certificate. `Timeout during connect` means that a firewall blocks port 80 or 443.

Update the app with the same command. Migrations run first, and the app starts only when they succeed. Make a backup before an update: `docker compose restart backup`.

If other networks on the server already use `172.30.77.0/24`, change it in both places in `compose.yaml`.

### Behind a proxy that you already have

If another web server on this machine already uses ports 80 and 443, leave out Caddy. Create `compose.override.yaml`:

```yaml
services:
  caddy:
    profiles: [unused]
  app:
    ports: ["127.0.0.1:8080:8080"]
```

Let your web server send the domain to `127.0.0.1:8080`. It must replace the `X-Forwarded-For` header with the address of the visitor, or add that address at the end. Otherwise all visitors share one rate limit.

### Backups

A backup is made at every start and then daily, in `./backups`. Backups older than 14 days are deleted.

**These files are on the same server as the app. Copy them to another place regularly**, or you lose them together with the server. They contain all data, so keep them private.

```sh
sudo scripts/restore.sh backups/2026-01-31T020000Z.dump
```

This replaces all data. The replaced data stays in the database `before_restore` until the next restore. A restore also brings back sign-in sessions from the time of the backup.

### Administrators and access

- Users with the value `OIDC_ADMIN_VALUE` in the claim `OIDC_ADMIN_CLAIM` are administrators. This is updated at every sign-in.
- Someone who is disabled at the sign-in provider keeps access until the session ends, after at most 12 hours (`SESSION_LIFETIME`). To end it now: `docker compose exec app /app admin revoke-sessions someone@example.com`
- To allow only an internal network, see the example in `deploy/Caddyfile`.

### Watching the app

- Logs are JSON: `docker compose logs app`. Each request has an ID, which users also see in error messages.
- `/healthz` answers when the process runs, `/readyz` when the database can be reached too.
- Prometheus metrics are at `app:9090/metrics`, only inside the Docker network `web`. Never publish this port.
- `docker compose ps` shows the backup as unhealthy when the newest one is older than 26 hours.
