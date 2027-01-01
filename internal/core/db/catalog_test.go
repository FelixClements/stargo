package db_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"example.com/myapp/internal/core/db"
	"example.com/myapp/internal/core/testdb"
)

// These tables belong to core and have rules of their own, which db_test.go tests. All others
// separate the teams. A table on this list that has data of a team is a leak.
const tablesOfCore = `(` + visibleInTeam + ` OR ` + onlyForCore + ` OR relname = 'goose_db_version' OR relname LIKE 'river\_%')`

// A team can read its own part of these.
const visibleInTeam = `relname IN ('users', 'teams', 'team_members', 'history')`

// These tell how people get in, and which rights they have. A team never sees them.
const onlyForCore = `relname IN ('identities', 'passwords', 'administrators', 'sessions', 'email_links', 'invitations', 'attempts', 'sign_in_starts', 'notices')`

// ownSchema is true for everything that does not belong to Postgres itself.
func ownSchema(column string) string {
	return column + "::regnamespace::text !~ '^(pg_|information_schema)'"
}

// Each query returns what is wrong, one line per problem. They look at the migrated database,
// so it does not matter how a migration was written.
var catalogRules = map[string]string{
	"call separate_teams for this table": `
		SELECT relname FROM feature_tables WHERE NOT relrowsecurity`,
	"only separate_teams makes policies: another one can open the table to other teams": `
		SELECT relname || ': ' || polname FROM feature_tables JOIN pg_policy ON polrelid = tab
		WHERE polname <> 'team' OR NOT polpermissive OR polcmd <> '*' OR polroles <> '{0}'
			OR pg_get_expr(polqual, polrelid) <> '(team_id = app_team())'
			OR pg_get_expr(polwithcheck, polrelid) <> '(team_id = app_team())'
		EXCEPT SELECT relname || ': ' || polname FROM feature_tables JOIN pg_policy ON polrelid = tab
		WHERE relname = 'files' AND polname = 'core_reads' AND polcmd = 'r' AND pg_get_expr(polqual, polrelid) = 'app_core()'`,
	"call keep_history for this table": `
		SELECT relname FROM feature_tables WHERE relname <> 'files' AND NOT EXISTS (
			SELECT FROM pg_trigger WHERE tgrelid = tab AND tgfoid = to_regproc('record_history') AND tgenabled = 'O' AND tgtype = 29 -- after each INSERT, UPDATE and DELETE
				AND tgqual IS NULL AND tgattr = '')`,
	"call owns_files for this table, or the app keeps files of records that are gone": `
		SELECT relname FROM feature_tables WHERE EXISTS (SELECT FROM pg_constraint WHERE conrelid = tab AND confrelid = 'files'::regclass)
			AND NOT EXISTS (SELECT FROM pg_trigger WHERE tgrelid = tab AND tgfoid = to_regproc('remove_file') AND tgenabled = 'O' AND tgtype = 25)`,
	"start with team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE": `
		SELECT relname FROM feature_tables WHERE NOT EXISTS (
			SELECT FROM pg_attribute a JOIN pg_constraint c ON c.conrelid = a.attrelid AND c.conkey = ARRAY[a.attnum]
			WHERE a.attrelid = tab AND a.attname = 'team_id' AND a.atttypid = 'uuid'::regtype AND a.attnotnull
				AND c.contype = 'f' AND c.confrelid = 'teams'::regclass AND c.confdeltype = 'c')`,
	"this table needs an index that starts with team_id, such as PRIMARY KEY (team_id, id)": `
		SELECT relname FROM feature_tables WHERE NOT EXISTS (
			SELECT FROM pg_index JOIN pg_attribute ON attrelid = indrelid AND attnum = indkey[0]
			WHERE indrelid = tab AND attname = 'team_id' AND indpred IS NULL AND indisvalid)`,
	"a unique index without team_id tells what other teams have: add team_id to it": `
		SELECT indexrelid::regclass FROM feature_tables JOIN pg_index ON indrelid = tab
		WHERE indisunique AND NOT EXISTS (
			SELECT FROM pg_attribute WHERE attrelid = indrelid AND attname = 'team_id' AND attnum = ANY (indkey))`,
	"include team_id on both sides: FOREIGN KEY (team_id, x_id) REFERENCES x": `
		SELECT relname || ': ' || conname FROM feature_tables JOIN pg_constraint ON conrelid = tab AND contype = 'f'
		WHERE confrelid NOT IN ('teams'::regclass, 'users'::regclass) AND NOT EXISTS (
			SELECT FROM unnest(conkey, confkey) AS pair (here, there)
			JOIN pg_attribute a ON a.attrelid = conrelid AND a.attnum = here AND a.attname = 'team_id'
			JOIN pg_attribute b ON b.attrelid = confrelid AND b.attnum = there AND b.attname = 'team_id')`,
	"somebody who deletes their account must not be stopped by this: REFERENCES users (id) ON DELETE SET NULL, without NOT NULL": `
		SELECT relname || ': ' || conname FROM feature_tables JOIN pg_constraint ON conrelid = tab AND contype = 'f' AND confrelid = 'users'::regclass
		WHERE confdeltype NOT IN ('n', 'c') OR confdeltype = 'n' AND EXISTS (
			SELECT FROM pg_attribute WHERE attrelid = conrelid AND attnum = ANY (coalesce(confdelsetcols, conkey)) AND attnotnull)`,
	"this would also empty team_id: write ON DELETE SET NULL (x_id)": `
		SELECT relname || ': ' || conname FROM feature_tables JOIN pg_constraint ON conrelid = tab AND contype = 'f'
		WHERE confdeltype IN ('n', 'd') AND cardinality(conkey) > 1 AND confdelsetcols IS NULL`,
	"a view shows every team: add WITH (security_invoker = true), and use no materialized view": `
		SELECT relname FROM pg_class WHERE ` + ownSchema("relnamespace") + `
			AND (relkind = 'm' OR relkind = 'v' AND NOT coalesce(reloptions, '{}') && '{security_invoker=true,security_invoker=on}')`,
	"a function must not get the rights of the owner (SECURITY DEFINER) or choose the team": `
		SELECT proname FROM pg_proc WHERE ` + ownSchema("pronamespace") + ` AND prokind <> 'a' AND proname NOT IN ('app_team', 'app_user', 'app_core', 'record_history', 'forget_history')
			AND (prosecdef OR pg_get_functiondef(oid) ~* 'set_config|app\.(team_id|user_id|core)')`,
	"the policies trust this function, so it must stay the same": `
		SELECT name FROM (VALUES
			('app_team', 'RETURN (NULLIF(current_setting(''app.team_id''::text, true), ''''::text))::uuid'),
			('app_user', 'RETURN (NULLIF(current_setting(''app.user_id''::text, true), ''''::text))::uuid'),
			('app_core', 'RETURN (COALESCE(current_setting(''app.core''::text, true), ''''::text) = ''on''::text)')) AS trusted (name, body)
		WHERE pg_get_function_sqlbody(to_regproc(name)) IS DISTINCT FROM body`,
	"this function has the rights of the owner, so it must stay the same": `
		SELECT name FROM (VALUES ('record_history', '461aab10b22393ae3fcbbd929bcacdb7'), ('forget_history', '4ad450f84729b736f46b7f9e5adde816')) AS trusted (name, hash)
		WHERE (SELECT md5(prosrc || array_to_string(proconfig, ',')) FROM pg_proc WHERE oid = to_regproc(name)) IS DISTINCT FROM hash`,
	"only core may see this table: ENABLE ROW LEVEL SECURITY": `
		SELECT relname FROM pg_class WHERE (` + visibleInTeam + ` OR ` + onlyForCore + `) AND relkind = 'r' AND NOT relrowsecurity`,
	"this policy lets a feature see or change what belongs to core": `
		SELECT relname || ': ' || polname FROM pg_policy JOIN pg_class ON pg_class.oid = polrelid
		WHERE (` + visibleInTeam + ` OR ` + onlyForCore + `)
			AND NOT (polname = 'core' AND pg_get_expr(polqual, polrelid) = 'app_core()' AND pg_get_expr(polwithcheck, polrelid) = 'app_core()')
			AND NOT (polname = 'team_reads' AND polcmd = 'r' AND ` + visibleInTeam + `)`,
	"a rule works with the rights of the owner: use a trigger": `
		SELECT rulename FROM pg_rewrite JOIN pg_class ON pg_class.oid = ev_class WHERE ` + ownSchema("relnamespace") + ` AND ev_type <> '1'`,
}

