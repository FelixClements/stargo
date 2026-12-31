-- +goose Up
-- The numbers 1 to 4 belong to earlier forms of the template. A database from that time
-- cannot be updated: this migration then stops with an error.

-- The team and the user of the current transaction. internal/core/db sets them. Without a
-- team, app_team() is null, and a comparison with null is never true.
CREATE FUNCTION app_team() RETURNS uuid LANGUAGE sql STABLE PARALLEL SAFE
RETURN nullif(current_setting('app.team_id', true), '')::uuid;

CREATE FUNCTION app_user() RETURNS uuid LANGUAGE sql STABLE PARALLEL SAFE
RETURN nullif(current_setting('app.user_id', true), '')::uuid;

-- True in the transactions of core itself, such as signing in.
CREATE FUNCTION app_core() RETURNS boolean LANGUAGE sql STABLE PARALLEL SAFE
RETURN coalesce(current_setting('app.core', true), '') = 'on';

-- Each table of a feature needs this: SELECT separate_teams('items');
-- +goose StatementBegin
CREATE FUNCTION separate_teams(target regclass) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', target);
    EXECUTE format('CREATE POLICY team ON %s USING (team_id = app_team()) WITH CHECK (team_id = app_team())', target);
END
$$;
-- +goose StatementEnd

-- Features can read the people in their team here. How somebody signs in, and who is an
-- administrator, is in tables that only core can read: see the next migration.
CREATE TABLE users (
    id         uuid PRIMARY KEY,
    -- For contact. It does not identify anybody: two users can have the same address.
    email      text NOT NULL,
    name       text NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE INDEX users_email ON users (lower(email));

CREATE TABLE teams (
    id         uuid PRIMARY KEY,
    name       text NOT NULL,
    -- The one team that everybody joins, with NEW_USERS=shared-team.
    is_shared  boolean NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE UNIQUE INDEX teams_one_shared ON teams (is_shared) WHERE is_shared;

CREATE TABLE team_members (
    team_id    uuid NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('owner', 'manager', 'member')),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (team_id, user_id)
);

CREATE INDEX team_members_user_id ON team_members (user_id);

-- Whatever happens, a team keeps an owner. Two owners who leave at the same moment take turns.
-- +goose StatementBegin
CREATE FUNCTION keep_an_owner() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM FROM teams WHERE id = OLD.team_id FOR NO KEY UPDATE;
    IF FOUND AND NOT EXISTS (SELECT FROM team_members WHERE team_id = OLD.team_id AND role = 'owner') THEN
        RAISE EXCEPTION 'a team needs an owner' USING ERRCODE = 'check_violation', CONSTRAINT = 'team_has_an_owner';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER team_has_an_owner AFTER UPDATE OR DELETE ON team_members
    FOR EACH ROW WHEN (OLD.role = 'owner') EXECUTE FUNCTION keep_an_owner();

-- Only core changes these tables. A feature can read the team itself and the people in it.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE teams ENABLE ROW LEVEL SECURITY;
ALTER TABLE team_members ENABLE ROW LEVEL SECURITY;
CREATE POLICY core ON users USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON teams USING (app_core()) WITH CHECK (app_core());
CREATE POLICY core ON team_members USING (app_core()) WITH CHECK (app_core());
CREATE POLICY team_reads ON teams FOR SELECT USING (id = app_team());
CREATE POLICY team_reads ON team_members FOR SELECT USING (team_id = app_team());
CREATE POLICY team_reads ON users FOR SELECT
    USING (id IN (SELECT user_id FROM team_members WHERE team_id = app_team()));

-- +goose Down
DROP TABLE team_members, teams, users;
DROP FUNCTION keep_an_owner, separate_teams, app_core, app_user, app_team;
