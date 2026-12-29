-- +goose Up
CREATE TABLE [[.Table]] (
    id         uuid PRIMARY KEY,
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL,
    version    integer NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE INDEX [[.Table]]_owner_newest ON [[.Table]] (owner_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE [[.Table]];
