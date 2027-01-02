package db_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/teams"
	"example.com/myapp/internal/core/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// The tables of a feature, as a migration would make them.
const tables = `
CREATE TABLE test_notes (
	team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
	id      uuid NOT NULL,
	body    text NOT NULL,
	PRIMARY KEY (team_id, id)
);
CREATE TABLE test_comments (
	team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
	id      uuid NOT NULL,
	note_id uuid NOT NULL,
	PRIMARY KEY (team_id, id),
	FOREIGN KEY (team_id, note_id) REFERENCES test_notes
);
CREATE TABLE test_forgotten (team_id uuid NOT NULL, body text NOT NULL);
SELECT separate_teams('test_notes'), separate_teams('test_comments'), keep_history('test_notes'), keep_history('test_comments', 'note_id');`

// theirs is the note of team B, which team A tries to reach.
var theirs = uuid.New()

func twoTeams(t *testing.T) (database *db.Database, a, b db.Team) { return twoTeamsWith(t, "") }

func twoTeamsWith(t *testing.T, more string) (database *db.Database, a, b db.Team) {
	t.Helper()
	database = testdb.NewWith(t, tables+more)
	team := func(name string) db.Team {
		user := testdb.NewUser(t, database, name, false).UserID
		id, err := db.InCore(t.Context(), database, func(tx db.Tx) (uuid.UUID, error) {
			return teams.Create(t.Context(), tx, name, user)
		})
		if err != nil {
			t.Fatal(err)
		}
		return database.Team(id, user)
	}
	a, b = team("a"), team("b")
	mustRun(t, a, "INSERT INTO test_notes (id, body) VALUES ($1, 'ours')", uuid.New())
	mustRun(t, b, "INSERT INTO test_notes (id, body) VALUES ($1, 'theirs')", theirs)
	return database, a, b
}

// run returns the number of rows that a statement returned or changed.
func run(t *testing.T, team db.Team, sql string, args ...any) (int64, error) {
	t.Helper()
	return db.InTx(t.Context(), team, func(tx db.Tx) (int64, error) {
		tag, err := tx.Exec(t.Context(), sql, args...)
		return tag.RowsAffected(), err
	})
}

func mustRun(t *testing.T, team db.Team, sql string, args ...any) {
	t.Helper()
	if count, err := run(t, team, sql, args...); err != nil || count != 1 {
		t.Fatalf("%s: got %d rows and error %v, want 1 row", sql, count, err)
	}
}

func TestQueriesReachOnlyTheirTeam(t *testing.T) {
	_, a, b := twoTeams(t)
	for name, test := range map[string]struct {
		sql  string
		args []any
		want int64
	}{
		"without a filter":       {"SELECT * FROM test_notes", nil, 1},
		"by the ID":              {"SELECT * FROM test_notes WHERE id = $1", []any{theirs}, 0},
		"OR true":                {"SELECT * FROM test_notes WHERE body = 'x' OR true", nil, 1},
		"filter in the ON":       {"SELECT * FROM teams LEFT JOIN test_notes ON test_notes.id = $1 WHERE test_notes.id IS NOT NULL", []any{theirs}, 0},
		"union":                  {"SELECT id FROM test_notes UNION SELECT id FROM test_notes WHERE id = $1", []any{theirs}, 1},
		"change":                 {"UPDATE test_notes SET body = 'stolen' WHERE id = $1", []any{theirs}, 0},
		"delete":                 {"DELETE FROM test_notes WHERE id = $1", []any{theirs}, 0},
		"users of other teams":   {"SELECT * FROM users", nil, 1},
		"members of other teams": {"SELECT * FROM team_members", nil, 1},
		"history of other teams": {"SELECT * FROM history", nil, 1},
		"other teams":            {"SELECT * FROM teams", nil, 1},
		"name of a person":       {"UPDATE users SET name = 'x'", nil, 0},
		"role in the team":       {"UPDATE team_members SET role = 'owner'", nil, 0},
	} {
		if got, err := run(t, a, test.sql, test.args...); err != nil || got != test.want {
			t.Errorf("%s: got %d rows and error %v, want %d", name, got, err, test.want)
		}
	}
	mustRun(t, b, "SELECT * FROM test_notes WHERE body = 'theirs'")
}

