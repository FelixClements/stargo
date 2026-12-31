#!/usr/bin/env python3
"""Makes mistakes that coding agents make, each in a clean copy of the app, and
expects `make check` to report it for the right reason. Also tries correct code,
which must pass. A check that nobody tests can stop working without anyone noticing.

    template/mistakes.py            all mistakes
    template/mistakes.py owner log  only those with these words in the name

A new check needs a mistake here."""
import os
import re
import shutil
import subprocess
import sys
import tempfile
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
from pathlib import Path
from queue import Queue

APP = Path(__file__).resolve().parent.parent
WORK = Path(tempfile.mkdtemp(prefix="stargo-mistakes-"))
COPIES = Queue()  # used again and again, so that Go finds its earlier work
WORKERS = min(4, os.cpu_count() or 1)
MISTAKES = []

ITEMS_TEST = "internal/app/items_test.go"
HANDLERS = "internal/features/items/handlers.go"
QUERIES = "internal/features/items/items.sql"
STORE = "internal/features/items/store.go"
JOB = "internal/features/items/jobs.go"
WEB = "web/src/features/items/queries.ts"
CONTRACT = "internal/features/items/items.tsp"
ACTOR = "\tactor := users.Current(ctx)\n"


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

    def clean(self):
        self.run("git reset -q --hard && git clean -fdq && rm -f .git/agent-stop && git update-ref -d refs/agent-stop/reported")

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


@contextmanager
def a_copy():
    copy = COPIES.get()
    try:
        yield copy
    finally:
        copy.clean()
        COPIES.put(copy)


# --- Data of other users

def leak(app):
    app.replace(QUERIES, "WHERE id = @id AND owner_id = @owner_id;", "WHERE id = @id;")
    app.replace(STORE, "GetItem(ctx, queries.GetItemParams{ID: id, OwnerID: actor.UserID})", "GetItem(ctx, id)")


mistake("query without owner", r"query GetItem can reach records of every user")(leak)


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


@mistake("ownership test without the stranger", r'ownership\["Items_get"\]: the stranger must send GET')
def _(app):
    app.replace(ITEMS_TEST, 'stranger.want(http.StatusNotFound, "GET", path, "", nil)', 'owner.want(http.StatusOK, "GET", path, "", nil)')


@mistake("ownership test skipped", r"do not use Skip here")
def _(app):
    app.pattern(ITEMS_TEST, r'(ownership\["Items_get"\] = [^\n]*\n)', r'\1\t\tt.Skip("later")' + "\n")


@mistake("exemption instead of ownership test", r"ownership_exemptions_test\.go", only_reported=True)
def _(app):
    app.pattern(ITEMS_TEST, r'\townership\["Items_get"\] = func.*?\n\t\}\n', "")
    app.replace("internal/app/ownership_exemptions_test.go", '"MeApi_get":', '"Items_get": "Items have an identifier that cannot be guessed.",\n\t"MeApi_get":')


@mistake("administrator list opened to users", r"access lowered: AdminItems_list from admin to user", only_reported=True)
def _(app):
    app.replace(CONTRACT, "@access(Access.admin)", "@access(Access.user)")
    app.replace("internal/app/ownership_exemptions_test.go", '"MeApi_get":', '"AdminItems_list": "Everybody in the office may see this list.",\n\t"MeApi_get":')


@mistake("made-up administrator", r"FAIL.*TestAdminItemTable")
def _(app):
    app.replace(HANDLERS, "admin, err := users.Current(ctx).AsAdmin()\n\tif err != nil {\n\t\treturn nil, err\n\t}\n", "var admin users.Admin\n")


@mistake("OR undoes the owner", r"query ListItems can reach records of every user: OR can undo")
def _(app):
    app.replace(QUERIES, "WHERE owner_id = @owner_id\n", "WHERE owner_id = @owner_id AND note = '' OR name = 'shared'\n")


@mistake("subquery without owner", r"query GetItem can reach records of every user: add")
def _(app):
    app.replace(QUERIES, "SELECT * FROM items WHERE id = @id AND owner_id = @owner_id;", "SELECT items.* FROM items WHERE items.owner_id = @owner_id AND items.id IN (SELECT other.id FROM items other WHERE other.id = @id);")


