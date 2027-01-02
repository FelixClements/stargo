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

1. Copy `.env.example` to `.env` on the server and fill it in. Put a value with `$` or `#` in it between single quotes, such as `'pa$word#1'`, because Docker changes it otherwise. Run `chmod 600 .env`.
2. Start it: `docker compose up -d --build --wait`
3. Open the address in a browser. The command in step 2 also succeeds when nobody can reach the server. If the page does not open, `docker compose logs caddy` shows why there is no certificate. `Timeout during connect` means that a firewall blocks port 80 or 443.

Update the app with the same command. Migrations run first, and the app starts only when they succeed. Make a backup before an update: `docker compose run --rm backup once`. GitHub can also do updates for you: see [Staging and production](#staging-and-production).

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

To update, unpack the new version and run `sudo ./server.sh install` there. It makes a backup first. If the new version cannot update the database, the old one keeps running. If it does not start, the old one comes back. Keep the folder of the version before, for [going back](#going-back).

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

To update, unpack the new version and run the command of step 3 there. It makes a backup first. If the new version cannot update the database, the old one keeps running. If it does not start, the old one comes back. Keep the folder of the version before, for [going back](#going-back).

## Staging and production

This is for apps with Docker. GitHub puts every change on the main branch on a first server, **staging**, where you can try it. You decide when that same version goes to the second server, **production**. Without the settings below, nothing of this happens.

**On each server**, as a user that may use Docker:

1. Make an empty folder, such as `/opt/myapp`. Put `.env` in it, as described under [Docker](#docker), with `IMAGE=ghcr.io/<your name on GitHub>/<your repository>` in small letters. Everything else that the server needs comes with each version. **Only on staging, also add `STAGING=yes`.** Without that line, a server accepts only versions that worked on staging.
2. Copy `scripts/deploy.sh` from the repository to `/opt/myapp/scripts/deploy.sh`, and run `chmod 755` on it.
3. Make a key on your own computer, one for each server: `ssh-keygen -t ed25519 -N '' -f staging`. Add one line to `~/.ssh/authorized_keys` on the server, with the content of `staging.pub` at the end. This key can only start the script, and nothing else:

   ```
   restrict,command="/opt/myapp/scripts/deploy.sh" ssh-ed25519 AAAA...
   ```

**On GitHub**, under Settings, Secrets and variables, Actions. For production, the same names begin with `PRODUCTION_`:

| Name | Kind | Value |
|---|---|---|
| `STAGING_SERVER` | Variable | User and address, such as `deploy@staging.example.com` |
| `STAGING_SERVER_KEY` | Variable | The first two words of `/etc/ssh/ssh_host_ed25519_key.pub` on the server, so that GitHub knows that it is the right one |
| `STAGING_URL` | Variable | `https://staging.example.com` |
| `STAGING_KEY` | Secret | The content of the file `staging` of step 3. Then delete that file |

Then it works like this:

1. A change on the main branch passes all checks. GitHub makes the version, such as `57-1a2b3c4`, puts it on staging and looks whether the app answers. The page of that run shows the version.
2. To release it: Actions, **production**, Run workflow, and type the version. Only a version that worked on staging is there. Production gets exactly the same files, and not a new build.
3. On the server, the script makes a backup, prepares everything that the version needs, runs the migrations and starts it. When one of the first three fails, the old version keeps running with its own files. When the new version does not start, the old one comes back. People cannot use the app for a few seconds. A release goes on when the connection with GitHub breaks.

**When the message says "Try the app now", do that at once.** The new version changed the database before it failed, and the old one may not work with that. An app that works partly is better than one that is off, so the script brings the old one back anyway. It shows the `-- risky:` lines: see [Going back](#going-back).

When something goes wrong, `failed-release.log` on the server says what. GitHub does not show it, because it can have data of people. When the script says that there is no backup, and the other place for backups cannot be reached for a while, empty `RESTIC_REPOSITORY` in `.env` to release anyway.

Keep in mind:

- Everybody who may change the repository can also use these keys, so choose those people with care.
- During a release, the server gets a password from GitHub with which it can only read versions. So somebody who breaks into staging cannot change what production gets.
- The servers must have the usual Intel or AMD processor (amd64), and port 22 open for GitHub.
- Change `compose.yaml` and the files in `deploy/` in the repository, not on the server. Each version brings its own.
- Staging needs its own `.env`, with its own passwords and its own place for backups. Never put data of production there.

## Going back

When a new version has a mistake, go back to the one before. The data stays as it is, so nothing that people did gets lost.

| Way | How |
|---|---|
| With releases from GitHub | Actions, production, Run workflow, and type the earlier version. On the server: `scripts/deploy.sh back` |
| Docker, built on the server | Get the earlier files with Git, and start: `docker compose up -d --build --wait` |
| Linux and Windows | Run `install` in the folder of the earlier version |

This also works after a migration. A new version adds things to the database, and the version before does not notice them. What the earlier version does not know yet stays there, and background work that only the new version knows is tried again for about three weeks.

**Sometimes it cannot work.** A migration that removes or renames something has a line `-- risky:`, which says why that is safe. An earlier version may still need what is gone. So it refuses to start, and shows those lines. Then you have three choices:

1. **Go back anyway,** when the lines make clear that the earlier version did not use it any more. Most of the time that is so for the version just before. Turn on "Go back" in the workflow, or add `anyway` to the command: `scripts/deploy.sh back anyway`, `install anyway`, or `docker compose run --rm migrate migrate anyway` and then start. Try the app right after it. This counts for that version only: an even older one refuses again.
2. **Repair the mistake** in a new version.
3. **Restore the backup** of just before the release, together with the earlier version. This loses everything that people did since then, so it is the last choice.

## Database users

All four ways create three users in Postgres. You need this section only when you make the database yourself.

| User | For | Needs |
|---|---|---|
| Owner (`MIGRATE_DATABASE_URL`) | Migrations and restoring | Owns the database and its tables |
| App (`DATABASE_URL`) | The running app | Nothing else than `LOGIN`. The migrations give it access. The app refuses to start when this user is a superuser, owns the tables or has `BYPASSRLS`, because Postgres would then no longer keep the teams apart |
| Backup | Backups | `pg_read_all_data` and `BYPASSRLS`, because a backup must have the data of every team. It cannot change anything |

## Backups

A backup is made daily and before each release, of the data and of the files that people added. The files do not change, so the folder `files` in the folder with the backups has one copy of each, for all backups together. Docker also makes one at every start, and the other two ways at every update. The backups of the last 14 days with a backup stay, and older ones are deleted (`BACKUP_DAYS`). Days without a backup do not count. So when backups fail for weeks, the old ones stay.

When the clock of the server was wrong, there can be a backup with a time that has not come yet. The app sends an alert that names it, and no old backups are removed. Set the clock right, and then delete that file. Until then, releases from GitHub stop too.

**These files are on the same server as the app. Also set up [another place](#backups-in-another-place)**, or you lose them together with the server. They contain all data, so keep them private.

| Way | Folder | Restore |
|---|---|---|
| Docker | `./backups` | `sudo scripts/restore.sh backups/<file>` |
| Linux | `/opt/myapp/backups` | `sudo /opt/myapp/server.sh restore <file>` |
| Windows | `C:\Program Files\myapp\backups` | `powershell -ExecutionPolicy Bypass -File "C:\Program Files\myapp\server.ps1" restore <file>` |

A restore takes the files from the folder `files` next to the backup. Keep the two together.

Restoring replaces all data. The replaced data stays in a second database, whose name ends with `before_restore`, until the next restore. Files that only the replaced data knows stay on the server for two days, so go back within that time. A restore also brings back sign-in sessions from the time of the backup.

## Backups in another place

With these settings, each backup is also stored somewhere else, with the files that people added. The program [restic](https://restic.net) does this. It encrypts everything on your server, so the company that keeps the backups cannot read them. Without these settings, the log of the app says that the backups are only on this server.

1. Choose a place. Use one at another company, or at least in another building.
   - Storage that works like S3. Most hosting companies have it. Turn on versions of files there, so that somebody who breaks into your server cannot really delete the backups.
   - Another server of yours, with [rest-server](https://github.com/restic/rest-server).
2. Fill in the settings. With Docker they are in `.env`; then start the app again. Without Docker they are in `/opt/myapp/backup.env` or `C:\Program Files\myapp\backup.env`, and you first install restic: `sudo apt install restic`, or [`restic.exe`](https://github.com/restic/restic/releases) in `C:\Windows\System32`.
3. Make a backup now, with `docker compose run --rm backup once`, `sudo /opt/myapp/server.sh backup` or `server.ps1 backup`. It says `backup copied to the other place`. On Windows, it can take half an hour before it says that the other place cannot be reached.
4. **Keep the settings in your password manager too, above all `RESTIC_PASSWORD`.**

> **Without `RESTIC_PASSWORD`, nobody can open the backups:** not you, not the company that keeps them, and not the makers of restic. When it is only on the server and the server is gone, all data is gone. Who has the password and the keys of the storage can read all data, so keep them as safe as the data.

Without Docker, everything after `=` in `backup.env` counts, so put no quotes around it. With Docker, use single quotes as described [above](#docker).

The app sends an alert when a copy fails. When the server goes off while it cleans up in the other place, the next backup can fail too, for at most half an hour. Each server needs its own place or folder.

Old backups are deleted there in the same way as on the server, but a server deletes only backups of its own database. **So a new server never deletes those of the old one.** When you restore one of them, the database is the old one again, and deleting goes on as before. Backups of a database that you never use again stay until you delete them yourself. They have data of people, so do not forget them: `docker compose run --rm --entrypoint restic backup forget --prune --unsafe-allow-remove-all --tag "database of <time in the list>"`.

To restore, also on a new, empty server:

1. Install the app as the first time. The passwords of the database can be new, but the settings of the other place must be the old ones.
2. Show the backups: `sudo scripts/restore.sh other-place`, `sudo /opt/myapp/server.sh other-place` or `server.ps1 other-place`. **Do not take the newest one without looking:** the new server stores its own, empty backups there too. The list shows the time and the size, and under "Tags" when the database was made. There is no hurry, because the backups of the old server stay.
3. Use the same command with the ID of the backup at the end.

Try this once, before you need it.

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
- A failed backup, also without alerts: `docker compose ps` shows the backup as unhealthy when the last one failed, also only in the other place, or is older than 26 hours. On Linux, `systemctl status myapp-backup` shows it. On Windows, look at the last result of the task `myapp backup` in Task Scheduler.
