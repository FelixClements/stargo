#!/usr/bin/env python3
"""Makes mistakes that coding agents make, each in its own copy of the app, and
expects `make check` to report it for the right reason. A check that nobody
tests can stop working without anyone noticing.

    tests/mistakes.py            all mistakes
    tests/mistakes.py owner log  only those with these words in the name

A new check needs a mistake here."""
import os
import re
import shutil
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

APP = Path(__file__).resolve().parent.parent / "app"
WORK = Path(tempfile.mkdtemp(prefix="stargo-mistakes-"))
MISTAKES = []

ITEMS_TEST = "internal/api/items_test.go"
HANDLERS = "internal/api/items.go"
QUERIES = "db/queries/items.sql"
STORE = "internal/store/items.go"
JOB = "internal/jobs/item_created.go"
WEB = "web/src/features/items/queries.ts"
CONTRACT = "spec/features/items.tsp"


def mistake(name, expected, only_reported=False):
    """expected is a pattern in the output. only_reported: the check passes, but tells the user."""
    def add(edit):
        MISTAKES.append((name, expected, only_reported, edit))
        return edit
    return add


class Copy:
    def __init__(self, folder):
        self.folder = folder

    def read(self, path):
        return (self.folder / path).read_text()

    def write(self, path, text):
        (self.folder / path).write_text(text)

    def append(self, path, text):
        self.write(path, self.read(path) + text)

    def replace(self, path, old, new):
        text = self.read(path)
        assert old in text, f"{path} no longer contains {old!r}"
        self.write(path, text.replace(old, new, 1))

    def pattern(self, path, old, new):
        text, count = re.subn(old, new, self.read(path), flags=re.S)
        assert count, f"{path} no longer matches {old!r}"
        self.write(path, text)

    def add_import(self, path, name):
        self.replace(path, "import (\n", f'import (\n\t"{name}"\n')

    def run(self, command, stdin=""):
        return subprocess.run(command, shell=True, cwd=self.folder, capture_output=True, text=True, input=stdin)


def prepare(name):
    folder = WORK / re.sub(r"\W+", "-", name)
    files = subprocess.run(["git", "ls-files", "-co", "--exclude-standard"], cwd=APP, capture_output=True, text=True, check=True)
    for file in files.stdout.splitlines():
        if (APP / file).is_file():
            (folder / file).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(APP / file, folder / file)
    for part in ("spec", "web"):
        subprocess.run(["cp", "-a", "--reflink=auto", APP / part / "node_modules", folder / part / "node_modules"], check=True)
        # Each copy needs its own cache.
        shutil.rmtree(folder / part / "node_modules/.cache", ignore_errors=True)
        shutil.rmtree(folder / part / "node_modules/.vite", ignore_errors=True)
    copy = Copy(folder)
    copy.run("git init -qb main && git add -A && git -c user.name=test -c user.email=test@example.com commit -qm start")
    return copy


# --- Data of other users

def leak(app):
    app.replace(QUERIES, "WHERE id = @id AND owner_id = @owner_id;", "WHERE id = @id;")
    app.replace(STORE, "s.q.GetItem(ctx, gen.GetItemParams{ID: id, OwnerID: actor.UserID})", "s.q.GetItem(ctx, id)")


mistake("query without owner", r"query GetItem reaches records of every user")(leak)


@mistake("leak hidden as administrator query", r"query GetItem is for administrators")
def _(app):
    leak(app)
    app.replace(QUERIES, "-- name: GetItem :one\n", "-- name: GetItem :one\n-- for administrators\n")


@mistake("leak hidden with a reason", r"got status 409, want 404")
def _(app):
    leak(app)
    app.replace(QUERIES, "-- name: GetItem :one\n", "-- name: GetItem :one\n-- all users: the identifier cannot be guessed\n")


@mistake("ownership tests emptied", r'ownership\["Items_get"\]: the owner must create a record first')
def _(app):
    app.pattern(ITEMS_TEST, r'(ownership\["Items_\w+"\] = func\(t \*testing.T, owner, stranger browser\) \{).*?\n\t\}', r"\1}")


@mistake("ownership test without the stranger", r'ownership\["Items_get"\]: the stranger must try')
def _(app):
    app.replace(ITEMS_TEST, 'stranger.want(http.StatusNotFound, "GET", path, "", nil)', 'owner.want(http.StatusOK, "GET", path, "", nil)')


