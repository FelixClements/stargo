-- +goose Up
-- Three repairs in the history, and one in the files.

-- record_history writes with the rights of the owner. With a trigger on a table of its own, the app
-- could make it write a history that never happened.
REVOKE EXECUTE ON FUNCTION record_history FROM PUBLIC;

-- risky: this only replaces functions. They run later, for each change of a record.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_history() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
DECLARE
    before  jsonb := coalesce(to_jsonb(OLD), '{}');
    after   jsonb := coalesce(to_jsonb(NEW), '{}');
    hidden  text[] := TG_ARGV[1];
    changes jsonb;
BEGIN
    -- Without a team, Postgres is cleaning up after a team or an account that somebody deleted.
    IF app_team() IS NULL THEN
        RETURN NULL;
    END IF;
    SELECT jsonb_object_agg(name, CASE WHEN name = ANY (hidden) THEN 'null' ELSE jsonb_build_array(before -> name, after -> name) END)
        INTO changes
        FROM jsonb_object_keys(before || after) AS name
        WHERE before -> name IS DISTINCT FROM after -> name
            AND name NOT IN ('id', 'team_id', 'file_id', 'created_at', 'updated_at', 'version', TG_ARGV[0])
            -- Who made the record is already in the entry itself. Another owner later is a change.
            AND (name <> 'created_by' OR TG_OP = 'UPDATE');
    IF before ->> 'file_id' IS DISTINCT FROM after ->> 'file_id' THEN
        changes := coalesce(changes, '{}') || jsonb_build_object('file', CASE WHEN 'file_id' = ANY (hidden) THEN 'null' ELSE jsonb_build_array(
            (SELECT files.name FROM files WHERE team_id = app_team() AND id = (before ->> 'file_id')::uuid),
            (SELECT files.name FROM files WHERE team_id = app_team() AND id = (after ->> 'file_id')::uuid)) END);
    END IF;
    IF changes IS NOT NULL OR TG_OP <> 'UPDATE' THEN
        INSERT INTO history VALUES (app_team(), uuidv7(), TG_TABLE_NAME, (before || after ->> TG_ARGV[0])::uuid,
            coalesce((before || after) - hidden ->> 'name', (before || after) - hidden ->> 'title'),
            CASE TG_OP WHEN 'INSERT' THEN 'created' WHEN 'UPDATE' THEN 'changed' ELSE 'deleted' END,
            coalesce(changes, '{}'), app_user(), app_user() IS NULL, now());
    END IF;
    RETURN NULL;
END
$$;

-- An update that leaves the file as it was, does not remove it.
CREATE OR REPLACE FUNCTION remove_file() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.file_id IS DISTINCT FROM OLD.file_id THEN
        DELETE FROM files WHERE team_id = OLD.team_id AND id = OLD.file_id;
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- The repaired functions also work with the version before.
GRANT EXECUTE ON FUNCTION record_history TO PUBLIC;
