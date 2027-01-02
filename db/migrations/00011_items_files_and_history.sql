-- +goose Up
CREATE TABLE item_files (
    team_id uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    item_id uuid NOT NULL,
    file_id uuid NOT NULL,
    PRIMARY KEY (team_id, item_id, file_id),
    FOREIGN KEY (team_id, item_id) REFERENCES items ON DELETE CASCADE
);
SELECT separate_teams('item_files');
SELECT owns_files('item_files');
SELECT keep_history('item_files', 'item_id');
SELECT keep_history('items');

-- +goose Down
DROP TRIGGER keep_history ON items;
DROP TABLE item_files;
