-- +goose Up
CREATE TABLE items (
    id         uuid PRIMARY KEY,
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text NOT NULL,
    note       text NOT NULL,
    version    integer NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE INDEX items_owner_newest ON items (owner_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE items;
