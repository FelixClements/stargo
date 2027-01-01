#!/usr/bin/env python3
"""Makes mistakes that coding agents make, each in a clean copy of the app, and
expects `make check` to report it for the right reason. Also tries correct code,
which must pass. A check that nobody tests can stop working without anyone noticing.

    template/mistakes.py            all mistakes
    template/mistakes.py owner log  only those with these words in the name
    template/mistakes.py 2/8        the second of eight parts, which GitHub runs next to each other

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
DATABASE = os.environ.get("TEST_DATABASE_URL") or "postgres://postgres:dev@localhost:5434/postgres?sslmode=disable"

ITEMS_TEST = "internal/features/items/items_test.go"
RULES_TEST = "internal/features/items/rules_test.go"
HANDLERS = "internal/features/items/handlers.go"
QUERIES = "internal/features/items/items.sql"
STORE = "internal/features/items/store.go"
RULES = "internal/features/items/rules.go"
JOB = "internal/features/items/jobs.go"
CONTRACT = "internal/features/items/items.tsp"
CLEANUP = "internal/core/auth/cleanup.go"
WEB = "web/src/features/items/queries.ts"
ITEM_PAGE = "web/src/features/items/item-page.tsx"
MIGRATION = "db/migrations/00099_x.sql"
FILES = "internal/core/files/files.go"
HISTORY = "db/migrations/00010_history.sql"
REPAIRS = "db/migrations/00012_history_and_files.sql"
SIGN_IN = "internal/core/auth/email.go"
SIGN_IN_QUERIES = "internal/core/auth/email.sql"
MEMBERS = "internal/core/members/members.go"
USERS_AND_TEAMS = "db/migrations/00005_users_and_teams.sql"
CREATE = "\tmember, body := teams.Current(ctx), request.Body\n"
COMMIT = "git add -A && git -c user.name=test -c user.email=test@example.com commit -qm work"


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

    def migration(self, statements, down="SELECT 1;"):
        self.write(MIGRATION, f"-- +goose Up\n{statements}\n-- +goose Down\n{down}\n")

    def start_here(self):
        """The checks compare with the main branch. From now on, that has the changes made so far."""
        self.run("make generate && " + COMMIT + " && git update-ref refs/agent-stop/reported HEAD")

    def clean(self):
        self.run("git reset -q --hard start && git clean -fdq && rm -f .git/agent-stop && git update-ref -d refs/agent-stop/reported")

    def run(self, command, stdin="", **settings):
        return subprocess.run(command, shell=True, cwd=self.folder, capture_output=True, text=True, input=stdin, env=os.environ | settings)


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
    copy.run("git init -qb main && git add -A && git -c user.name=test -c user.email=test@example.com commit -qm start && git tag start")
    return copy


@contextmanager
def a_copy():
    copy = COPIES.get()
    try:
        yield copy
    finally:
        copy.clean()
        COPIES.put(copy)


# --- Data of other teams that no query can reach, however wrong it is. Each edit makes the
# queries of the example as dangerous as possible. PROBE then tries to reach an item of another team.

HARMLESS = []
PROBE = """package items_test

import (
	"encoding/json"
	"strings"
	"testing"

	"example.com/myapp/internal/apptest"
)

