# Production

You need a server and a DNS name that points to it. How people sign in is the setting `SIGN_IN`:

- `email`: you need a mail server that sends the emails of the app (`SMTP_HOST` and the settings below it). Your email provider or hosting company can tell you these.
- `sso`: register the app at your sign-in provider (OpenID Connect), with the redirect address `https://<your domain>/auth/callback`. A mail server is needed only for invitations.
- `both`: you need both.

Then choose one way to install the app. After that, make [the first administrator](#the-first-administrator).

| Way | Choose it when |
|---|---|
| [Docker](#docker) | You have no web server yet. HTTPS is included |
| [Docker behind your own web server](#docker-behind-your-own-web-server) | Something else already uses ports 80 and 443 |
| [Linux without Docker](#linux-without-docker) | You want the smallest installation |
| [Windows without Docker](#windows-without-docker) | You have a Windows server with IIS |

## Docker

You need Docker 27 or newer, with Compose. Ports 80 and 443 must be open, also in the firewall of your hosting provider. Building the app needs about 1.5 GB of memory. On a smaller server, add swap first; running the app needs far less: about 100 MB, and up to 600 MB more while people make Excel files of long lists.

1. Copy `.env.example` to `.env` on the server and fill it in. Run `chmod 600 .env`.
2. Start it: `docker compose up -d --build --wait`
3. Open the address in a browser. The command in step 2 also succeeds when nobody can reach the server. If the page does not open, `docker compose logs caddy` shows why there is no certificate. `Timeout during connect` means that a firewall blocks port 80 or 443.

Update the app with the same command. Migrations run first, and the app starts only when they succeed. Make a backup before an update: `docker compose restart backup`.

If other networks on the server already use `172.30.77.0/24` or `fd6e:2f31:9a4c:77::/64`, change it in both places in `compose.yaml`.

## Docker behind your own web server

Follow the steps above, and turn on `COMPOSE_FILE` in `.env`. This leaves out Caddy and opens the app at `127.0.0.1:8080`, only for programs on the same server.

Let your web server send the domain to that address over plain HTTP. It must replace the `X-Forwarded-For` header with the address of the visitor, or add that address at the end. Otherwise all visitors share one rate limit. `deploy/linux/nginx.conf` is an example for nginx.

## Linux without Docker

This runs the app as a systemd service with the Postgres of the server. It is tested on Ubuntu.

1. Get `myapp-linux-amd64.tar.gz` (or `arm64`) from the releases page of your repository, or make it with `make package`. Unpack it on the server: `tar -xzf myapp-linux-amd64.tar.gz`
2. Install Postgres and a web server: `sudo apt install postgresql nginx`
3. Run `sudo ./server.sh install` in the unpacked folder. It creates the database.
4. Fill in `/opt/myapp/app.env`. Run the same command again to start the app.
5. Follow the comment at the top of `nginx.conf` for the web server and HTTPS.

To update, unpack the new version and run `sudo ./server.sh install` there. It makes a backup first. If the new version cannot update the database, the old one keeps running.

## Windows without Docker

This runs the app as a Windows service, with IIS in front of it. It is tested on Windows Server 2025. Run every command in PowerShell as administrator.

1. Get `myapp-windows-amd64.tar.gz` from the releases page of your repository, or make it with `make package`. Unpack it on the server: `tar -xzf myapp-windows-amd64.tar.gz`
2. Install [Postgres](https://www.postgresql.org/download/windows/) and remember the password that you choose.
3. Run `powershell -ExecutionPolicy Bypass -File .\server.ps1 install` in the unpacked folder. It asks for that password once and creates the database.
4. Fill in `C:\Program Files\myapp\app.env`. Run the same command again to start the app.
5. Install IIS (`Install-WindowsFeature Web-Server -IncludeManagementTools`), [URL Rewrite](https://www.iis.net/downloads/microsoft/url-rewrite) and [Application Request Routing](https://www.iis.net/downloads/microsoft/application-request-routing).
6. Run `powershell -ExecutionPolicy Bypass -File .\server.ps1 iis app.example.com` with your own domain.
7. Add an `https` binding with a certificate to the site `myapp` in IIS Manager. [win-acme](https://www.win-acme.com) can get a free certificate and add the binding.

Step 6 changes two proxy settings for the whole of IIS: it turns on the proxy, and turns off "Reverse rewrite host in response headers". If this IIS already passes other sites to other programs, check those sites afterwards.

To update, unpack the new version and run the command of step 3 there. It makes a backup first.

## Database users

All four ways create three users in Postgres. You need this section only when you make the database yourself.

| User | For | Needs |
|---|---|---|
| Owner (`MIGRATE_DATABASE_URL`) | Migrations and restoring | Owns the database and its tables |
| App (`DATABASE_URL`) | The running app | Nothing else than `LOGIN`. The migrations give it access. The app refuses to start when this user is a superuser, owns the tables or has `BYPASSRLS`, because Postgres would then no longer keep the teams apart |
| Backup | Backups | `pg_read_all_data` and `BYPASSRLS`, because a backup must have the data of every team. It cannot change anything |

## Backups

A backup is made daily, of the data and of the files that people added. The files do not change, so the folder `files` in the folder with the backups has one copy of each, for all backups together. Docker also makes one at every start, and the other two ways at every update. Backups older than 14 days are deleted (`BACKUP_DAYS`).

**These files are on the same server as the app. Copy the whole folder to another place regularly**, or you lose them together with the server. They contain all data, so keep them private.

| Way | Folder | Restore |
|---|---|---|
| Docker | `./backups` | `sudo scripts/restore.sh backups/<file>` |
| Linux | `/opt/myapp/backups` | `sudo /opt/myapp/server.sh restore <file>` |
| Windows | `C:\Program Files\myapp\backups` | `powershell -ExecutionPolicy Bypass -File "C:\Program Files\myapp\server.ps1" restore <file>` |

A restore takes the files from the folder `files` next to the backup. Keep the two together.

Restoring replaces all data. The replaced data stays in a second database, whose name ends with `before_restore`, until the next restore. Files that only the replaced data knows stay on the server for two days, so go back within that time. A restore also brings back sign-in sessions from the time of the backup.

## The first administrator

Somebody has to be first, because with `SIGN_UP=invite` people need an invitation. On the server, run this with your own address:

| Way | Command |
|---|---|
| Docker | `docker compose exec app /app admin create you@example.com` |
| Linux | `sudo /opt/myapp/app admin create you@example.com` |
| Windows | `& "C:\Program Files\myapp\app.exe" admin create you@example.com` |

It prints a link. Open it within 24 hours to choose a name and a password. Then invite the others on the page of your team.

With `SIGN_IN=sso`, sign in first. Then run `admin grant you@example.com` in the same way, or use `OIDC_ADMIN_VALUE`: see below. `admin grant` also makes somebody else an administrator later.

## Administrators and access

- `SIGN_UP` decides who may make an account with an email address: with `invite` only people with an invitation, and with `open` everybody. With `SIGN_IN=sso`, your provider decides who comes in.
- An account has one way to sign in. With `SIGN_IN=both`, somebody who uses both has two accounts: to block that person, search for the address and block both. To move from passwords to single sign-on, use `both` for a while. Invite everybody again, let them accept with single sign-on, and give the new accounts the roles of the old ones, first of all the owners and an administrator. Then use `sso`. What people made stays in the team, with the old account as its author.
- `NEW_USERS` decides where a new user starts: with `own-team` in a team of their own, and with `shared-team` in one team for everybody. The first person who gets an account then owns that team. A change of this setting is only for people who are new after it. Somebody who makes an account with an invitation is only in the team of the invitation. With `shared-team`, only administrators can make more teams. `SIGN_UP=open` and `NEW_USERS=shared-team` do not go together when people sign in by email: the app then refuses to start, because every stranger would see the data of that team.
- With single sign-on, users with the value `OIDC_ADMIN_VALUE` in the claim `OIDC_ADMIN_CLAIM` are administrators of the app. This is updated at every sign-in. To take these rights away at once, use the page Users or `admin revoke`, and also change it at your provider: otherwise they come back at the next sign-in. An administrator has no access to the data of teams.
- Administrators have a page **Users**: find somebody, block them, sign them out everywhere, or make them administrator. A block works at once.
- When nobody is administrator any more, or the only one is blocked, use the commands on the server: `admin grant`, `admin revoke` and `admin unblock`, each with an email address or the ID of a user. Put `docker compose exec app /app`, `sudo /opt/myapp/app` or `& "C:\Program Files\myapp\app.exe"` before the command.
- People stay signed in for 30 days with a password and for 12 hours with single sign-on, and a session that nobody uses for 7 days ends. Somebody who is disabled at the sign-in provider keeps access until then. To end it now, block them on the page Users.
- `admin grant` accepts an email address only when it is certain that the address belongs to that user. Otherwise it shows the ID of the user, to use instead.
- Somebody who tries too many passwords or asks for too many emails has to wait. The app counts this for each visitor, so your web server must pass on the address of the visitor.
- To allow only an internal network, see the example in `deploy/Caddyfile`, or use the settings of your own web server.

## Watching the app

**Fill in `ALERT_EMAIL` or `ALERT_URL`**, so that somebody hears when something is wrong. `ALERT_URL` is the address of a webhook of Slack, Mattermost, Google Chat or another service that accepts `{"text": "..."}`. Then see whether an alert arrives:

| Way | Command |
|---|---|
| Docker | `docker compose exec app /app alert` |
| Linux | `sudo /opt/myapp/app alert` |
| Windows | `& "C:\Program Files\myapp\app.exe" alert` |

The app sends an alert when:

- a job has failed 10 times, which takes about four hours, and when it fails for the last time, after about three weeks;
- 10 requests fail within 5 minutes because of the app itself;
- a backup fails, or there is no new one for 26 hours.

The same alert comes at most once an hour, and one about backups once a day.

**An app that is down cannot send an alert.** Let a service on another server open `https://<your domain>/readyz` every few minutes, such as [Uptime Kuma](https://github.com/louislam/uptime-kuma) or the monitoring of your hosting provider. Let that also watch the free space on the disk: the app stops when the disk is full.

- Logs are JSON: `docker compose logs app`, `journalctl -u myapp` or `C:\Program Files\myapp\logs\app.log`. Each request has an ID, which users also see in error messages. A mistake in a page is there too, as `browser error`, with the page and the place in the code. What somebody typed is not in it.
- `/healthz` answers when the process runs, `/readyz` when the database can be reached too.
- Prometheus metrics are at `app:9090/metrics`, only inside the Docker network `web`. Without Docker, turn them on with `METRICS_ADDR=127.0.0.1:9090`. Never publish this port.
- A failed backup, also without alerts: `docker compose ps` shows the backup as unhealthy when the newest one is older than 26 hours. On Linux, `systemctl status myapp-backup` shows it. On Windows, look at the last result of the task `myapp backup` in Task Scheduler.