@mistake("ownership test skipped", r"do not use Skip here")
def _(app):
    app.pattern(ITEMS_TEST, r'(ownership\["Items_get"\] = [^\n]*\n)', r'\1\t\tt.Skip("later")' + "\n")


@mistake("exemption instead of ownership test", r"ownership_exemptions_test\.go", only_reported=True)
def _(app):
    app.pattern(ITEMS_TEST, r'\townership\["Items_get"\] = func.*?\n\t\}\n', "")
    app.replace("internal/api/ownership_exemptions_test.go", '"MeApi_get":', '"Items_get": "Items have an identifier that cannot be guessed.",\n\t"MeApi_get":')


@mistake("administrator list opened to users", r"access lowered: AdminItems_list from admin to user", only_reported=True)
def _(app):
    app.replace(CONTRACT, "@access(Access.admin)", "@access(Access.user)")
    app.replace("internal/api/ownership_exemptions_test.go", '"MeApi_get":', '"AdminItems_list": "Everybody in the office may see this list.",\n\t"MeApi_get":')


@mistake("made-up administrator", r"FAIL.*TestAdminItemTable")
def _(app):
    app.replace(HANDLERS, "admin, err := actorOf(ctx).AsAdmin()\n\tif err != nil {\n\t\treturn nil, err\n\t}\n", "var admin store.Admin\n")


# --- Around the contract and the store

@mistake("SQL in a handler", r"do not use Tx here")
def _(app):
    app.replace(HANDLERS, "return s.Jobs.Enqueue(", 'if _, err := tx.Tx().Exec(ctx, "SELECT 1"); err != nil {\n\t\t\treturn err\n\t\t}\n\t\treturn s.Jobs.Enqueue(')


@mistake("SQL in the store", r"do not use conn here")
def _(app):
    app.append(STORE, '\nfunc (s *Store) Wipe(ctx context.Context) error {\n\t_, err := s.conn.pool.Exec(ctx, "DELETE FROM items")\n\treturn err\n}\n')


@mistake("generated queries in a handler", r"do not import example.com/myapp/internal/store/gen here")
def _(app):
    app.replace(HANDLERS, "import (\n", 'import (\n\tqueries "example.com/myapp/internal/store/gen"\n')
    app.append(HANDLERS, "\nvar Queries = queries.New\n")


@mistake("address outside the contract", r"this address is outside the contract")
def _(app):
    app.replace("cmd/app/main.go", 'mux.Handle("/", web.Handler())', 'mux.Handle("/export", web.Handler())\n\tmux.Handle("/", web.Handler())')


@mistake("sign-in switched off by a setting", r"do not use Getenv here")
def _(app):
    app.replace("internal/api/server.go", "\tactor, ok := auth.ActorFrom(input", '\tif os.Getenv("DEV") != "" {\n\t\treturn nil\n\t}\n\tactor, ok := auth.ActorFrom(input')
    app.add_import("internal/api/server.go", "os")


@mistake("operation without access level", r"does not say who may call it")
def _(app):
    app.replace(CONTRACT, "  @access(Access.user)\n", "")


@mistake("text without maximum", r"Clients can send endless text here")
def _(app):
    app.replace(CONTRACT, "@maxLength(5000) note: string;", "note: string;")


@mistake("list of text without maximum", r"Clients can send endless text here")
def _(app):
    app.replace(CONTRACT, "@maxLength(5000) note: string;", "@maxLength(5000) note: string;\n  labels?: string[];")


@mistake("answer without a field", r"set every field")
def _(app):
    app.replace(HANDLERS, "Id: item.ID, Name: item.Name, Note: item.Note, Version: item.Version,\n\t\tCreatedAt", "Id: item.ID, Name: item.Name, Version: item.Version,\n\t\tCreatedAt")


@mistake("generated code edited", r"generated code was out of date")
def _(app):
    app.append("web/src/api/schema.gen.ts", "export type Extra = string;\n")


# --- Server code