func problems(t *testing.T, database *db.Database, sql string) []string {
	t.Helper()
	found, err := db.InCore(t.Context(), database, func(tx db.Tx) ([]string, error) {
		rows, err := tx.Query(t.Context(), `WITH feature_tables AS (SELECT oid AS tab, relname, relrowsecurity FROM pg_class
			WHERE `+ownSchema("relnamespace")+` AND relkind IN ('r', 'p', 'f') AND NOT `+tablesOfCore+`)
			SELECT problem::text FROM (`+sql+`) AS found (problem) ORDER BY 1`)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[string])
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestEveryTableSeparatesTheTeams(t *testing.T) {
	database := testdb.New(t)
	for rule, sql := range catalogRules {
		for _, problem := range problems(t, database, sql) {
			t.Errorf("%s: %s", problem, rule)
		}
	}
}

// Without this, a rule that finds nothing could be broken.
func TestCatalogRulesFindMistakes(t *testing.T) {
	database := testdb.NewWith(t, tables+`
CREATE TABLE test_extra (
	team_id   uuid, id uuid PRIMARY KEY, note_id uuid, note_team uuid,
	file_id   uuid, FOREIGN KEY (team_id, file_id) REFERENCES files,
	made_by   uuid REFERENCES users, sent_by uuid NOT NULL REFERENCES users ON DELETE SET NULL, read_by uuid REFERENCES users ON DELETE SET NULL,
	FOREIGN KEY (note_team, note_id) REFERENCES test_notes ON DELETE SET NULL
);
ALTER TABLE test_extra ENABLE ROW LEVEL SECURITY;
CREATE POLICY open ON test_extra USING (true);
CREATE POLICY also_open ON test_notes FOR SELECT USING (true);
CREATE VIEW everything AS SELECT * FROM test_notes;
CREATE VIEW safe WITH (security_invoker = true) AS SELECT * FROM test_notes;
CREATE MATERIALIZED VIEW copied AS SELECT * FROM test_notes;
CREATE FUNCTION peek() RETURNS SETOF test_notes LANGUAGE sql SECURITY DEFINER AS 'SELECT * FROM test_notes';
CREATE FUNCTION switch(id text) RETURNS text LANGUAGE sql AS $$SELECT set_config('app.team_id', id, true)$$;
CREATE FUNCTION switch_too(id text) RETURNS text LANGUAGE sql RETURN set_config('app.team_id', id, true);
CREATE OR REPLACE FUNCTION app_team() RETURNS uuid LANGUAGE sql STABLE RETURN (SELECT id FROM teams LIMIT 1);
CREATE OR REPLACE FUNCTION forget_history() RETURNS void LANGUAGE sql SECURITY DEFINER AS 'DELETE FROM history';
CREATE RULE also AS ON INSERT TO test_notes DO ALSO DELETE FROM test_notes;
CREATE POLICY open ON passwords FOR SELECT USING (true);
CREATE POLICY team_reads ON sessions FOR SELECT USING (true);
ALTER TABLE invitations DISABLE ROW LEVEL SECURITY;
CREATE SCHEMA hidden;
CREATE TABLE hidden.corner (id uuid);`)
	want := [][]string{
		{"corner", "test_forgotten"}, {"test_extra: open", "test_notes: also_open"}, {"corner", "test_extra", "test_forgotten"}, {"corner", "test_extra", "test_forgotten"}, {"test_extra_pkey"},
		{"test_extra: test_extra_note_team_note_id_fkey"}, {"test_extra: test_extra_note_team_note_id_fkey"}, {"copied", "everything"}, {"peek", "switch", "switch_too"},
		{"test_extra"}, {"forget_history"}, {"test_extra: test_extra_made_by_fkey", "test_extra: test_extra_sent_by_fkey"},
		{"app_team"}, {"also"}, {"invitations"}, {"passwords: open", "sessions: team_reads"},
	}
	for rule, sql := range catalogRules {
		if got := problems(t, database, sql); !slices.ContainsFunc(want, func(w []string) bool { return slices.Equal(w, got) }) {
			t.Errorf("%s: found %v", rule, got)
		}
	}
}

// With many teams, the policy must not read the records of all of them.
func TestPolicyUsesTheIndex(t *testing.T) {
	database := testdb.NewWith(t, tables+`
INSERT INTO teams SELECT gen_random_uuid(), 'team', false, now() FROM generate_series(1, 1000);
INSERT INTO test_notes SELECT teams.id, gen_random_uuid(), 'text' FROM teams, generate_series(1, 20);
ANALYZE test_notes;`)
	user := testdb.NewUser(t, database, "user", false).UserID
	for _, sql := range []string{"SELECT * FROM test_notes", "SELECT * FROM test_notes WHERE id = gen_random_uuid()", "UPDATE test_notes SET body = 'x'"} {
		plan, err := db.InTx(t.Context(), database.Team(user, user), func(tx db.Tx) (string, error) {
			rows, err := tx.Query(t.Context(), "EXPLAIN "+sql)
			if err != nil {
				return "", err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			return strings.Join(lines, "\n"), err
		})
		if err != nil || !strings.Contains(plan, "Index Cond: (team_id = ") {
			t.Errorf("%s: got error %v and plan\n%s", sql, err, plan)
		}
	}
}
