-- +goose Up
-- What the app knows about a file. The content is in a folder, in a file with this ID as its name.
-- A feature connects a file to a record in a table of its own. See internal/core/files.
CREATE TABLE files (
    team_id    uuid NOT NULL DEFAULT app_team() REFERENCES teams (id) ON DELETE CASCADE,
    id         uuid NOT NULL,
    -- As the user gave it. The app shows it, and never uses it as a path.
    name       text NOT NULL,
    -- What the content is, such as image/png. The app looked at it itself.
    type       text NOT NULL,
    size       bigint NOT NULL CHECK (size > 0),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (team_id, id)
);
SELECT separate_teams('files');
-- The cleanup looks for content that no team uses any more.
CREATE POLICY core_reads ON files FOR SELECT USING (app_core());

-- A file goes together with what it belongs to.
-- risky: this only makes functions. They run later: for a record that is deleted, and for a new table.
-- +goose StatementBegin
CREATE FUNCTION remove_file() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM files WHERE team_id = OLD.team_id AND id = OLD.file_id;
    RETURN NULL;
END
$$;

-- Each table that connects files to records needs this: SELECT owns_files('item_files');
CREATE FUNCTION owns_files(target regclass) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('ALTER TABLE %s ADD UNIQUE (team_id, file_id), ADD FOREIGN KEY (team_id, file_id) REFERENCES files ON DELETE CASCADE', target);
    EXECUTE format('CREATE TRIGGER remove_file AFTER DELETE OR UPDATE OF file_id ON %s FOR EACH ROW EXECUTE FUNCTION remove_file()', target);
END
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE files;
DROP FUNCTION owns_files, remove_file;
