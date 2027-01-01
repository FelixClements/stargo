# Working on the template

The top folder is a complete app. This folder has what is only for the template, and `make setup` removes it.

| Path | Contents |
|---|---|
| `DESIGN.md` | The approved design and the build plan |
| `setup.sh`, `template.mk` | `make setup` |
| `new-app/` | Files that a new app gets instead of those of the template: its README and workflows |
| `mistakes.py` | Makes mistakes on purpose, and expects `make check` to notice each of them |
| `test-setup.sh` | Makes an app with `make setup`, and runs `make check-full` in it |
| `size.sh` | Fails when the template becomes larger than an agent can oversee |

## Rules

- `AGENTS.md` in the top folder also applies here. It is the guide that every app gets, so what is only about the template belongs in this file.
- The app is called `myapp` everywhere. `make setup` replaces that word in every file and file name.
- `make setup` deletes each line that contains `template-only`. Use that for the few lines outside this folder that an app must not get.
- A new check or barrier needs a mistake in `mistakes.py`. GitHub runs that file in eight parts at the same time. The job `mistakes` waits for all of them.
- A change to `.github/workflows/check.yml` often belongs in `new-app/.github/workflows/` too.
- If the code and the design differ, change one of them in the same pull request.

## Before a pull request

```sh
make check-full
template/mistakes.py
template/test-setup.sh   # needs the ports of the database, sign-in and mail: see `make stop`
```

All copies of the template on one computer share the same development services. `make stop` also stops them for the other copies.

GitHub also installs the downloads on a Linux and a Windows server. It does that with an app that `make setup` made, because such a name with a `-` is the harder case.
