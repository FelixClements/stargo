-- +goose Up
CREATE TABLE items (
    team_id          uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id               uuid NOT NULL,
    name             text NOT NULL,
    note             text NOT NULL,
    quantity         integer NOT NULL,
    unit_price_cents bigint NOT NULL,
    discount_percent integer NOT NULL,
    -- Empty when the account of the author is gone.
    created_by       uuid DEFAULT app_user() REFERENCES users (id) ON DELETE SET NULL,
    version          integer NOT NULL,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    PRIMARY KEY (team_id, id)
);

CREATE INDEX items_newest ON items (team_id, created_at DESC, id DESC);
CREATE INDEX items_created_by ON items (created_by);
SELECT separate_teams('items');

-- +goose Down
DROP TABLE items;