// How people get in is not for features, also not about the people in the team itself.
func TestTeamSeesNoSecrets(t *testing.T) {
	database, a, _ := twoTeams(t)
	for table, insert := range map[string]string{
		"identities": "", // testdb.NewUser makes one
		"passwords": `WITH people AS (INSERT INTO users (id, email, name, signs_in_with, created_at, updated_at)
			SELECT gen_random_uuid(), email, name, 'password', now(), now() FROM users RETURNING *)
			INSERT INTO passwords SELECT id, lower(email), 'hash', now() FROM people`,
		"administrators": "INSERT INTO administrators SELECT id, now() FROM users",
		"sessions":       "INSERT INTO sessions SELECT uuid_send(id), id, now(), now(), now() FROM users",
		"email_links":    "INSERT INTO email_links SELECT id, lower(email), 'reset', uuid_send(id), now() FROM users",
		"invitations":    "INSERT INTO invitations SELECT gen_random_uuid(), team_id, 'x@example.com', 'owner', user_id, NULL, now(), now() FROM team_members",
		"attempts":       "INSERT INTO attempts SELECT uuid_send(id), 1, now() FROM users",
	} {
		count, err := db.InCore(t.Context(), database, func(tx db.Tx) (int64, error) {
			if _, err := tx.Exec(t.Context(), insert); err != nil {
				return 0, err
			}
			tag, err := tx.Exec(t.Context(), "SELECT * FROM "+table)
			return tag.RowsAffected(), err
		})
		if err != nil || count < 2 {
			t.Fatalf("%s: got %d rows and error %v for core, want at least 2", table, count, err)
		}
		if seen, err := run(t, a, "SELECT * FROM "+table); err != nil || seen != 0 {
			t.Errorf("%s: got %d rows and error %v for a team, want none", table, seen, err)
		}
		if deleted, err := run(t, a, "DELETE FROM "+table); err != nil || deleted != 0 {
			t.Errorf("%s: a team deleted %d rows, error %v", table, deleted, err)
		}
	}
}

