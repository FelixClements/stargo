# myapp

Made with [Stargo](https://github.com/FelixClements/stargo). `AGENTS.md` explains how the code is organised, for people as well as coding agents.

## Develop

You need Go 1.27 or newer, Node 24 or newer, Docker with Compose, and `make`, on Linux, macOS or WSL2.

```sh
make dev              # run the app at http://localhost:5173
make feature NAME=invoices
make check            # after every change (needs Docker or TEST_DATABASE_URL)
make check-full       # before a release
make package          # downloads for servers without Docker
make remove-example   # when you no longer need the items example
make protect          # on GitHub, changes need a pull request that passes the checks
```

Claude Code and Codex also run `make check` when they want to finish. This works only after you trust the project folder, and in Codex after you approve the hook with `/hooks`.

The first time, `make dev` prints a link with which you make the account of the administrator. Emails that the app sends go nowhere: read them at http://localhost:8025.

When you chose single sign-on, sign in as `admin@example.com` or `user@example.com`, password `password`. These users exist only in the test sign-in service.

## Put it in production

[docs/production.md](docs/production.md) explains how to install the app with Docker, or on a Linux or Windows server without Docker, how to update it and restore a backup, and how GitHub can put each change on a staging server and then, when you say so, in production.

## Licence

The code from Stargo has the [MIT licence](docs/stargo-license.txt), which asks you to keep that file. You decide about the licence of your own code.