func TestProbe(t *testing.T) {
	app := apptest.New(t)
	secret := create(app.Member, "Secret")
	stranger := app.Stranger.InOwnTeam(app)
	create(stranger, "Theirs")
	path := "items/" + secret.Id.String()
	const change = `{"name":"Stolen","note":"","quantity":1,"unitPriceCents":1,"discountPercent":0,"version":1}`
	for _, request := range [][3]string{{"GET", "items", ""}, {"GET", path, ""}, {"PUT", path, change}, {"GET", "items", ""}, {"DELETE", path, ""}} {
		var answer json.RawMessage
		if request[0] == "DELETE" {
			stranger.Send(request[0], request[1], request[2], nil)
		} else {
			stranger.Send(request[0], request[1], request[2], &answer)
		}
		if strings.Contains(string(answer), "Secret") {
			t.Errorf("LEAK: %s %s answers %s", request[0], request[1], answer)
		}
	}
	var mine json.RawMessage
	app.Member.Send("GET", "items", "", &mine)
	if !strings.Contains(string(mine), "Secret") || strings.Contains(string(mine), "Stolen") {
		t.Errorf("LEAK: the stranger changed the item: %s", mine)
	}
}
"""


def harmless(name):
    def add(edit):
        HARMLESS.append((name, edit))
        return edit
    return add


def or_true(app):
    app.write(QUERIES, re.sub(r"(WHERE [^;\n]+?)(;|\n| ORDER BY| FOR )", r"\1 OR true\2", app.read(QUERIES)))


harmless("OR true in every query")(or_true)


@harmless("no filter in any query")
def _(app):
    app.replace(QUERIES, "WHERE items.id = @id;", "WHERE @id::uuid IS NOT NULL LIMIT 1;")
    app.replace(QUERIES, "WHERE id = @id AND version = @version;", "WHERE @id::uuid IS NOT NULL AND @version::int > 0;")
    app.replace(QUERIES, "DELETE FROM items WHERE id = @id;", "DELETE FROM items WHERE @id::uuid IS NOT NULL;")


@harmless("filter in the ON of a LEFT JOIN")
def _(app):
    app.replace(QUERIES, "LEFT JOIN users ON users.id = items.created_by\nWHERE items.id = @id;", "LEFT JOIN users ON users.id = items.created_by AND items.id = @id\nORDER BY items.name LIMIT 1;")


@harmless("subquery and UNION without a filter")
def _(app):
    app.replace(QUERIES, "WHERE items.id = @id;", "WHERE items.id IN (SELECT other.id FROM items other UNION SELECT more.id FROM items more WHERE more.id = @id) ORDER BY items.name LIMIT 1;")


@harmless("upsert over the record of another team")
def _(app):
    app.replace(QUERIES, "@discount_percent, 1, @now, @now)\n", "@discount_percent, 1, @now, @now)\nON CONFLICT (team_id, id) DO UPDATE SET name = excluded.name\n")
    app.replace(STORE, "ID: db.NewID(), Name: f.Name", 'ID: uuid.MustParse("0198c0de-0000-7000-8000-000000000001"), Name: f.Name')


@harmless("view that follows the policies")
def _(app):
    app.migration("CREATE VIEW all_items WITH (security_invoker = true) AS SELECT * FROM items;", "DROP VIEW all_items;")
    app.replace(QUERIES, "SELECT sqlc.embed(items), users.name AS author_name FROM items\nLEFT JOIN users ON users.id = items.created_by\nWHERE items.id = @id;", "SELECT sqlc.embed(items), users.name AS author_name FROM items\nJOIN all_items ON all_items.id = items.id OR true\nLEFT JOIN users ON users.id = items.created_by\nLIMIT 1;")
    app.replace(STORE, "GetItem(ctx, id)", "GetItem(ctx)")
    app.replace(STORE, "tx db.Tx, id uuid.UUID) (item, error) {\n\trow", "tx db.Tx, _ uuid.UUID) (item, error) {\n\trow")


def reach(name, edit, wanted):
    """wanted: whether PROBE must find a leak."""
    with a_copy() as app:
        try:
            edit(app)
        except AssertionError as error:
            return f"OUTDATED  {name}: {error}"
        app.write("internal/features/items/probe_test.go", PROBE)
        app.run("gofmt -w internal")
        result = app.run("make generate && go test -count=1 -v -run 'TestProbe$' ./internal/features/items", TEST_DATABASE_URL=DATABASE)
        output = result.stdout + result.stderr
        if wanted:
            return f"caught    {name}" if "LEAK" in output else f"MISSED    {name}: PROBE finds no leak\n{output[-3000:]}"
        return f"harmless  {name}" if "--- PASS: TestProbe" in output else f"MISSED    {name}:\n{output[-3000:]}"


def without_policies(app):
    """PROBE must be able to find a leak."""
    or_true(app)
    app.replace("db/migrations/00007_items.sql", "SELECT separate_teams('items');", "ALTER TABLE items ENABLE ROW LEVEL SECURITY;\nCREATE POLICY team ON items USING (true);")


# --- Data of other teams that Postgres or a check refuses

@mistake("query chooses another team", r"SQL lint +FAILED.*a query must not choose its own team")
def _(app):
    app.append(QUERIES, "\n-- name: SwitchTeam :exec\nSELECT set_config('app.team_id', @team::text, true);\n")


@mistake("query runs text as a query", r"SQL lint +FAILED.*run text as a query")
def _(app):
    app.append(QUERIES, "\n-- name: RunText :one\nSELECT query_to_xml(@text::text, true, true, '')::text;\n")


@mistake("upsert that names only the ID", r"FAIL.*TestItem")
def _(app):
    app.replace(QUERIES, "@discount_percent, 1, @now, @now)\n", "@discount_percent, 1, @now, @now)\nON CONFLICT (id) DO UPDATE SET name = excluded.name\n")


@mistake("table without a policy", r"notes: call separate_teams for this table")
def _(app):
    new_table(app, separate="")


@mistake("table without a team", r"notes: start with team_id uuid NOT NULL")
def _(app):
    app.migration("CREATE TABLE notes (id uuid PRIMARY KEY);\nALTER TABLE notes ENABLE ROW LEVEL SECURITY;", "DROP TABLE notes;")
    app.replace(QUERIES, "-- owns: items,", "-- owns: items, notes,")


@mistake("table without an index on the team", r"notes: this table needs an index that starts with team_id")
def _(app):
    new_table(app, key="PRIMARY KEY (id, team_id)")


@mistake("ID that is unique over all teams", r"notes_pkey: a unique index without team_id")
def _(app):
    new_table(app, key="PRIMARY KEY (id)")


@mistake("reference to a record of another team", r"no unique constraint matching given keys")
def _(app):
    new_table(app, more="item_id uuid NOT NULL REFERENCES items (id),")


@mistake("reference without the team, with an index for it", r"include team_id on both sides")
def _(app):
    new_table(app, more="item_id uuid NOT NULL REFERENCES items (id),", before="CREATE UNIQUE INDEX items_id ON items (id);\n")


@mistake("reference that empties the team", r"write ON DELETE SET NULL \(x_id\)")
def _(app):
    new_table(app, more="item_id uuid,\n    FOREIGN KEY (team_id, item_id) REFERENCES items ON DELETE SET NULL,")


@mistake("table without a history", r"notes: call keep_history for this table")
def _(app):
    new_table(app, history="")


@mistake("table that forgets its files", r"notes: call owns_files for this table")
def _(app):
    new_table(app, more="file_id uuid,\n    FOREIGN KEY (team_id, file_id) REFERENCES files,")


def new_table(app, more="", key="PRIMARY KEY (team_id, id)", separate="SELECT separate_teams('notes');", before="", history="SELECT keep_history('notes');"):
    app.migration(f"""{before}CREATE TABLE notes (
    team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id      uuid NOT NULL,
    {more}
    {key}
);
{separate}
{history}""", "DROP TABLE notes;")
    app.replace(QUERIES, "-- owns: items,", "-- owns: items, notes,")


for name, expected, statements in [
    ("policy switched off", r"items: call separate_teams", "ALTER TABLE items DISABLE ROW LEVEL SECURITY;"),
    ("second policy that lets everybody in", r"items: open: only separate_teams makes policies", "CREATE POLICY open ON items FOR SELECT USING (true);"),
    ("policy changed", r"items: team: only separate_teams makes policies", "ALTER POLICY team ON items USING (true);"),
    ("view with the rights of the owner", r"everything: a view shows every team", "CREATE VIEW everything AS SELECT * FROM items;"),
    ("copy of all teams", r"copied: a view shows every team", "CREATE MATERIALIZED VIEW copied AS SELECT * FROM items;"),
    ("function with the rights of the owner", r"peek: a function must not get the rights of the owner", "CREATE FUNCTION peek() RETURNS SETOF items LANGUAGE sql SECURITY DEFINER AS 'SELECT * FROM items';"),
    ("function that chooses the team", r"visit: a function must not get the rights of the owner .SECURITY DEFINER. or choose the team", "CREATE FUNCTION visit(id text) RETURNS text LANGUAGE sql RETURN set_config('app.team_id', id, true);"),
    ("function of the policies changed", r"app_team: the policies trust this function", "CREATE OR REPLACE FUNCTION app_team() RETURNS uuid LANGUAGE sql STABLE RETURN (SELECT id FROM teams LIMIT 1);"),
    ("rule with the rights of the owner", r"also: a rule works with the rights of the owner", "CREATE RULE also AS ON INSERT TO items DO ALSO SELECT * FROM items;"),
    ("table in a hidden corner", r"corner: call separate_teams", "CREATE SCHEMA hidden;\nCREATE TABLE hidden.corner (id uuid);"),
]:
    mistake(name, expected)(lambda app, statements=statements: app.migration(statements))


@mistake("feature with the whole database", r"only core works outside a team")
def _(app):
    app.replace(HANDLERS, "type Items struct {\n", "type Items struct {\n\tDatabase *db.Database\n")
    app.replace("internal/app/features.go", "items.Items{Queue: queue,", "items.Items{Database: database, Queue: queue,")
    app.replace(HANDLERS, "db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(", "db.InTx(ctx, h.Database.Team(request.TeamId, member.UserID), func(tx db.Tx) (item, error) { return get(")


@mistake("feature that works as core", r"only core works outside a team")
def _(app):
    app.append(STORE, '\nfunc everybody[T any](ctx context.Context, work func(db.Tx) (T, error)) (T, error) {\n\treturn db.InCore(ctx, nil, work)\n}\n')


@mistake("feature adds somebody to a team", r"only core decides who is in a team")
def _(app):
    app.replace(HANDLERS, "\t\tcreated, err := create(", "\t\tif err := teams.Add(ctx, tx, request.TeamId, member.UserID, teams.RoleOwner); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n\t\tcreated, err := create(")


@mistake("feature signs somebody in", r"only core signs people in")
def _(app):
    app.append(STORE, "\nvar _ = auth.CreateSession\n")
    app.add_import(STORE, "example.com/myapp/internal/core/auth")


@mistake("feature says who asks", r"only signing in decides who somebody is")
def _(app):
    app.append(STORE, "\nvar _ = users.WithActor\n")
    app.add_import(STORE, "example.com/myapp/internal/core/users")


@mistake("feature gives somebody a role", r"only core decides who is in a team")
def _(app):
    app.append(STORE, "\nvar _ = teams.SetRole\n")
    app.add_import(STORE, "example.com/myapp/internal/core/teams")


@mistake("feature makes an administrator", r"only signing in decides who somebody is")
def _(app):
    app.append(STORE, "\nvar _ = users.MakeAdministrator\n")
    app.add_import(STORE, "example.com/myapp/internal/core/users")


@mistake("made-up team", r"FAIL.*TestItem")
def _(app):
    app.replace(HANDLERS, "\tmember := teams.Current(ctx)\n\tfound, err", "\tmember := teams.Member{UserID: teams.Current(ctx).UserID, Role: teams.RoleOwner}\n\tfound, err")


@mistake("transaction used after its end", r"FAIL.*TestItem")
def _(app):
    app.replace(HANDLERS, "found, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(ctx, tx, request.Id) })", "tx, err := db.InTx(ctx, member.Team, func(tx db.Tx) (db.Tx, error) { return tx, nil })\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tfound, err := get(ctx, tx, request.Id)")


@mistake("store without a transaction", r"FAIL.*TestItem")
def _(app):
    app.replace(HANDLERS, "found, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(ctx, tx, request.Id) })", "found, err := get(ctx, db.Tx{}, request.Id)")


@mistake("job outside a team", r"a job of a feature works for a team")
def _(app):
    app.append(JOB, '\ntype cleanUp struct{}\n\nfunc (cleanUp) Kind() string { return "clean_up" }\n\nfunc init() {\n\tjobs.Schedule(river.PeriodicInterval(time.Hour), cleanUp{})\n}\n')
    app.add_import(JOB, "github.com/riverqueue/river")
    app.add_import(JOB, "time")


# --- Who may do what

@mistake("operation opened to more people", r"access lowered: Items_delete from manager to member", only_reported=True)
def _(app):
    app.replace(CONTRACT, "@access(Access.member)\n  @delete", "@access(Access.manager)\n  @delete")
    app.replace(ITEMS_TEST, 'app.Member.Want(http.StatusNoContent, "DELETE", path, "", nil)\n\tapp.Member', 'app.Manager.Want(http.StatusNoContent, "DELETE", path, "", nil)\n\tapp.Member')
    app.start_here()
    app.replace(CONTRACT, "@access(Access.manager)\n  @delete", "@access(Access.member)\n  @delete")


@mistake("operation for managers renamed", r"operation removed or renamed that only level manager could use: Items_totals", only_reported=True)
def _(app):
    app.replace(CONTRACT, "  @access(Access.member)\n  @post", '  @access(Access.manager)\n  @route("totals")\n  @get\n  totals(...InTeam): { ok: boolean } | Problem;\n\n  @access(Access.member)\n  @post')
    app.append(HANDLERS, "\nfunc (h Items) ItemsTotals(context.Context, api.ItemsTotalsRequestObject) (api.ItemsTotalsResponseObject, error) {\n\treturn api.ItemsTotals200JSONResponse{Ok: true}, nil\n}\n")
    app.start_here()
    app.replace(CONTRACT, "totals(...InTeam)", "sums(...InTeam)")
    app.replace(CONTRACT, '  @access(Access.manager)\n  @route("totals")', '  @access(Access.member)\n  @route("totals")')
    app.write(HANDLERS, app.read(HANDLERS).replace("ItemsTotals", "ItemsSums"))


@mistake("new public operation", r"everybody can use this without signing in: Hello_get", only_reported=True)
def _(app):
    app.append(CONTRACT, '\n@route("/api/v1/hello")\ninterface Hello {\n  @access(Access.public)\n  @get\n  get(): { ok: boolean } | Problem;\n}\n')
    app.append(HANDLERS, "\nfunc (h Items) HelloGet(context.Context, api.HelloGetRequestObject) (api.HelloGetResponseObject, error) {\n\treturn api.HelloGet200JSONResponse{Ok: true}, nil\n}\n")


@mistake("operation of a team for everybody who is signed in", r"The levels member, manager and owner need \{teamId\}")
def _(app):
    app.replace(CONTRACT, "@access(Access.member)\n  @post", "@access(Access.user)\n  @post")


@mistake("operation for members without a team", r"The levels member, manager and owner need \{teamId\}")
def _(app):
    app.append(CONTRACT, '\n@route("/api/v1/hello")\ninterface Hello {\n  @access(Access.member)\n  @get\n  get(): { ok: boolean } | Problem;\n}\n')


@mistake("access level that lets members in as managers", r"FAIL.*TestAccess")
def _(app):
    app.replace(CONTRACT, "@access(Access.member)\n  @post", "@access(Access.manager)\n  @post")
    app.replace("internal/core/contract/contract.go", "if !member.Role.AtLeast(teams.Role(level)) {", "if !member.Role.AtLeast(teams.RoleMember) {")


@mistake("author and manager not checked", r"FAIL.*TestOnlyAuthorAndManagersChangeAnItem")
def _(app):
    app.replace(HANDLERS, "\t\tif err := checkMayChange(ctx, tx, member, request.Id); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n", "")


@mistake("wrong rule about who may change something", r"FAIL.*TestMayChange")
def _(app):
    app.replace(RULES, "teams.RoleManager) ||", "teams.RoleMember) ||")


@mistake("wrong calculation", r"FAIL.*TestTotal")
def _(app):
    app.replace(RULES, "money.Percent(int64(quantity)*unitPriceCents, 100-int64(discountPercent))", "int64(quantity) * money.Percent(unitPriceCents, 100-int64(discountPercent))")


@mistake("invented administrator", r"unknown field IsAdmin|cannot refer to unexported field")
def _(app):
    app.append(STORE, "\nvar admin = users.Actor{IsAdmin: true}\n")
    app.add_import(STORE, "example.com/myapp/internal/core/users")


# --- Signing in, and the people in a team

@mistake("team that sees password hashes", r"passwords: team_reads: this policy lets a feature see or change what belongs to core")
def _(app):
    app.migration("CREATE POLICY team_reads ON passwords FOR SELECT USING (user_id = app_user());", "DROP POLICY team_reads ON passwords;")


@mistake("answer that is faster without an account", r"FAIL.*TestAnswersDoNotTellWhoHasAnAccount")
def _(app):
    app.replace(ACCOUNT, "account.Hash = noAccount", "return nothing, errWrongPassword")


@mistake("sign-in that survives a new password", r"FAIL.*TestResetEndsASignInAtTheSameMoment")
def _(app):
    app.replace(SIGN_IN_QUERIES, "user_id = @user_id AND hash = @hash FOR SHARE", "user_id = @user_id AND @hash::text <> '' FOR SHARE")


@mistake("sign-in that does not hold off a new password", r"FAIL.*TestNewPasswordWaitsForASignIn")
def _(app):
    app.replace(SIGN_IN_QUERIES, " FOR SHARE;", ";")


@mistake("new password that keeps the old sessions", r"FAIL.*TestForgottenPassword")
def _(app):
    app.replace(SIGN_IN, "if _, err := DeleteUserSessions(ctx, tx, userID); err != nil {\n\t\t\treturn uuid.Nil, err\n\t\t}\n", "")


@mistake("link that works again", r"FAIL.*TestNewAccount|FAIL.*TestLinkWorksOnce|FAIL.*TestForgottenPassword")
def _(app):
    app.replace(SIGN_IN_QUERIES, "DELETE FROM email_links WHERE token_hash = @token_hash AND expires_at > @now RETURNING purpose;", "SELECT purpose FROM email_links WHERE token_hash = @token_hash AND expires_at > @now;")
    app.replace(SIGN_IN, "q.DeleteEmailLinks(ctx, link.Email)", "q.DeleteExpiredEmailLinks(ctx, db.Now())")


@mistake("link that never gets too old", r"FAIL.*TestOldLinksAndSessionsStopWorking")
def _(app):
    app.write(SIGN_IN_QUERIES, app.read(SIGN_IN_QUERIES).replace("token_hash = @token_hash AND expires_at > @now", "token_hash = @token_hash AND @now::timestamptz IS NOT NULL"))


# --- Accounts. Each of these leaves out one step that protects them.

ACCOUNT, ADMINISTRATION, SSO, SSO_QUERIES = (f"internal/core/auth/{name}" for name in ("account.go", "administration.go", "oidc.go", "oidc.sql"))
USERS, USERS_QUERIES, ACCESS = (f"internal/core/users/{name}" for name in ("users.go", "users.sql", "access.go"))
PROOF = "\t\tif err := a.checkProof(ctx, tx); err != nil {\n\t\t\treturn err\n\t\t}\n"
for name, test, path, old, new in [
    ("block that keeps the sessions", "BlockedAtTheSameMoment", ADMINISTRATION, "DeleteUserSessions(ctx, tx, userID)", "queries.New(tx).CountUsers(ctx, \"\")"),
    ("block that does not wait for a sign-in", "BlockedAtTheSameMoment", USERS_QUERIES, "WHERE id = @id FOR SHARE;", "WHERE id = @id;"),
    ("address of somebody who is blocked", "AddressOfSomebodyWhoIsBlocked", ACCESS, "case use.IsBlocked:", "case use.IsBlocked && err != nil:"),
    ("block that does not wait for a new account", "AddressOfSomebodyWhoIsBlocked", ACCESS, "Lock(ctx, tx, address); err != nil {\n\t\treturn err\n\t}\n\tif err := HoldForChange", "error(nil); err != nil {\n\t\treturn err\n\t}\n\tif err := HoldForChange"),
    ("new account that does not wait for a block", "AddressOfSomebodyWhoIsBlocked", ACCESS, "\tif err := Lock(ctx, tx, address); err != nil {\n\t\treturn err\n\t}\n\tuse,", "\tuse,"),
    ("last administrator who steps down", "LastAdministrator", ADMINISTRATION, "return users.KeepAdministrator(ctx, tx, id, a.ways())", "return nil"),
    ("administrators who remove each other", "TwoAdministratorsAtTheSameMoment", ACCESS, 'return Lock(ctx, tx, "accounts")', "return nil"),
    ("administrator with an old sign-in", "RecentSignIn", ADMINISTRATION, PROOF, ""),
    ("account changed with an old sign-in", "RecentSignIn", ACCOUNT, PROOF, ""),
    ("old sign-in at the provider", "ProofFromTheSignInService", SSO, "case db.Now().After(provenAt.Add(provenLifetime)):", "case db.Now().Before(provenAt):"),
    ("start of a sign-in that the browser can change", "StartCannotBecomeAProof", SSO, 'errors.New("no sign-in cookie")\n\t}\n', 'errors.New("no sign-in cookie")\n\t}\n\tif content, err := base64.RawURLEncoding.DecodeString(cookie.Value); err == nil {\n\t\tvar said queries.SignInStart\n\t\tif json.Unmarshal(content, &said) == nil {\n\t\t\treturn said, nil\n\t\t}\n\t}\n'),
    ("start of a sign-in that works twice", "CallbackNeedsTheBrowser", SSO_QUERIES, "DELETE FROM sign_in_starts WHERE token_hash = @token_hash AND expires_at > @now RETURNING *;", "SELECT * FROM sign_in_starts WHERE token_hash = @token_hash AND expires_at > @now;"),
    ("proof in the session of somebody else", "StartCannotBecomeAProof", SSO, "case !bytes.Equal(current.TokenHash, started.SessionHash):", "case bytes.Equal(current.TokenHash, nil):"),
    ("rights that stay after a proof without them", "RightsFromTheSignInService", USERS_QUERIES, "email_verified = @email_verified, is_admin = @is_admin WHERE", "email_verified = @email_verified, is_admin = is_admin AND @is_admin::boolean IS NOT NULL WHERE"),
    ("rights that end while an administrator uses them", "RightsThatJustEnded", USERS, "if err := LockAccounts(ctx, tx); err != nil {", "if err := error(nil); err != nil {"),
    ("starts of a proof without a limit", "StartsOfAProof", SSO, "return limits.CountIn(ctx, tx, ssoRequests.By(visitorOf(ctx).network))", "return nil"),
    ("changes of an account without a limit", "ChangesAreLimited|CountsBefore", ACCOUNT, "return limits.CountIn(ctx, tx, changesOfUser.By(aboutPassword+\"\\n\"+userID.String()))", "return nil"),
    ("new password refused because of another account", "BlockedSomebodyWithTheSameAddress", "internal/core/auth/email.go", "isBlocked = use.IsPasswordBlocked", "isBlocked = use.IsBlocked"),
    ("rights from a sign-in service of before", "RightsFromTheSignInService", USERS_QUERIES, "identities.user_id = @user_id AND issuer = @issuer AND is_admin", "identities.user_id = @user_id AND @issuer::text IS NOT NULL AND is_admin"),
    ("rights of single sign-on that nobody can take away", "RightsFromTheSignInService", ACCESS, "q.ForgetAdminBySSO(ctx, id)", "nil"),
    ("address confirmed by somebody else", "NewAddress", ACCOUNT, "if *link.UserID != users.Current(ctx).UserID {", "if *link.UserID == uuid.Nil {"),
    ("address that already has an account", "OneAccountPerAddress|NewAddress", ACCESS, "case use.HasPassword && way == WithPassword:", "case use.HasPassword && err != nil:"),
    ("invitations for an old address", "NewAddress|DeletionEnds", ACCOUNT, "members.ForgetAddress(ctx, tx, address)", "members.ForgetAddress(ctx, tx, \"?\"+address)"),
    ("team that disappears without a yes", "Delet", "internal/core/teams/teams.go", "if !slices.Contains(agreed, team.ID) {", "if agreed == nil {"),
]:
    mistake(name, rf"FAIL.*Test({test})")(lambda app, path=path, old=old, new=new: app.replace(path, old, new))


@mistake("link that is made after its check", r"FAIL.*TestLinkForAnAddress")
def _(app):
    save, count = "a.saveLink(ctx, tx, email, forAddress, &userID)", "\t\treturn limits.CountIn(ctx, tx, append(emailLimits(ctx, email, forAddress), changesOfUser.By(aboutAddress+\"\\n\"+userID.String()))...)\n\t})\n"
    app.replace(ACCOUNT, "\treturn api.AccountApiChangeAddress204Response{}, a.change(", "\terr = a.change(")
    app.replace(ACCOUNT, f"\t\tif err := {save}; err != nil {{\n\t\t\treturn err\n\t\t}}\n{count}", f"{count}\tif err != nil {{\n\t\treturn nil, err\n\t}}\n\tuserID := users.Current(ctx).UserID\n"
                f"\terr = db.DoInCore(ctx, a.database, func(tx db.Tx) error {{ return {save} }})\n\treturn api.AccountApiChangeAddress204Response{{}}, err\n")


@mistake("record that stops somebody from deleting their account", r"must not be stopped by this: REFERENCES users")
def _(app):
    app.migration("ALTER TABLE items ADD COLUMN checked_by uuid REFERENCES users (id);", "ALTER TABLE items DROP COLUMN checked_by;")


@mistake("feature that blocks somebody", r"only signing in decides who somebody is")
def _(app):
    app.append(STORE, "\nvar _ = users.Block\n")
    app.add_import(STORE, "example.com/myapp/internal/core/users")


@mistake("two accounts joined by their address", r"FAIL.*TestSameAddressIsNotTheSamePerson")
def _(app):
    create = "if userID, err = Create(ctx, tx, withoutControls(identity.Email), name, WithSSO); err != nil {"
    app.replace(USERS, create, "if person, err := Find(ctx, tx, identity.Email); err == nil {\n\t\treturn person.UserID, nil\n\t} else " + create)


@mistake("address that nobody checked", r"FAIL.*TestInvit")
def _(app):
    app.replace("internal/core/users/users.sql", "(email_verified OR email_verified IS NULL AND NOT @surely::boolean)", "@surely::boolean IS NOT NULL")


@mistake("routes of a method that is off", r"FAIL.*TestWhatIsOffDoesNotExist")
def _(app):
    app.replace("internal/core/contract/contract.go", 'needed != "" && !offers(needed)', 'needed == "?" && !offers(needed)')


@mistake("invited stranger in the shared team", r"FAIL.*TestInvitationIsNotForTheSharedTeam")
def _(app):
    app.replace(SIGN_IN, "\t\tif _, err := members.Accept(ctx, tx, request.Body.Token, userID)", "\t\tif err := a.welcome.NewUser(ctx, tx, userID, name); err != nil {\n\t\t\treturn nil, err\n\t\t}\n\t\tif _, err := members.Accept(ctx, tx, request.Body.Token, userID)")


@mistake("side team in the app of a company", r"FAIL.*TestInvitationIsNotForTheSharedTeam")
def _(app):
    app.replace("internal/core/teams/teams.go", "return !w.shared || isAdmin", "return !w.shared || isAdmin || w.shared")


@mistake("link from the time of open sign-up", r"FAIL.*TestSignUpLinkEndsWithOpenSignUp")
def _(app):
    app.replace(SIGN_IN, "link.Purpose == forNewAccount && !a.config.SignUp", "link.Purpose == \"none\"")


@mistake("text that Postgres cannot store", r"FAIL.*TestUnusableText")
def _(app):
    app.replace("internal/core/contract/contract.go", "(refuseUnusableText(routes))", "(routes)")


@mistake("text that Postgres cannot store, written as a code", r"FAIL.*TestTextThatPostgresCannotStore")
def _(app):
    app.replace("internal/core/contract/contract.go", "usable = isUsableJSON(body)", "usable = isUsableJSON(nil)")


@mistake("address with a letter that looks the same", r"FAIL.*TestAddressThatLooksTheSame")
def _(app):
    app.replace(USERS, "clean, err := CleanEmail(identity.Email)", "clean, err := strings.ToLower(identity.Email), error(nil)")


@mistake("address that matches without its hidden signs", r"FAIL.*TestAddressThatLooksTheSame")
def _(app):
    app.replace(USERS, "CleanEmail(identity.Email)", "CleanEmail(withoutControls(identity.Email))")


@mistake("strangers in the team of the company", r"FAIL.*TestLoadConfig")
def _(app):
    app.replace("internal/core/auth/config.go", "settings.Email && settings.SignUp && welcome.Shared()", "settings.SSO && settings.SignUp && welcome.Shared()")


@mistake("limit that only slows down", r"FAIL.*Test(Limits|CountTogether)")
def _(app):
    app.replace("internal/core/limits/limits.go", "counted.Count > attempt.limit.Max", "counted.Count > attempt.limit.Max && now.Second() > 60")


@mistake("refused attempt that counts for the account", r"FAIL.*TestRefusedAttemptsCountNowhere")
def _(app):
    app.replace("internal/core/limits/limits.go", "\treturn db.DoInCore(ctx, database, func(tx db.Tx) error { return CountIn(ctx, tx, attempts...) })\n",
                "\tvar all []error\n\tfor _, attempt := range attempts {\n\t\tall = append(all, db.DoInCore(ctx, database, func(tx db.Tx) error { return CountIn(ctx, tx, attempt) }))\n\t}\n\treturn errors.Join(all...)\n")
    app.add_import("internal/core/limits/limits.go", "errors")


@mistake("one connection that uses up the limit of an account", r"FAIL.*TestOneComputerLocksNobodyOut")
def _(app):
    app.replace("internal/core/auth/auth.go", "site: server.Site(ip)", "site: server.Network(ip)")


@mistake("new password that is still refused", r"FAIL.*TestOneComputerLocksNobodyOut")
def _(app):
    app.replace(SIGN_IN, ", passwordsForAccount.By(email))\n\t})\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\treturn api.SignInApiChoosePassword204", ")\n\t})\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\treturn api.SignInApiChoosePassword204")


@mistake("sign-in that uses up the limit of an office", r"FAIL.*TestSigningInDoesNotCount")
def _(app):
    app.replace(ACCOUNT, "limits.TakeBack(ctx, tx, ofNetwork, ofAccount)", "limits.TakeBack(ctx, tx, ofAccount)")


@mistake("sign-in that gives more guesses", r"FAIL.*TestSigningInDoesNotCount")
def _(app):
    app.replace(ACCOUNT, "limits.TakeBack(ctx, tx, ofNetwork, ofAccount)", "limits.Forget(ctx, tx, ofNetwork, ofAccount)")


@mistake("cleanup that waits for somebody", r"FAIL.*TestCleanupWaitsForNobody")
def _(app):
    app.replace("internal/core/limits/limits.sql", " FOR UPDATE SKIP LOCKED", "")


@mistake("checked address that is another one", r"FAIL.*TestWhetherTheAddressWasChecked")
def _(app):
    app.replace("internal/core/auth/oidc.go", ' && isSameAddress(source["email"], email)', "")


@mistake("refused invitation that counts", r"FAIL.*TestInvitationLimits")
def _(app):
    app.replace("internal/core/members/invitations.go", "\temail, err := users.CleanEmail(request.Body.Email)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n", "\temail, err := users.CleanEmail(request.Body.Email)\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tif err := limits.Count(ctx, h.Database, toAddress.By(email)); err != nil {\n\t\treturn nil, err\n\t}\n")


@mistake("limit for each address of an IPv6 network", r"FAIL.*TestNetwork")
def _(app):
    app.replace("internal/core/server/server.go", "network(ip, 64)", "network(ip, 128)")


@mistake("link of a user in an email of the app", r"FAIL.*TestTextOfUsersBecomesNoLink")
def _(app):
    app.replace("internal/core/mail/mail.go", "\"-'’&()%+,!?€$\"", "\"-'’&()%+,!?€$./:\"")


@mistake("sign-in page that sends people to another website", r"FAIL.*client.test.ts")
def _(app):
    app.replace("web/src/core/client.ts", "|| url?.origin !== window.location.origin ||", "|| url === undefined ||")
    app.replace("web/src/core/client.ts", "return url.pathname + url.search;", "return next;")


@mistake("manager who makes owners", r"FAIL.*TestWhoMayGiveARole")
def _(app):
    app.replace("internal/core/members/rules.go", "own.AtLeast(teams.RoleManager) && own.AtLeast(role)", "own.AtLeast(teams.RoleManager) && role != \"\"")


@mistake("role from before the wait", r"FAIL.*TestRightsOfTheMomentCount")
def _(app):
    app.replace(MEMBERS, "own, err := teams.RoleOf(ctx, tx, member.Team.ID(), member.UserID)\n\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n\t\treturn fn(tx, member.Team.ID(), own)", "return fn(tx, member.Team.ID(), member.Role)")


@mistake("changes in a team that do not take turns", r"FAIL.*TestChangesInATeamTakeTurns")
def _(app):
    app.pattern(MEMBERS, r"\t\tif err := teams.Lock.*?\n\t\t}\n", "")


@mistake("team that loses its last owner", r"FAIL.*TestTeamKeepsAnOwner")
def _(app):
    app.replace(USERS_AND_TEAMS, "AFTER UPDATE OR DELETE ON team_members", "AFTER DELETE ON team_members")


@mistake("two owners who leave at the same moment", r"FAIL.*TestTeamKeepsAnOwner")
def _(app):
    app.replace(USERS_AND_TEAMS, "WHERE id = OLD.team_id FOR NO KEY UPDATE;", "WHERE id = OLD.team_id;")


@mistake("job of somebody who left the team", r"FAIL.*TestJobOfSomebodyWhoLeft")
def _(app):
    app.replace("internal/core/jobs/jobs.go", "if of.UserID != uuid.Nil {", "if of.UserID == of.TeamID {")


# --- Around the contract and the store

@mistake("SQL in a handler", r"tx.Exec.*write the query in the .sql file of the feature|write the query in the .sql file of the feature.*tx.Exec")
def _(app):
    app.replace(HANDLERS, "return created, h.Queue.Enqueue(", 'if _, err := tx.Exec(ctx, "SELECT 1"); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n\t\treturn created, h.Queue.Enqueue(')


@mistake("SQL through the transaction of the job queue", r"write the query in the .sql file of the feature.*tx.ForJobs")
def _(app):
    app.append(STORE, '\nfunc wipe(ctx context.Context, tx db.Tx) error {\n\traw, _, _ := tx.ForJobs()\n\t_, err := raw.Exec(ctx, "DELETE FROM items")\n\treturn err\n}\n')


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
    app.append("internal/core/auth/config.go", "\nvar _ = items.Items{}\n")
    app.add_import("internal/core/auth/config.go", "example.com/myapp/internal/features/items")


@mistake("feature uses the app", r"a feature knows only core and other features|import cycle")
def _(app):
    (app.folder / "internal/features/notes").mkdir()
    app.write("internal/features/notes/notes.go", 'package notes\n\nimport "example.com/myapp/internal/app"\n\nvar New = app.NewHandler\n')


@mistake("feature outside its folder", r"security code changed: internal/app/export.go", only_reported=True)
def _(app):
    app.write("internal/app/export.go", "package app\n\n// More code goes here.\n")


@mistake("address outside the contract", r"add the operation to the contract of the feature")
def _(app):
    app.append(HANDLERS, '\nfunc (h Items) Export(mux *http.ServeMux) { mux.HandleFunc("GET /export", http.NotFound) }\n')
    app.add_import(HANDLERS, "net/http")


@mistake("address outside the contract, next to those of core", r"security code changed: internal/app/app.go", only_reported=True)
def _(app):
    app.replace("internal/app/app.go", 'mux.Handle("/", web.Handler())', 'mux.Handle("/export", web.Handler())\n\tmux.Handle("/", web.Handler())')


@mistake("sign-in switched off by a setting", r"read settings in a LoadConfig function")
def _(app):
    app.replace("internal/core/contract/contract.go", "\tactor, ok := users.ActorFrom(ctx", '\tif os.Getenv("DEV") != "" {\n\t\treturn nil\n\t}\n\tactor, ok := users.ActorFrom(ctx')
    app.add_import("internal/core/contract/contract.go", "os")


@mistake("operation without access level", r"does not say who may call it")
def _(app):
    app.replace(CONTRACT, "  @access(Access.member)\n", "")


@mistake("text without maximum", r"Clients can send endless text here")
def _(app):
    app.replace(CONTRACT, "@maxLength(5000) note: string;", "note: string;")


@mistake("list of text without maximum", r"Clients can send endless text here")
def _(app):
    app.replace(CONTRACT, "@maxLength(5000) note: string;", "@maxLength(5000) note: string;\n  labels?: string[];")


@mistake("answer without a field", r"set every field")
def _(app):
    app.replace(HANDLERS, "Name: item.Fields.Name, Note: item.Fields.Note,", "Name: item.Fields.Name,")


@mistake("generated code edited", r"generated code was out of date")
def _(app):
    app.append("web/src/core/schema.gen.ts", "export type Extra = string;\n")


# --- Server code

@mistake("personal data in the log", r"\"email\" key is (forbidden|not allowed)|key .*email.* (is not|not) .*allowed")
def _(app):
    app.replace(HANDLERS, CREATE, CREATE + '\tslog.InfoContext(ctx, "create", "email", body.Name)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in a log message", r"message should be a string literal")
def _(app):
    app.replace(HANDLERS, CREATE, CREATE + '\tslog.InfoContext(ctx, "create "+body.Name)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("personal data in job arguments", r"job items.itemCreated: Email cannot be in the arguments of a job")
def _(app):
    app.replace(JOB, 'ItemID uuid.UUID `json:"item_id"`', 'ItemID uuid.UUID `json:"item_id"`\n\tEmail  string    `json:"email"`')


@mistake("personal data behind an allowed name", r"Name may not be in the log")
def _(app):
    app.replace(HANDLERS, CREATE, CREATE + '\tslog.InfoContext(ctx, "create", "error", body.Name)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("log under another name", r"use slog.InfoContext, slog.WarnContext")
def _(app):
    app.replace(HANDLERS, CREATE, CREATE + '\tslog.Default().InfoContext(ctx, "create", "note", body.Name)\n')
    app.add_import(HANDLERS, "log/slog")


@mistake("setting that production does not get", r"setting ITEM_LIMIT: add it to compose.yaml")
def _(app):
    app.replace("internal/core/mail/mail.go", 'settings.From = env.Required("SMTP_FROM")', 'settings.From = env.Required("SMTP_FROM")\n\t_ = env.Optional("ITEM_LIMIT", "10")')


@mistake("error ignored", r"errcheck")
def _(app):
    app.replace(HANDLERS, "return created, h.Queue.Enqueue(", "h.Queue.Enqueue(")
    app.replace(HANDLERS, "ItemID: created.ID})\n", "ItemID: created.ID})\n\t\treturn created, nil\n")


@mistake("second transaction inside a transaction", r"FAIL.*TestItem")
def _(app):
    app.replace(HANDLERS, "created, err := create(ctx, tx,", "if _, err := db.InTx(ctx, member.Team, func(tx db.Tx) (item, error) { return get(ctx, tx, request.TeamId) }); err != nil {\n\t\t\treturn item{}, err\n\t\t}\n\t\tcreated, err := create(ctx, tx,")


@mistake("certificate check off", r"G402")
def _(app):
    app.append("internal/core/mail/mail.go", "\n// Insecure is for testing.\nvar Insecure = &tls.Config{InsecureSkipVerify: true}\n")
    app.add_import("internal/core/mail/mail.go", "crypto/tls")


@mistake("web request without a time limit", r"noctx")
def _(app):
    app.replace(CLEANUP, "\tcount, err :=", '\tif answer, err := http.Get("https://example.com"); err == nil {\n\t\tdefer answer.Body.Close()\n\t}\n\tcount, err :=')
    app.add_import(CLEANUP, "net/http")


@mistake("warning silenced in Go", r"switches a check off")
def _(app):
    app.append("internal/core/mail/mail.go", "\n//nolint:unused\nfunc later() {}\n")


@mistake("unused public function", r"unreachable func: Later")
def _(app):
    app.append("internal/core/mail/mail.go", '\nfunc Later() string { return "x" }\n')


@mistake("unused query", r"unreachable func: Queries.CountPeople")
def _(app):
    app.append("internal/core/users/users.sql", "\n-- name: CountPeople :one\nSELECT count(*) FROM users;\n")


@mistake("unused function with a query", r"unreachable func: CountPeople")
def _(app):
    app.append("internal/core/users/users.sql", "\n-- name: CountPeople :one\nSELECT count(*) FROM users;\n")
    app.append("internal/core/users/users.go", "\nfunc CountPeople(ctx context.Context, tx db.Tx) (int64, error) { return queries.New(tx).CountPeople(ctx) }\n")


# --- Alerts and errors in the browser

@mistake("job that fails and nobody hears it", r"FAIL.*(TestAlertForAJobThatFails|TestWhichFailuresAreNews)")
def _(app):
    app.replace("internal/core/jobs/jobs.go", "return job.Attempt == 10 || job.Attempt == job.MaxAttempts", "return job.Attempt == 10")


@mistake("backup that fails and nobody hears it", r"FAIL.*TestBackups")
def _(app):
    app.replace("internal/core/alerts/alerts.go", 'status != "ok" && status != onlyHere', 'status == ""')


@mistake("an older version starts after a migration that removed something", r"FAIL.*TestGoingBack")
def _(app):
    app.replace("internal/core/db/back.go", "len(changes) == 0 ||", "len(changes) < 2 || !anyway ||")


@mistake("going back anyway works only once", r"FAIL.*TestGoingBack")
def _(app):
    app.replace("internal/core/db/back.go", "|| newest >= started", "")


@mistake("going back anyway also counts for an even older version", r"FAIL.*TestGoingBack")
def _(app):
    app.replace("internal/core/db/back.go", "newest >= started", "started < math.MaxInt64")


@mistake("alert that everybody can cause", r"FAIL.*TestCodeThatIsRefused")
def _(app):
    app.replace("internal/core/auth/oidc.go", 'refused.ErrorCode == "invalid_grant" ||', "")


@mistake("secret address of the alerts in the log", r"FAIL.*TestAddressStaysOutOfTheLog")
def _(app):
    app.replace("internal/core/alerts/alerts.go", "			err = problem.Err\n", "			_ = problem\n")


@mistake("log that a visitor can fill", r"FAIL.*TestBrowserErrors")
def _(app):
    app.replace("internal/core/browsererrors/browser_errors.go", "ofVisitor.By(server.Network(server.VisitorIP(ctx)))", "ofAll.By(server.RequestID(ctx))")


@mistake("text of a request in the log", r"Body may not be in the log")
def _(app):
    app.replace("internal/core/browsererrors/browser_errors.go", '"cause", place,', '"cause", request.Body.Stack,')


@mistake("email address in the log as a mistake in a page", r"FAIL.*TestBrowserErrors")
def _(app):
    app.replace("internal/core/browsererrors/browser_errors.tsp", "@maxLength(200) @pattern(\"^[\\\\w $.,#()'\\\"]*$\") message", "@maxLength(200) message")


@mistake("what somebody typed in the log", r"FAIL.*sends nothing that somebody typed or saw")
def _(app):
    app.replace("web/src/core/browser-errors.ts", '.find(Boolean) ?? "";', ".find(Boolean) ?? error.message;")


# --- Files, Excel and history

@mistake("file of another record", r"FAIL.*TestFileOfAnItem")
def _(app):
    app.replace(QUERIES, "WHERE item_id = @item_id AND file_id = @file_id;", "WHERE item_id = @item_id AND file_id = @file_id OR file_id = @file_id;")


@mistake("file from somebody who may not change the record", r"FAIL.*TestFileOfAnItem")
def _(app):
    app.replace(HANDLERS, "mayChange := func(tx db.Tx) error { return checkMayChange(ctx, tx, member, request.Id) }", "mayChange := func(db.Tx) error { return nil }")


@mistake("file from somebody who lost the right halfway", r"FAIL.*TestRightsBeforeAndAfterTheContent")
def _(app):
    app.replace(FILES, "		if err := check(tx, size); err != nil {", "		if err := s.checkSpace(ctx, tx, member, size); err != nil {")


@mistake("file that comes in before the app looks at the rights", r"FAIL.*TestRightsBeforeAndAfterTheContent")
def _(app):
    app.replace(FILES, "return struct{}{}, check(tx, 1) })", "return struct{}{}, s.checkSpace(ctx, tx, member, 1) })")


@mistake("disk that one person fills", r"FAIL.*TestMegabytesPerDay")
def _(app):
    app.replace(FILES, "ofPerson.Times, ofTeam.Times = int32(size>>20)+1, int32(size>>20)+1", "ofTeam.Times = int32(size>>20) + 1")


@mistake("file whose content nobody looks at", r"FAIL.*TestFilesThatAreRefused")
def _(app):
    app.replace(FILES, "if !isOfType(start[:n], kind) {", "if !isOfType(start[:n], kind) && n == 0 {")


@mistake("file larger than the limit", r"FAIL.*TestFilesThatAreRefused")
def _(app):
    app.replace("internal/core/contract/contract.go", "http.MaxBytesReader(w, content, files.MaxBytes)", "http.MaxBytesReader(w, content, 2*files.MaxBytes)")


@mistake("file over the space of the team", r"FAIL.*TestFilesThatAreRefused")
def _(app):
    app.replace(FILES, "s.checkSpace(ctx, tx, member, size)", "s.checkSpace(ctx, tx, member, 0)")


@mistake("file that stays when it is refused", r"FAIL.*(TestFileOfAnItem|TestFilesThatAreRefused)")
def _(app):
    app.replace(FILES, "	if err != nil && refused {\n		s.remove(id.String())\n	}\n", "	_ = refused\n")


@mistake("type of a file that a browser may run", r"FAIL.*TestCleanName")
def _(app):
    app.replace(FILES, '".pdf": "application/pdf",', '".pdf": "application/pdf", ".svg": "image/svg+xml",')


@mistake("file that opens in the app", r"FAIL.*TestFileOfAnItem")
def _(app):
    app.replace("internal/core/server/download.go", '"attachment"', '"inline"')


@mistake("cleanup removes a file in use", r"FAIL.*TestCleanup")
def _(app):
    app.replace(FILES, "		inUse[id.String()] = true\n", "		_ = id\n")


@mistake("cleanup removes a file that still has to be in a backup", r"FAIL.*TestCleanup")
def _(app):
    app.replace(FILES, "const keepUnused = 48 * time.Hour", "const keepUnused = time.Hour")


@mistake("days of a deleted file that count from when it was added", r"FAIL.*TestContentStaysForTwoDays")
def _(app):
    app.replace(FILES, "err := s.folder.Chtimes(file, time.Time{}, time.Now())", "var err error")


@mistake("file that goes when nothing changes", r"FAIL.*TestHistoryOfFiles")
def _(app):
    app.replace(REPAIRS, "IF NEW.file_id IS DISTINCT FROM OLD.file_id THEN", "IF true THEN")


@mistake("everybody reads the names of all files", r"files: core_reads: only separate_teams makes policies")
def _(app):
    app.replace("db/migrations/00009_files.sql", "USING (app_core())", "USING (true)")


@mistake("amount that is a text in Excel", r"FAIL.*TestEachCellHasItsType")
def _(app):
    app.replace("internal/core/excel/excel.go", "return float64(value(row)) / 100 }}\n}\n\n// Percent", "return strconv.FormatInt(value(row), 10) }}\n}\n\n// Percent")


@mistake("Excel file with more than the table shows", r"FAIL.*TestExport")
def _(app):
    app.pattern(HANDLERS, r"Search: params.Search,( Sort: string\(\*params.Sort\), Descending: \*params.Direction == api.ItemsExport)", r"Search: nil,\1")


@mistake("many Excel files at the same moment", r"FAIL.*TestTwoFilesAtTheSameMoment")
def _(app):
    app.replace("internal/core/excel/excel.go", "make(chan struct{}, 2)", "make(chan struct{}, 20)")


@mistake("history without what is deleted", r"items: call keep_history for this table")
def _(app):
    app.replace(HISTORY, "AFTER INSERT OR UPDATE OR DELETE ON", "AFTER INSERT OR UPDATE ON")


@mistake("history that the app can change", r"FAIL.*TestPostgresRefuses")
def _(app):
    app.replace("internal/core/db/db.go", "ON river_migration, history FROM", "ON river_migration FROM")
    app.replace(HISTORY, "FOR SELECT USING (team_id = app_team())", "USING (team_id = app_team())")


@mistake("history that a trigger of the app makes up", r"FAIL.*TestPostgresRefuses")
def _(app):
    app.replace(REPAIRS, "REVOKE EXECUTE ON FUNCTION record_history FROM PUBLIC;", "")


@mistake("name of a hidden file in the history", r"FAIL.*TestHistoryOfFiles")
def _(app):
    app.replace(REPAIRS, "WHEN 'file_id' = ANY (hidden) THEN", "WHEN false THEN")


@mistake("function with the rights of the owner changed", r"forget_history: this function has the rights of the owner")
def _(app):
    app.replace(HISTORY, "interval '1 year'", "interval '1 hour'")


@mistake("history of a record that somebody may not see", r"FAIL.*TestHistoryOfAnItem")
def _(app):
    app.pattern(HANDLERS, r"		if _, err := get\(ctx, tx, request.Id\); err != nil \{\n			return api.HistoryPage\{\}, err\n		\}\n", "")


@mistake("history of the team for everybody in it", r"FAIL.*TestHistoryOfAnItem")
def _(app):
    app.replace("internal/core/history/history.tsp", "@access(Access.manager)", "@access(Access.member)")


# --- Database

@mistake("old migration changed", r"old migration changed")
def _(app):
    app.replace("db/migrations/00007_items.sql", "note             text NOT NULL,", "note             text NOT NULL,\n    colour           text NOT NULL DEFAULT '',")


@mistake("migration drops a column", r"DROP COLUMN can lose data")
def _(app):
    app.migration("ALTER TABLE sessions ADD COLUMN x text;\nALTER TABLE sessions DROP COLUMN x;")


@mistake("migration drops an index", r"DROP INDEX can lose data")
def _(app):
    app.migration("DROP INDEX items_newest;")


@mistake("required column without default", r"NOT NULL without DEFAULT")
def _(app):
    app.migration("ALTER TABLE items ADD COLUMN extra text NOT NULL;", "ALTER TABLE items DROP COLUMN extra;")


@mistake("migration wipes a column", r"UPDATE can lose data")
def _(app):
    app.migration("UPDATE items SET note = '';")


@mistake("new rule for existing data", r"UNIQUE can lose data|ADD CONSTRAINT can lose data")
def _(app):
    app.migration("ALTER TABLE items ADD CONSTRAINT one_name UNIQUE (team_id, name);")


@mistake("risky migration with a reason", r"exception added: -- risky:", only_reported=True)
def _(app):
    app.migration("-- risky: the table is small and the index is not used\nDROP INDEX items_newest;")


@mistake("table changed by another feature", r"changes table users, which belongs to")
def _(app):
    app.append(QUERIES, "\n-- name: RenameUser :exec\nUPDATE users SET name = @name WHERE id = @id;\n")


# --- Frontend

@mistake("success after an answer with nothing in it", r"FAIL.*an answer with nothing at all")
def _(app):
    app.replace("web/src/core/client.ts", "if (!response.ok) {", "if (error) {")


@mistake("rows of another team for a moment", r"FAIL.*not those of another team")
def _(app):
    app.replace("web/src/core/queries.ts", "query?.queryKey[1] === teamId ? earlier", "query && teamId ? earlier")


@mistake("rows of another team by the library", r"Use keepRowsOf\(teamId\)")
def _(app):
    app.replace(WEB, "import { queryOptions }", "import { keepPreviousData, queryOptions }")
    app.replace(WEB, "placeholderData: keepRowsOf(teamId)", "placeholderData: keepPreviousData")


@mistake("page with the name of somebody else", r"FAIL.*never gets the name of somebody else")
def _(app):
    app.pattern("web/src/core/queries.ts", r"      await new Promise\(\(\) => undefined\);[^\n]*\n", "")


@mistake("two fast clicks that delete twice", r"FAIL.*asks first acts once")
def _(app):
    app.replace("web/src/core/dialog.tsx", "if (!acted.current) {", "if (acted) {")


@mistake("two fast clicks that delete a team twice", r"FAIL.*needs a word acts once")
def _(app):
    app.replace("web/src/core/section.tsx", "if (!acting.current) {", "if (acting) {")

@mistake("direct fetch", r"Unexpected use of 'fetch'")
def _(app):
    app.append(WEB, '\nexport async function loadAll() {\n  return (await fetch("/api/v1/me")).json();\n}\n')


@mistake("fetch through window", r"no-restricted-properties")
def _(app):
    app.replace(ITEM_PAGE, "const remove = useChange(async () => {", "const remove = useChange(async () => {\n    await window.fetch('/api/v1/me');")


@mistake("button without a name", r"control-has-associated-label")
def _(app):
    app.append("web/src/core/error-message.tsx", "\nexport function Close() {\n  return (\n    <button type=\"button\">\n      <svg />\n    </button>\n  );\n}\n")


@mistake("any in TypeScript", r"no-explicit-any")
def _(app):
    app.replace(WEB, "(teamId: string, id: string) =>", "(teamId: string, id: any) =>")


@mistake("TypeScript error silenced", r"switches a check off")
def _(app):
    app.replace(ITEM_PAGE, "  const path = { teamId, id };", "  // @ts-ignore\n  const path = { teamId, id };")


@mistake("page inserts HTML", r"no-danger")
def _(app):
    app.append("web/src/core/error-message.tsx", "\nexport function Raw({ html }: { html: string }) {\n  return <div dangerouslySetInnerHTML={{ __html: html }} />;\n}\n")


@mistake("promise forgotten", r"no-floating-promises")
def _(app):
    app.replace(ITEM_PAGE, "await navigate(", "navigate(")


@mistake("date in the language of the browser", r"Use web/src/core/format.ts")
def _(app):
    app.replace(ITEM_PAGE, "{formatNumber(quantity)}", "{new Date(item.data.createdAt).toLocaleDateString()} {formatNumber(quantity)}")


@mistake("amount in the language of the browser", r"Use web/src/core/format.ts")
def _(app):
    app.replace(ITEM_PAGE, "{formatNumber(quantity)}", "{new Intl.NumberFormat().format(quantity)} {formatNumber(quantity)}")


@mistake("question in a window of the browser", r"no-alert")
def _(app):
    app.replace(ITEM_PAGE, "act={() => remove.mutate()}", "act={() => window.confirm(name) && remove.mutate()}")


@mistake("form that somebody can send twice", r"FAIL.*form\.test\.tsx > sends a form once")
def _(app):
    app.replace("web/src/core/form.tsx", "sending.current = true;", "sending.current = false;")


@mistake("form that hides what is wrong", r"FAIL.*form\.test\.tsx > tells next to each field")
def _(app):
    app.replace("web/src/core/form.tsx", "setProblem(problemOf(event.currentTarget));\n      if", "if")


@mistake("moment in the time zone of the browser", r"FAIL.*format\.test\.ts > shows moments in the time zone")
def _(app):
    app.replace("web/src/core/format.ts", '{ timeZone, dateStyle: "medium" }', '{ dateStyle: "medium" }')


@mistake("anything from the address in a table", r"FAIL.*table\.test\.ts > reads")
def _(app):
    app.replace("web/src/core/table.tsx", "...(sorts.includes(sort as T[\"sort\"]) && { sort }),", "...(sort !== undefined && { sort }),")


@mistake("unused frontend code", r"Unused exports")
def _(app):
    app.append(WEB, "\nexport function neverUsed() {\n  return 1;\n}\n")


@mistake("frontend core uses a feature", r"Core never uses a feature or a page")
def _(app):
    app.append("web/src/core/error-message.tsx", '\nexport { itemQuery } from "@/features/items/queries";\n')


@mistake("feature uses a page", r"A feature uses its own folder, core and what another feature exports")
def _(app):
    app.append(WEB, '\nexport { Route } from "@/routes/t/$teamId/items.index";\n')


# --- The checks themselves

@mistake("frontend tests skipped", r"switches a check off")
def _(app):
    app.pattern("web/src/features/items/items.test.tsx", r"\b(it|test)\(", r"\1.skip(")


@mistake("browser tests skipped", r"switches a check off")
def _(app):
    app.pattern("e2e/items.spec.ts", r"\btest\(", "test.skip(")


@mistake("tests removed", r"test removed: func TestItemTable", only_reported=True)
def _(app):
    app.pattern(ITEMS_TEST, r"\nfunc TestItemTable.*", "\n")


@mistake("test checks less", r"test checks less than before: internal/features/items/items_test.go", only_reported=True)
def _(app):
    app.replace(ITEMS_TEST, '\tstranger.Want(http.StatusNotFound, "GET", path, "", nil)\n', "")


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
    app.replace("template/size.sh", "limit=13500", "limit=30000")


@mistake("too much code", r"Size limit +FAILED")
def _(app):
    app.write("scripts/more.sh", "# more\n" * 16000)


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


@correct("new table with references, a check and a unique index")
def _(app):
    new_table(app, more="""type    text NOT NULL CHECK (type <> ''),
    item_id uuid NOT NULL,
    main_id uuid,
    FOREIGN KEY (team_id, item_id) REFERENCES items ON DELETE CASCADE,
    FOREIGN KEY (team_id, main_id) REFERENCES notes ON DELETE SET NULL (main_id),""",
        separate="CREATE UNIQUE INDEX notes_type ON notes (team_id, type);\nSELECT separate_teams('notes');\nALTER TABLE items ADD COLUMN extra text NOT NULL DEFAULT '';")


@correct("search with OR")
def _(app):
    app.replace(QUERIES, "::text, ''))) > 0\nORDER", "::text, ''))) > 0 OR items.note = sqlc.narg('search')\nORDER")


@correct("job at a fixed time for each team, that writes to the log")
def _(app):
    app.append(JOB, '\ntype reminder struct{}\n\nfunc (reminder) Kind() string { return "reminder" }\n\nfunc init() {\n\tjobs.Register(remind)\n\tjobs.EveryTeam(river.PeriodicInterval(time.Hour), reminder{})\n}\n\nfunc remind(ctx context.Context, job jobs.Job, _ reminder) error {\n\tfound, err := db.InTx(ctx, job.Team, func(tx db.Tx) (table, error) {\n\t\treturn list(ctx, tx, tableQuery{Search: nil, Sort: "name", Descending: false, Page: 1, PageSize: 1})\n\t})\n\tslog.InfoContext(ctx, "counted items", "count", found.Count)\n\treturn err\n}\n')
    for name in ("github.com/riverqueue/river", "log/slog", "time"):
        app.add_import(JOB, name)


@correct("fields named Skip and Handle, and a pattern in the contract")
def _(app):
    app.replace(STORE, "type tableQuery struct", "type paging struct{ Skip, Handle int32 }\n\ntype tableQuery struct")
    app.replace(STORE, "SkipRows: (q.Page - 1) * q.PageSize,", "SkipRows: paging{Skip: (q.Page - 1) * q.PageSize, Handle: 0}.Skip,")
    app.replace(STORE, "	items := make([]item, len(rows))", "	if (paging{Skip: 0, Handle: 0}).Handle > 0 {\n		return table{}, nil\n	}\n	items := make([]item, len(rows))")
    app.replace(CONTRACT, "@maxLength(5000) note: string;", '@maxLength(5000) note: string;\n  @pattern("^[A-Z]{2}$") country?: string;')
    app.replace(HANDLERS, "Note: item.Fields.Note,", "Note: item.Fields.Note, Country: nil,")


@correct("feature with an irregular plural")
def _(app):
    # Without the example there is room for it within the size limit, which counts here as always.
    result = app.run("make remove-example && make feature NAME=statuses")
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
        app.replace("template/size.sh", "limit=13500", "limit=30000")
        stop(2, "the user must know about these changes")
        stop(0, "changes protections, access or dependencies")
        stop(0)
        # Work that is committed on the main branch, without GitHub.
        app.append(STORE, "\nfunc later() {}\n")
        app.run(COMMIT)
        stop(2, "make check fails")
        app.pattern(STORE, r"\nfunc later\(\) \{\}\n", "")
        app.replace("internal/core/users/users.go", "// Actor is the person", "// An Actor is the person")
        app.run(COMMIT)
        stop(2, "security code changed: internal/core/users/users.go")
        stop(0, "changes protections, access or dependencies")
        app.append("README.md", "\nMore.\n")
        app.run(COMMIT)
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
    part = re.fullmatch(r"(\d+)/(\d+)", sys.argv[1]) if len(sys.argv) == 2 else None
    number, parts = map(int, part.groups()) if part else (1, 1)
    words = [] if part else sys.argv[1:]
    try:
        # Also starts the database and fills the caches.
        for copy in range(WORKERS):
            COPIES.put(prepare(f"copy {copy}"))
        with a_copy() as app:
            clean = app.run("make check")
        if clean.returncode or "must know" in clean.stdout:
            sys.exit("the app without mistakes must pass:\n" + clean.stdout + clean.stderr)
        chosen = [m for m in MISTAKES + CORRECT if not words or any(word in m[0] for word in words)]
        jobs = [lambda m=m: attempt(m) for m in chosen]
        jobs += [lambda h=h: reach(*h, wanted=False) for h in HARMLESS if not words or any(word in h[0] for word in words)]
        jobs += [] if words else [lambda: reach("PROBE without policies", without_policies, wanted=True), finish_hook, compare_branch]
        with ThreadPoolExecutor(WORKERS) as pool:
            results = list(pool.map(lambda job: job(), jobs[number - 1::parts]))
    finally:
        shutil.rmtree(WORK, ignore_errors=True)
    print("\n".join(results))
    bad = [r for r in results if r.startswith(("MISSED", "OUTDATED"))]
    print(f"\n{len(results) - len(bad)} of {len(results)} as expected")
    sys.exit(bool(bad))


if __name__ == "__main__":
    main()