func TestPostgresRefuses(t *testing.T) {
	_, a, b := twoTeams(t)
	var teamB uuid.UUID
	_, err := db.InTx(t.Context(), b, func(tx db.Tx) (struct{}, error) {
		return struct{}{}, tx.QueryRow(t.Context(), "SELECT id FROM teams").Scan(&teamB)
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"record for another team":       {"INSERT INTO test_notes (team_id, id, body) VALUES ($1, $2, 'x')", []any{teamB, uuid.New()}, "row-level security"},
		"record moved to another team":  {"UPDATE test_notes SET team_id = $1", []any{teamB}, "row-level security"},
		"upsert that names the ID only": {"INSERT INTO test_notes (id, body) VALUES ($1, 'x') ON CONFLICT (id) DO UPDATE SET body = excluded.body", []any{theirs}, "no unique or exclusion constraint"},
		"upsert over the record":        {"INSERT INTO test_notes (team_id, id, body) VALUES ($1, $2, 'x') ON CONFLICT (team_id, id) DO UPDATE SET body = excluded.body", []any{teamB, theirs}, "row-level security"},
		"reference to their record":     {"INSERT INTO test_comments (id, note_id) VALUES ($1, $2)", []any{uuid.New(), theirs}, "foreign key"},
		"table without a policy":        {"SELECT * FROM test_forgotten", nil, "permission denied"},
		"new person in the team":        {"INSERT INTO team_members (team_id, user_id, role, created_at) SELECT team_id, user_id, 'owner', now() FROM team_members", nil, "row-level security"},
		"administrator of the app":      {"INSERT INTO administrators SELECT id, now() FROM users", nil, "row-level security"},
		"history that did not happen":   {"INSERT INTO history SELECT team_id, $1, 'x', id, NULL, 'created', '{}', NULL, true, now() FROM test_notes", []any{uuid.New()}, "permission denied"},
		"history changed":               {"UPDATE history SET changes = '{}'", nil, "permission denied"},
		"history deleted":               {"DELETE FROM history", nil, "permission denied"},
		"history by a trigger":          {"CREATE TEMP TABLE false_notes (id uuid, name text); CREATE TRIGGER x AFTER INSERT ON false_notes FOR EACH ROW EXECUTE FUNCTION record_history('id', '{}')", nil, "permission denied for function record_history"},
		"everything at once":            {"TRUNCATE test_notes", nil, "permission denied"},
		"policy switched off":           {"ALTER TABLE test_notes DISABLE ROW LEVEL SECURITY", nil, "must be owner"},
		"policy skipped":                {"SET LOCAL row_security = off; SELECT * FROM test_notes", nil, "row-level security"},
		"another role":                  {"SET ROLE postgres", nil, "permission denied"},
	} {
		if _, err := run(t, a, test.sql, test.args...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: got error %v, want one about %q", name, err, test.want)
		}
	}
	mustRun(t, b, "SELECT * FROM test_notes WHERE body = 'theirs'")
}

func TestUpsertInTheTeamMakesItsOwnRecord(t *testing.T) {
	_, a, b := twoTeams(t)
	mustRun(t, a, "INSERT INTO test_notes (id, body) VALUES ($1, 'copy') ON CONFLICT (team_id, id) DO UPDATE SET body = excluded.body", theirs)
	mustRun(t, b, "SELECT * FROM test_notes WHERE body = 'theirs'")
}

func TestTransactions(t *testing.T) {
	database, a, _ := twoTeams(t)
	if _, err := run(t, db.Team{}, "SELECT 1"); err == nil {
		t.Error("a transaction without a team works")
	}
	if _, err := run(t, database.Team(uuid.Nil, uuid.Nil), "SELECT 1"); err == nil {
		t.Error("a transaction with an empty team works")
	}

	// Core reaches no records of features, also not by accident.
	count, err := db.InCore(t.Context(), database, func(tx db.Tx) (int64, error) {
		tag, err := tx.Exec(t.Context(), "SELECT * FROM test_notes")
		return tag.RowsAffected(), err
	})
	if err != nil || count != 0 {
		t.Errorf("core: got %d test_notes and error %v, want none", count, err)
	}

	var kept db.Tx
	_, err = db.InTx(t.Context(), a, func(tx db.Tx) (struct{}, error) {
		kept = tx
		_, err := run(t, a, "INSERT INTO test_notes (id, body) VALUES ($1, 'separate')", uuid.New())
		if err == nil {
			t.Error("a transaction inside another one works: its changes would stay when the first one fails")
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kept.Exec(t.Context(), "SELECT 1"); !errors.Is(err, pgx.ErrTxClosed) {
		t.Errorf("got error %v for a transaction that has ended, want ErrTxClosed", err)
	}
	mustRun(t, a, "SELECT * FROM test_notes") // the team can be used again
}

func TestAppRefusesPowerfulRoles(t *testing.T) {
	if err := testdb.New(t).CheckRole(t.Context()); err != nil {
		t.Errorf("the role of the tests, which is that of the app: %v", err)
	}
	superuser, err := db.Open(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer superuser.Close()
	if err := superuser.CheckRole(t.Context()); err == nil {
		t.Error("the app starts as a superuser")
	}
	same := db.MigrateConfig{OwnerURL: os.Getenv("TEST_DATABASE_URL"), AppURL: os.Getenv("TEST_DATABASE_URL")}
	if err := db.Migrate(t.Context(), same, false); err == nil {
		t.Error("the owner of the tables can also be the role of the app")
	}
}

// A version of the app that is older than the database: migration 998 and 999 are of a newer one,
// and 1000 failed there.
func TestGoingBack(t *testing.T) {
	newer := "INSERT INTO goose_db_version (version_id, is_applied) VALUES (998, true), (999, true);"
	if err := db.Migrate(t.Context(), testdb.Change(t, newer), false); err != nil {
		t.Errorf("without a risky migration: %v", err)
	}

	// The risky migrations that this version has itself are no reason to stop.
	settings := testdb.Change(t, newer+`COMMENT ON TABLE goose_db_version IS E'00012 we know this\n00998 nobody''s column\n00999 no table\n01000 failed'`)
	err := db.Migrate(t.Context(), settings, false)
	if err == nil || !strings.HasSuffix(err.Error(), "The changes: 00998 nobody's column; 00999 no table") {
		t.Errorf("with a risky migration: got error %v, want the two migrations", err)
	}
	if err := db.Migrate(t.Context(), settings, true); err != nil {
		t.Errorf("anyway: %v", err)
	}
	if err := db.Migrate(t.Context(), settings, false); err != nil {
		t.Errorf("the next start, after somebody decided: %v", err)
	}

	// Somebody decided that for a version between the two, and not for this one.
	between := testdb.Change(t, newer+`COMMENT ON TABLE goose_db_version IS E'anyway 00998\n00998 nobody''s column\n00999 no table'`)
	if err := db.Migrate(t.Context(), between, false); err == nil || !strings.HasSuffix(err.Error(), "00998 nobody's column; 00999 no table") {
		t.Errorf("one version further back: got error %v, want the two migrations", err)
	}
}

// The history says what happened, and nothing of it gets in the way when a team or a person goes.
func TestHistory(t *testing.T) {
	database, a, _ := twoTeams(t)
	read := func() string {
		t.Helper()
		all, err := db.InTx(t.Context(), a, func(tx db.Tx) (string, error) {
			var all string
			err := tx.QueryRow(t.Context(), `SELECT string_agg(concat_ws(' ', table_name, action, changes, user_id IS NOT NULL, by_app), E'\n' ORDER BY id) FROM history`).Scan(&all)
			return all, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	mustRun(t, a, "UPDATE test_notes SET body = 'new'")
	mustRun(t, a, "UPDATE test_notes SET body = 'new'") // nothing changed
	mustRun(t, database.Team(a.ID(), uuid.Nil), "DELETE FROM test_notes")
	want := `test_notes created {"body": [null, "ours"]} t f
test_notes changed {"body": ["ours", "new"]} t f
test_notes deleted {"body": ["new", null]} f t`
	if got := read(); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	inCore := func(statement string) {
		t.Helper()
		err := db.DoInCore(t.Context(), database, func(tx db.Tx) error { _, err := tx.Exec(t.Context(), statement); return err })
		if err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	other := testdb.NewUser(t, database, "other", false).UserID
	if err := db.DoInCore(t.Context(), database, func(tx db.Tx) error { return teams.Add(t.Context(), tx, a.ID(), other, teams.RoleOwner) }); err != nil {
		t.Fatal(err)
	}
	inCore("DELETE FROM teams WHERE id <> '" + a.ID().String() + "'; DELETE FROM users WHERE name = 'a'")
	a = database.Team(a.ID(), other)
	if got := read(); got != strings.ReplaceAll(want, " t f", " f f") {
		t.Errorf("without the person: got\n%s", got)
	}
	inCore("DELETE FROM teams")
}

// What may not stay readable after somebody deletes it is a hidden column.
func TestHiddenColumn(t *testing.T) {
	_, a, _ := twoTeamsWith(t, `CREATE TABLE test_patients (
		team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE, id uuid NOT NULL, name text, illness text, PRIMARY KEY (team_id, id));
		SELECT separate_teams('test_patients'), keep_history('test_patients', hidden => '{name,illness}');`)
	mustRun(t, a, "INSERT INTO test_patients (id, name, illness) VALUES ($1, 'Secret', 'Secret')", uuid.New())
	mustRun(t, a, "UPDATE test_patients SET illness = 'Secret too'")
	mustRun(t, a, `SELECT FROM history WHERE table_name = 'test_patients' AND changes = '{"illness": null}'`)
	if count, err := run(t, a, "SELECT FROM history WHERE history::text LIKE '%Secret%'"); err != nil || count != 0 {
		t.Errorf("got %d rows with the secret and error %v, want none", count, err)
	}
}

// A file has a name that says much, and the history is the only place that keeps it.
func TestHistoryOfFiles(t *testing.T) {
	_, a, _ := twoTeamsWith(t, `
		CREATE TABLE test_scans (
			team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE, id uuid, file_id uuid, page int, created_by uuid REFERENCES users ON DELETE SET NULL,
			PRIMARY KEY (team_id, id)
		);
		CREATE TABLE test_secret_scans (LIKE test_scans INCLUDING ALL);
		SELECT separate_teams(name), owns_files(name) FROM unnest('{test_scans,test_secret_scans}'::regclass[]) AS name;
		SELECT keep_history('test_scans'), keep_history('test_secret_scans', hidden => '{file_id}');`)
	for _, table := range []string{"test_scans", "test_secret_scans"} {
		for _, name := range []string{"first.png", "second.png"} {
			mustRun(t, a, "INSERT INTO files (id, name, type, size, created_at) VALUES (gen_random_uuid(), $1, 'image/png', 1, now())", name)
		}
		mustRun(t, a, "INSERT INTO "+table+" (id, file_id, page) SELECT gen_random_uuid(), id, 1 FROM files WHERE name = 'first.png'")
		mustRun(t, a, "UPDATE "+table+" SET file_id = file_id") // nothing changes
		mustRun(t, a, "SELECT FROM files WHERE name = 'first.png'")
		mustRun(t, a, "UPDATE "+table+" SET page = 2, created_by = app_user()")
		mustRun(t, a, "UPDATE "+table+" SET file_id = (SELECT id FROM files WHERE name = 'second.png')")
		if left, err := run(t, a, "SELECT FROM files WHERE name = 'first.png'"); err != nil || left != 0 {
			t.Errorf("%s: got %d files and error %v, want that the old file is gone", table, left, err)
		}
		mustRun(t, a, "DELETE FROM "+table)
	}
	got, err := db.InTx(t.Context(), a, func(tx db.Tx) (string, error) {
		var all string
		err := tx.QueryRow(t.Context(), `SELECT replace(string_agg(concat_ws(' ', table_name, action, changes), E'\n' ORDER BY id), app_user()::text, 'me') FROM history WHERE table_name LIKE '%scans'`).Scan(&all)
		return all, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := `test_scans created {"file": [null, "first.png"], "page": [null, 1]}
test_scans changed {"page": [1, 2], "created_by": [null, "me"]}
test_scans changed {"file": ["first.png", "second.png"]}
test_scans deleted {"file": ["second.png", null], "page": [2, null]}
test_secret_scans created {"file": null, "page": [null, 1]}
test_secret_scans changed {"page": [1, 2], "created_by": [null, "me"]}
test_secret_scans changed {"file": null}
test_secret_scans deleted {"file": null, "page": [2, null]}`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestHistoryStaysForAYear(t *testing.T) {
	_, a, _ := twoTeamsWith(t, `CREATE FUNCTION long_ago() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
			NEW.created_at := now() - CASE NEW.action WHEN 'created' THEN interval '367 days' ELSE interval '364 days' END; RETURN NEW; END $$;
		CREATE TRIGGER long_ago BEFORE INSERT ON history FOR EACH ROW EXECUTE FUNCTION long_ago();`)
	mustRun(t, a, "UPDATE test_notes SET body = 'new'")
	mustRun(t, a, "SELECT forget_history()")
	mustRun(t, a, "SELECT FROM history")
	mustRun(t, a, "SELECT FROM history WHERE action = 'changed'")
}