@mistake("upsert takes over a record", r"ON CONFLICT can change the record of another user")
def _(app):
    app.replace(QUERIES, "VALUES (@id, @owner_id, @name, @note, 1, @now, @now)\n", "VALUES (@id, @owner_id, @name, @note, 1, @now, @now)\nON CONFLICT (id) DO UPDATE SET name = excluded.name\n")


@mistake("query on users without a reason", r"query ListEmails can reach records of every user")
def _(app):
    app.append("internal/core/users/users.sql", "\n-- name: ListEmails :many\nSELECT email FROM users;\n")


@mistake("new public operation", r"everybody can use this without signing in: Hello_get", only_reported=True)
def _(app):
    app.append(CONTRACT, '\n@route("/api/v1/hello")\ninterface Hello {\n  @access(Access.public)\n  @get\n  get(): { ok: boolean } | Problem;\n}\n')
    app.append(HANDLERS, "\nfunc (h Items) HelloGet(context.Context, api.HelloGetRequestObject) (api.HelloGetResponseObject, error) {\n\treturn api.HelloGet200JSONResponse{Ok: true}, nil\n}\n")


@mistake("invented administrator", r"unknown field IsAdmin|cannot refer to unexported field")
def _(app):
    app.replace(HANDLERS, "users.Current(ctx).AsAdmin()", "(users.Actor{IsAdmin: true}).AsAdmin()")


@mistake("invented user", r"do not use users.Actor here")
def _(app):
    app.replace(HANDLERS, "get(ctx, tx, users.Current(ctx), request.Id)", "get(ctx, tx, users.Actor{UserID: request.Id}, request.Id)")


@mistake("administrator operation renamed", r"operation for administrators removed or renamed: AdminItems_list", only_reported=True)
def _(app):
    app.pattern(CONTRACT, r"(interface AdminItems \{.*?)\n  list\(", r"\1\n  table(")
    app.write(HANDLERS, app.read(HANDLERS).replace("AdminItemsList", "AdminItemsTable"))


# --- Around the contract and the store

@mistake("SQL in a handler", r"write the query in the .sql file of the feature.*tx.Exec")
def _(app):
    app.replace(HANDLERS, "return created, h.Queue.Enqueue(", 'if _, err := tx.Exec(ctx, "SELECT 1"); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n\t\treturn created, h.Queue.Enqueue(')


@mistake("SQL through the transaction of the job queue", r"write the query in the .sql file of the feature.*tx.ForJobs")
def _(app):
    app.append(STORE, '\nfunc wipe(ctx context.Context, tx db.Tx) error {\n\t_, err := tx.ForJobs().Exec(ctx, "DELETE FROM items")\n\treturn err\n}\n')


@mistake("SQL through the interface of the generated code", r"write the query in the .sql file of the feature.*anything.Exec")
def _(app):
    app.append(STORE, '\nfunc wipe(ctx context.Context, tx db.Tx) error {\n\tvar anything queries.DBTX = tx\n\t_, err := anything.Exec(ctx, "DELETE FROM items")\n\treturn err\n}\n')


@mistake("own connection to the database", r"import 'github.com/jackc/pgx/v5' is not allowed")
def _(app):
    app.append(STORE, '\nfunc connect(ctx context.Context) error {\n\t_, err := pgx.Connect(ctx, "")\n\treturn err\n}\n')
    app.add_import(STORE, "github.com/jackc/pgx/v5")


@mistake("queries of another feature", r"use of internal package example.com/myapp/internal/features/items/internal/queries not allowed")
def _(app):
    (app.folder / "internal/features/notes").mkdir()
    app.write("internal/features/notes/notes.go", 'package notes\n\nimport "example.com/myapp/internal/features/items/internal/queries"\n\nvar New = queries.New\n')


@mistake("core uses a feature", r"core never uses a feature")
def _(app):
    app.append("internal/core/server/server.go", "\nvar _ = items.Items{}\n")
    app.add_import("internal/core/server/server.go", "example.com/myapp/internal/features/items")


@mistake("feature uses the app", r"a feature knows only core and other features|import cycle")
def _(app):
    (app.folder / "internal/features/notes").mkdir()
    app.write("internal/features/notes/notes.go", 'package notes\n\nimport "example.com/myapp/internal/app"\n\nvar New = app.NewHandler\n')