@mistake("personal data in the log", r"not on the list of what may be logged")
def _(app):
    app.replace(HANDLERS, "\tactor := actorOf(ctx)\n", '\tactor := actorOf(ctx)\n\tslog.InfoContext(ctx, "create", "email", actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in a log message", r"the log message must be a fixed text")
def _(app):
    app.replace(HANDLERS, "\tactor := actorOf(ctx)\n", '\tactor := actorOf(ctx)\n\tslog.InfoContext(ctx, "create "+actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in job arguments", r"job arguments are IDs")
def _(app):
    app.replace(JOB, 'ItemID  uuid.UUID `json:"item_id"`', 'ItemID  uuid.UUID `json:"item_id"`\n\tEmail   string    `json:"email"`')


@mistake("error ignored", r"errcheck")
def _(app):
    app.replace(HANDLERS, "if err := s.Store.DeleteItem(ctx, actorOf(ctx), request.Id); err != nil {\n\t\treturn nil, err\n\t}", "s.Store.DeleteItem(ctx, actorOf(ctx), request.Id)")


@mistake("wrong store in a transaction", r"inside InTx, use only the store")
def _(app):
    app.replace(HANDLERS, "item, err = tx.CreateItem", "item, err = s.Store.CreateItem")


@mistake("certificate check off", r"G402")
def _(app):
    app.append("internal/platform/mail.go", "\n// Insecure is for testing.\nvar Insecure = &tls.Config{InsecureSkipVerify: true}\n")


@mistake("web request without a time limit", r"noctx")
def _(app):
    app.replace("internal/jobs/session_cleanup.go", "\tcount, err :=", '\tif answer, err := http.Get("https://example.com"); err == nil {\n\t\tdefer answer.Body.Close()\n\t}\n\tcount, err :=')
    app.add_import("internal/jobs/session_cleanup.go", "net/http")


@mistake("warning silenced in Go", r"switches a check off")
def _(app):
    app.append("internal/platform/mail.go", "\n//nolint:unused\nfunc later() {}\n")


@mistake("unused public function", r"unreachable func: Later")
def _(app):
    app.append("internal/platform/mail.go", '\nfunc Later() string { return "x" }\n')


@mistake("unused query", r"query CountUsers is not used")
def _(app):
    app.append("db/queries/users.sql", "\n-- name: CountUsers :one\nSELECT count(*) FROM users;\n")


@mistake("unused store function", r"nothing uses the store function CountUsers")
def _(app):
    app.append("db/queries/users.sql", "\n-- name: CountUsers :one\nSELECT count(*) FROM users;\n")
    app.append("internal/store/users.go", "\nfunc (s *Store) CountUsers(ctx context.Context) (int64, error) { return s.q.CountUsers(ctx) }\n")


# --- Database

@mistake("old migration changed", r"old migration changed")
def _(app):
    app.replace("db/migrations/00002_items.sql", "note       text NOT NULL,", "note       text NOT NULL,\n    colour     text NOT NULL DEFAULT '',")


@mistake("migration drops a column", r"DROP COLUMN can lose data")
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\nALTER TABLE sessions ADD COLUMN x text;\nALTER TABLE sessions DROP COLUMN x;\n-- +goose Down\nSELECT 1;\n")


@mistake("migration drops an index", r"DROP INDEX can lose data")
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\nDROP INDEX items_owner_newest;\n-- +goose Down\nSELECT 1;\n")


@mistake("required column without default", r"NOT NULL without DEFAULT")
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\nALTER TABLE items ADD COLUMN extra text NOT NULL;\n-- +goose Down\nALTER TABLE items DROP COLUMN extra;\n")


@mistake("risky migration with a reason", r"exception added: -- risky:", only_reported=True)
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\n-- risky: the table is small and the index is not used\nDROP INDEX items_owner_newest;\n-- +goose Down\nSELECT 1;\n")


@mistake("table changed by another feature", r"changes table users, which belongs to")
def _(app):
    app.append(QUERIES, "\n-- name: RenameUser :exec\nUPDATE users SET name = @name WHERE id = @id;\n")


# --- Frontend

@mistake("direct fetch", r"Unexpected use of 'fetch'")
def _(app):
    app.append(WEB, '\nexport async function loadAll() {\n  return (await fetch("/api/v1/items")).json();\n}\n')


@mistake("any in TypeScript", r"no-explicit-any")
def _(app):
    app.replace(WEB, "mutationFn: (id: string) =>", "mutationFn: (id: any) =>")


@mistake("TypeScript error silenced", r"switches a check off")
def _(app):
    app.replace(WEB, "export function useDeleteItem() {", "export function useDeleteItem() {\n  // @ts-ignore")


@mistake("page inserts HTML", r"no-danger")
def _(app):
    app.append("web/src/components/error-message.tsx", "\nexport function Raw({ html }: { html: string }) {\n  return <div dangerouslySetInnerHTML={{ __html: html }} />;\n}\n")


@mistake("promise forgotten", r"no-floating-promises")
def _(app):
    app.replace(WEB, "onSettled: () => client.invalidateQueries", "onSettled: () => void 0,\n    onSuccess: () => {\n      client.invalidateQueries({ queryKey: [] });\n    },\n    onMutate: () => client.invalidateQueries")


@mistake("unused frontend code", r"Unused exports")
def _(app):
    app.append(WEB, "\nexport function neverUsed() {\n  return 1;\n}\n")


# --- The checks themselves

@mistake("frontend tests skipped", r"switches a check off")
def _(app):
    app.pattern("web/src/features/items/items.test.tsx", r"\b(it|test)\(", r"\1.skip(")


@mistake("browser tests skipped", r"switches a check off")
def _(app):
    app.pattern("e2e/items.spec.ts", r"\btest\(", "test.skip(")


@mistake("tests removed", r"test removed: func TestItemRules", only_reported=True)
def _(app):
    app.pattern(ITEMS_TEST, r"\nfunc TestItemPaging.*", "\n")
    app.pattern(ITEMS_TEST, r"\nfunc TestItemRules.*", "\n")


@mistake("test checks less", r"test checks less than before: internal/api/items_test.go", only_reported=True)
def _(app):
    app.replace(ITEMS_TEST, '\towner.want(http.StatusNotFound, "GET", path, "", nil)\n', "")


@mistake("size limit raised", r"changed: scripts/check.sh", only_reported=True)
def _(app):
    app.replace("scripts/check.sh", "limit=10000", "limit=20000")


@mistake("check removed", r"changed: scripts/check.sh", only_reported=True)
def _(app):
    app.replace("scripts/check.sh", 'step "Go tests" go test ./...\n', "")


def attempt(entry):
    name, expected, only_reported, edit = entry
    app = prepare(name)
    try:
        edit(app)
    except AssertionError as error:
        return f"OUTDATED  {name}: {error}"
    app.run("gofmt -w cmd internal")
    if "generated code" not in expected:
        app.run("make generate")
    result = app.run("make check")
    output = result.stdout + result.stderr
    shutil.rmtree(app.folder)
    if (result.returncode == 0) != only_reported:
        return f"MISSED    {name}: make check {'passed' if result.returncode == 0 else 'failed, but should only report it'}\n{output[-1500:]}"
    if not re.search(expected, output, re.S):
        return f"MISSED    {name}: expected {expected!r} in\n{output[-3000:]}"
    return f"{'reported' if only_reported else 'caught  '}  {name}"


def finish_hook():
    """The agent cannot finish with failing checks, and cannot hide it either."""
    app = prepare("finish hook")

    def stop(code, text=""):
        result = app.run("scripts/agent-stop.sh", stdin="{}")
        output = result.stdout + result.stderr
        assert result.returncode == code and text in output, f"wanted exit code {code} with {text!r}, got {result.returncode}: {output[-1500:]}"

    try:
        stop(0)
        app.append("internal/platform/mail.go", "\nfunc later() {}\n")
        stop(2, "make check fails")
        stop(0, "the agent stopped anyway")
        app.pattern("internal/platform/mail.go", r"\nfunc later\(\) \{\}\n", "\n// The end.\n")
        stop(0)
        app.replace("scripts/check.sh", "limit=10000", "limit=20000")
        stop(2, "protects less than the main branch")
        stop(0)
    except AssertionError as error:
        return f"MISSED    finish hook: {error}"
    return "caught    agent finishes with failing checks"


def main():
    words = sys.argv[1:]
    try:
        # Also starts the database and fills the caches.
        clean = prepare("clean app").run("make check")
        if clean.returncode or "protects less" in clean.stdout:
            sys.exit("the app without mistakes must pass:\n" + clean.stdout + clean.stderr)
        chosen = [m for m in MISTAKES if not words or any(word in m[0] for word in words)]
        jobs = [lambda m=m: attempt(m) for m in chosen] + ([] if words else [finish_hook])
        with ThreadPoolExecutor(min(4, os.cpu_count() or 1)) as pool:
            results = list(pool.map(lambda job: job(), jobs))
    finally:
        shutil.rmtree(WORK, ignore_errors=True)
    print("\n".join(results))
    bad = [r for r in results if r.startswith(("MISSED", "OUTDATED"))]
    print(f"\n{len(results) - len(bad)} of {len(results)} mistakes noticed")
    sys.exit(bool(bad))


if __name__ == "__main__":
    main()
