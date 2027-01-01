-- +goose Up
CREATE TABLE [[.Table]] (
    team_id    uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id         uuid NOT NULL,
    name       text NOT NULL,
    -- Empty when the account of the author is gone.
    created_by uuid DEFAULT app_user() REFERENCES users (id) ON DELETE SET NULL,
    version    integer NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (team_id, id)
);

CREATE INDEX [[.Table]]_newest ON [[.Table]] (team_id, created_at DESC, id DESC);
CREATE INDEX [[.Table]]_created_by ON [[.Table]] (created_by);
SELECT separate_teams('[[.Table]]');
SELECT keep_history('[[.Table]]');

-- +goose Down
DROP TABLE [[.Table]];
