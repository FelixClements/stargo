-- Two teams with a record each, for the tests of an installation. The owner of the tables runs
-- this. A backup must have the records of both, and the app may see only one team at a time.
INSERT INTO users (id, email, name, signs_in_with, created_at, updated_at)
VALUES ('00000000-0000-0000-0000-000000000001', 'e@example.com', 'n', 'sso', now(), now());
INSERT INTO teams VALUES ('00000000-0000-0000-0000-00000000000a', 'A', false, now()), ('00000000-0000-0000-0000-00000000000b', 'B', false, now());
CREATE TABLE test_records (
    team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id      uuid NOT NULL,
    PRIMARY KEY (team_id, id)
);
SELECT separate_teams('test_records');
INSERT INTO test_records SELECT id, gen_random_uuid() FROM teams;
-- The tests put the content of this file in the folder themselves.
INSERT INTO files SELECT id, '00000000-0000-0000-0000-00000000000f', 'x.txt', 'text/plain', 5, now() FROM teams WHERE name = 'A';