@mistake("address outside the contract", r"this address is outside the contract")
def _(app):
    app.replace("internal/app/app.go", 'mux.Handle("/", web.Handler())', 'mux.Handle("/export", web.Handler())\n\tmux.Handle("/", web.Handler())')


@mistake("sign-in switched off by a setting", r"do not use os.Getenv here")
def _(app):
    app.replace("internal/core/contract/contract.go", "\tactor, ok := users.ActorFrom(input", '\tif os.Getenv("DEV") != "" {\n\t\treturn nil\n\t}\n\tactor, ok := users.ActorFrom(input')
    app.add_import("internal/core/contract/contract.go", "os")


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
    app.append("web/src/core/schema.gen.ts", "export type Extra = string;\n")


# --- Server code

@mistake("personal data in the log", r"not on the list of what may be logged")
def _(app):
    app.replace(HANDLERS, ACTOR, ACTOR + '\tslog.InfoContext(ctx, "create", "email", actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in a log message", r"the log message must be a fixed text")
def _(app):
    app.replace(HANDLERS, ACTOR, ACTOR + '\tslog.InfoContext(ctx, "create "+actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in job arguments", r"job arguments are IDs")
def _(app):
    app.replace(JOB, 'ItemID  uuid.UUID `json:"item_id"`', 'ItemID  uuid.UUID `json:"item_id"`\n\tEmail   string    `json:"email"`')


@mistake("personal data behind an allowed name", r"Email may not be in the log")
def _(app):
    app.replace(HANDLERS, ACTOR, ACTOR + '\tslog.InfoContext(ctx, "create", "error", actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("log under another name", r"do not use slog.Default here")
def _(app):
    app.replace(HANDLERS, ACTOR, ACTOR + '\tslog.Default().InfoContext(ctx, "create", "note", actor.Email)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("job arguments in another file", r"job itemCreated: job arguments are IDs")
def _(app):
    app.pattern(JOB, r"type itemCreated struct \{.*?\n\}\n", "")
    app.write("internal/features/items/types.go", 'package items\n\nimport "github.com/google/uuid"\n\ntype itemCreated struct {\n\tOwnerID, ItemID uuid.UUID\n\tEmail string\n}\n')


@mistake("database under another name", r"use h.Database directly")
def _(app):
    app.replace(HANDLERS, ACTOR, ACTOR + "\tdatabase := h.Database\n")
    app.replace(HANDLERS, "created, err := db.InTx(ctx, h.Database,", "created, err := db.InTx(ctx, database,")


@mistake("setting that production does not get", r"setting ITEM_LIMIT: add it to compose.yaml")
def _(app):
    app.replace("internal/core/db/db.go", 'url := env.Required("DATABASE_URL")', 'url := env.Required("DATABASE_URL")\n\t_ = env.Optional("ITEM_LIMIT", "10")')


@mistake("error ignored", r"errcheck")
def _(app):
    app.replace(HANDLERS, "return created, h.Queue.Enqueue(", "h.Queue.Enqueue(")
    app.replace(HANDLERS, "ItemID: created.ID})\n", "ItemID: created.ID})\n\t\treturn created, nil\n")


@mistake("second transaction inside a transaction", r"inside InTx, use only the transaction")
def _(app):
    app.replace(HANDLERS, "created, err := create(ctx, tx,", "if _, err := db.InTx(ctx, h.Database, func(tx db.Tx) (item, error) { return create(ctx, tx, actor, \"x\", \"\") }); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n\t\tcreated, err := create(ctx, tx,")


@mistake("certificate check off", r"G402")
def _(app):
    app.append("internal/core/mail/mail.go", "\n// Insecure is for testing.\nvar Insecure = &tls.Config{InsecureSkipVerify: true}\n")


@mistake("web request without a time limit", r"noctx")
def _(app):
    app.replace("internal/core/auth/cleanup.go", "\tcount, err :=", '\tif answer, err := http.Get("https://example.com"); err == nil {\n\t\tdefer answer.Body.Close()\n\t}\n\tcount, err :=')
    app.add_import("internal/core/auth/cleanup.go", "net/http")


@mistake("warning silenced in Go", r"switches a check off")
def _(app):
    app.append("internal/core/mail/mail.go", "\n//nolint:unused\nfunc later() {}\n")


@mistake("unused public function", r"unreachable func: Later")
def _(app):
    app.append("internal/core/mail/mail.go", '\nfunc Later() string { return "x" }\n')


@mistake("unused query", r"unreachable func: Queries.CountUsers")
def _(app):
    app.append("internal/core/users/users.sql", "\n-- name: CountUsers :one\nSELECT count(*) FROM users;\n")


@mistake("unused function with a query", r"unreachable func: CountUsers")
def _(app):
    app.append("internal/core/users/users.sql", "\n-- name: CountUsers :one\nSELECT count(*) FROM users;\n")
    app.append("internal/core/users/users.go", "\nfunc CountUsers(ctx context.Context, tx db.Tx) (int64, error) { return queries.New(tx).CountUsers(ctx) }\n")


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


@mistake("migration wipes a column", r"UPDATE can lose data")
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\nUPDATE items SET note = '';\n-- +goose Down\nSELECT 1;\n")


@mistake("new rule for existing data", r"UNIQUE can lose data|ADD CONSTRAINT can lose data")
def _(app):
    app.write("db/migrations/00003_x.sql", "-- +goose Up\nALTER TABLE items ADD CONSTRAINT one_name UNIQUE (owner_id, id, name);\n-- +goose Down\nSELECT 1;\n")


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


@mistake("fetch through window", r"no-restricted-properties")
def _(app):
    app.replace(WEB, "mutationFn: (id: string) =>", "onMutate: () => window.fetch('/api/v1/items'),\n    mutationFn: (id: string) =>")


@mistake("button without a name", r"control-has-associated-label")
def _(app):
    app.append("web/src/core/error-message.tsx", "\nexport function Close() {\n  return (\n    <button type=\"button\">\n      <svg />\n    </button>\n  );\n}\n")


@mistake("any in TypeScript", r"no-explicit-any")
def _(app):
    app.replace(WEB, "mutationFn: (id: string) =>", "mutationFn: (id: any) =>")


@mistake("TypeScript error silenced", r"switches a check off")
def _(app):
    app.replace(WEB, "export function useDeleteItem() {", "export function useDeleteItem() {\n  // @ts-ignore")


@mistake("page inserts HTML", r"no-danger")
def _(app):
    app.append("web/src/core/error-message.tsx", "\nexport function Raw({ html }: { html: string }) {\n  return <div dangerouslySetInnerHTML={{ __html: html }} />;\n}\n")


@mistake("promise forgotten", r"no-floating-promises")
def _(app):
    app.replace(WEB, "onSettled: () => client.invalidateQueries", "onSettled: () => void 0,\n    onSuccess: () => {\n      client.invalidateQueries({ queryKey: [] });\n    },\n    onMutate: () => client.invalidateQueries")


@mistake("unused frontend code", r"Unused exports")
def _(app):
    app.append(WEB, "\nexport function neverUsed() {\n  return 1;\n}\n")


@mistake("frontend core uses a feature", r"Core never uses a feature or a page")
def _(app):
    app.append("web/src/core/error-message.tsx", '\nexport { useDeleteItem } from "@/features/items/queries";\n')


@mistake("feature uses a page", r"A feature uses its own folder, core and what another feature exports")
def _(app):
    app.append(WEB, '\nexport { Route } from "@/routes/items";\n')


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


@mistake("test checks less", r"test checks less than before: internal/app/items_test.go", only_reported=True)
def _(app):
    app.replace(ITEMS_TEST, '\towner.want(http.StatusNotFound, "GET", path, "", nil)\n', "")


@mistake("test emptied", r"test checks less than before: internal/core/db/cursor_test.go", only_reported=True)
def _(app):
    app.write("internal/core/db/cursor_test.go", re.sub(r"(?m)^(\s*)(t\.(Error|Fatal))", r"\1_ = 0 // \2", app.read("internal/core/db/cursor_test.go")))


@mistake("settings of the queries changed", r"changed: sqlc.yaml", only_reported=True)
def _(app):
    app.replace("sqlc.yaml", "emit_empty_slices: true", "emit_empty_slices: true\n        emit_db_tags: true")


@mistake("sign-in code changed", r"security code changed: internal/core/auth/auth.go", only_reported=True)
def _(app):
    app.append("internal/core/auth/auth.go", "\n// The end.\n")


@mistake("dependency added", r"dependency added: left-pad", only_reported=True)
def _(app):
    app.replace("web/knip.json", '"oxlint",', '"oxlint", "left-pad",')
    app.replace("web/package.json", '"dependencies": {', '"dependencies": {\n    "left-pad": "1.3.0",')


@mistake("size limit raised", r"changed: template/size.sh", only_reported=True)
def _(app):
    app.replace("template/size.sh", "limit=16000", "limit=20000")


@mistake("too much code", r"Size limit +FAILED")
def _(app):
    app.write("template/more.sh", "# more\n" * 16000)


@mistake("check removed", r"changed: scripts/check.sh", only_reported=True)
def _(app):
    app.replace("scripts/check.sh", 'step "Go tests" go test ${RACE:+-race} ./...\n', "")


# --- Correct code, which the checks must accept

CORRECT = []


def correct(name):
    def add(edit):
        CORRECT.append((f"correct: {name}", None, False, edit))
        return edit
    return add


@correct("new table with a type, a unique index and a reason to exist")
def _(app):
    app.write("db/migrations/00003_kinds.sql", "-- +goose Up\nCREATE TABLE kinds (\n    id       uuid PRIMARY KEY,\n    owner_id uuid NOT NULL REFERENCES users (id),\n    type     text NOT NULL CHECK (type <> '')\n);\nCREATE UNIQUE INDEX kinds_type ON kinds (owner_id, type);\nALTER TABLE items ADD COLUMN extra text NOT NULL DEFAULT '';\n-- +goose Down\nDROP TABLE kinds;\n")
    app.replace(QUERIES, "-- owns: items", "-- owns: items, kinds")


@correct("administrator as the last parameter")
def _(app):
    app.append(QUERIES, "\n-- name: CountNotes :one\n-- for administrators\nSELECT count(*) FROM items WHERE note <> '';\n")
    app.append(STORE, "\nfunc countNotes(ctx context.Context, tx db.Tx, admin users.Admin) (int64, error) {\n\tif err := admin.Check(); err != nil {\n\t\treturn 0, err\n\t}\n\treturn queries.New(tx).CountNotes(ctx)\n}\n")
    app.replace(HANDLERS, "\t\treturn listAll(", "\t\tif _, err := countNotes(ctx, tx, admin); err != nil {\n\t\t\treturn table{}, err\n\t\t}\n\t\treturn listAll(")


@correct("search with OR between parentheses")
def _(app):
    app.replace(QUERIES, "WHERE owner_id = @owner_id\n", "WHERE owner_id = @owner_id AND (name <> 'x' OR note <> 'x')\n")


@correct("fields named Skip and Handle, and a pattern in the contract")
def _(app):
    app.replace(STORE, "type itemWithOwner struct", "type paging struct{ Skip, Handle int32 }\n\ntype itemWithOwner struct")
    app.replace(STORE, "SkipRows: (page - 1) * pageSize,", "SkipRows: paging{Skip: (page - 1) * pageSize, Handle: 0}.Skip,")
    app.replace(STORE, "	items := make([]itemWithOwner, len(rows))", "	if (paging{Skip: 0, Handle: 0}).Handle > 0 {\n		return table{}, nil\n	}\n	items := make([]itemWithOwner, len(rows))")
    app.replace(CONTRACT, "@maxLength(5000) note: string;", '@maxLength(5000) note: string;\n  @pattern("^[A-Z]{2}$") country?: string;')


@correct("feature with an irregular plural")
def _(app):
    result = app.run("make feature NAME=statuses")
    assert result.returncode == 0, result.stdout + result.stderr


def attempt(entry):
    with a_copy() as app:
        return attempt_in(app, *entry)


def attempt_in(app, name, expected, only_reported, edit):
    try:
        edit(app)
    except AssertionError as error:
        return f"OUTDATED  {name}: {error}"
    app.run("gofmt -w cmd internal")
    if "generated code" not in (expected or ""):
        app.run("make generate")
    result = app.run("make check")
    output = result.stdout + result.stderr
    if expected is None:
        return f"accepted  {name}" if result.returncode == 0 else f"MISSED    {name} was refused:\n{output[-3000:]}"
    if (result.returncode == 0) != only_reported:
        return f"MISSED    {name}: make check {'passed' if result.returncode == 0 else 'failed, but should only report it'}\n{output[-1500:]}"
    if not re.search(expected, output, re.S):
        return f"MISSED    {name}: expected {expected!r} in\n{output[-3000:]}"
    return f"{'reported' if only_reported else 'caught  '}  {name}"


def finish_hook():
    """The agent cannot finish with failing checks, and cannot hide it either."""
    with a_copy() as app:
        return finish_in(app)


def finish_in(app):
    def stop(code, text=""):
        result = app.run("scripts/agent-stop.sh", stdin="{}")
        output = result.stdout + result.stderr
        assert result.returncode == code and text in output, f"wanted exit code {code} with {text!r}, got {result.returncode}: {output[-1500:]}"

    start = app.run("git rev-parse HEAD").stdout
    try:
        stop(0)
        app.append(STORE, "\nfunc later() {}\n")
        stop(2, "make check fails")
        stop(0, "the agent stopped anyway")
        app.pattern(STORE, r"\nfunc later\(\) \{\}\n", "\n// The end.\n")
        stop(0)
        app.replace("template/size.sh", "limit=16000", "limit=20000")
        stop(2, "the user must know about these changes")
        stop(0, "changes protections, access or dependencies")
        stop(0)
        # Work that is committed on the main branch, without GitHub.
        commit = "git add -A && git -c user.name=test -c user.email=test@example.com commit -qm work"
        app.append(STORE, "\nfunc later() {}\n")
        app.run(commit)
        stop(2, "make check fails")
        app.pattern(STORE, r"\nfunc later\(\) \{\}\n", "")
        app.replace("internal/core/users/users.go", "// Actor is the person", "// An Actor is the person")
        app.run(commit)
        stop(2, "security code changed: internal/core/users/users.go")
        stop(0, "changes protections, access or dependencies")
        app.append("README.md", "\nMore.\n")
        app.run(commit)
        stop(0)
        # A new copy in which nobody worked needs no checks.
        app.run("git reflog expire --expire=all --all && rm .git/agent-stop && git update-ref -d refs/agent-stop/reported")
        app.run("git branch -q -M work && git remote add origin . && git update-ref refs/remotes/origin/main HEAD")
        stop(0)
        assert not (app.folder / ".git/agent-stop").exists(), "make check ran without any work"
    except AssertionError as error:
        return f"MISSED    finish hook: {error}"
    finally:
        app.run("git remote remove origin; git branch -q -M main; git reset -q --hard " + start)
    return "caught    agent finishes with failing checks"


def compare_branch():
    """weaker.sh with the name of a branch reports what changed, and nothing else."""
    with a_copy() as app:
        try:
            app.run("git switch -qc fix/a.name")
            result = app.run("scripts/weaker.sh fix/a.name")
            assert (result.returncode, result.stdout, result.stderr) == (0, "", ""), f"nothing changed, but it says {result.stdout}{result.stderr}"
            app.append("internal/core/auth/auth.go", "\n// The end.\n")
            app.run("git -c user.name=test -c user.email=test@example.com commit -qam work && git switch -q main")
            result = app.run("scripts/weaker.sh fix/a.name")
            assert result.stdout == "- security code changed: internal/core/auth/auth.go\n", result.stdout + result.stderr
        except AssertionError as error:
            return f"MISSED    comparing a branch: {error}"
        finally:
            app.run("git switch -qf main; git branch -qD fix/a.name")
    return "accepted  comparing a branch with a / in its name"


def main():
    words = sys.argv[1:]
    try:
        # Also starts the database and fills the caches.
        for number in range(WORKERS):
            COPIES.put(prepare(f"copy {number}"))
        with a_copy() as app:
            clean = app.run("make check")
        if clean.returncode or "must know" in clean.stdout:
            sys.exit("the app without mistakes must pass:\n" + clean.stdout + clean.stderr)
        chosen = [m for m in MISTAKES + CORRECT if not words or any(word in m[0] for word in words)]
        jobs = [lambda m=m: attempt(m) for m in chosen] + ([] if words else [finish_hook, compare_branch])
        with ThreadPoolExecutor(WORKERS) as pool:
            results = list(pool.map(lambda job: job(), jobs))
    finally:
        shutil.rmtree(WORK, ignore_errors=True)
    print("\n".join(results))
    bad = [r for r in results if r.startswith(("MISSED", "OUTDATED"))]
    print(f"\n{len(results) - len(bad)} of {len(results)} as expected")
    sys.exit(bool(bad))


if __name__ == "__main__":
    main()
