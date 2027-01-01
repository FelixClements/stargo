-- +goose Up
-- Who changed what in the records of a team. Postgres writes this itself, in the same transaction
-- as the change. The app can only read it.
CREATE TABLE history (
    team_id     uuid NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    id          uuid NOT NULL,
    table_name  text NOT NULL,
    record_id   uuid NOT NULL,
    -- What the record was called then, when it has a name or a title.
    record_name text,
    action      text NOT NULL CHECK (action IN ('created', 'changed', 'deleted')),
    -- For each column the value before and after: {"name": ["Lamp", "Desk lamp"]}
    -- null instead of the two values for a hidden column.
    changes     jsonb NOT NULL,
    -- Who caused it. Empty when that account is gone, and for a job at a fixed time.
    user_id     uuid REFERENCES users (id) ON DELETE SET NULL,
    by_app      boolean NOT NULL,
    created_at  timestamptz NOT NULL,
    PRIMARY KEY (team_id, id)
);
CREATE INDEX history_record ON history (team_id, record_id, id);
CREATE INDEX history_user_id ON history (user_id);
CREATE INDEX history_created_at ON history (created_at);
ALTER TABLE history ENABLE ROW LEVEL SECURITY;
CREATE POLICY team_reads ON history FOR SELECT USING (team_id = app_team());

-- +goose StatementBegin
CREATE FUNCTION record_history() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp AS $$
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
            AND name NOT IN ('id', 'team_id', 'file_id', 'created_by', 'created_at', 'updated_at', 'version', TG_ARGV[0]);
    IF before || after ? 'file_id' THEN
        SELECT jsonb_build_object('file', jsonb_build_array(
            (SELECT files.name FROM files WHERE team_id = app_team() AND id = (before ->> 'file_id')::uuid),
            (SELECT files.name FROM files WHERE team_id = app_team() AND id = (after ->> 'file_id')::uuid))) || coalesce(changes, '{}')
            INTO changes;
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

-- Each table of a feature needs this: SELECT keep_history('items');
-- For a table that belongs to another record, such as the lines of an invoice, give the column with
-- the ID of that record. Of hidden columns, the history only tells that they changed: use this for
-- what must be gone when somebody deletes it, such as medical data.
CREATE FUNCTION keep_history(target regclass, record text DEFAULT 'id', hidden text[] DEFAULT '{}') RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('CREATE TRIGGER keep_history AFTER INSERT OR UPDATE OR DELETE ON %s FOR EACH ROW EXECUTE FUNCTION record_history(%L, %L)',
        target, record, hidden);
END
$$;
-- +goose StatementEnd

-- The app cannot delete history, except what is older than a year.
-- risky: the function runs once a day, and only reaches what is older than a year.
CREATE FUNCTION forget_history() RETURNS void LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp
AS $$ DELETE FROM history WHERE created_at < now() - interval '1 year' $$;

-- +goose Down
DROP TABLE history;
DROP FUNCTION forget_history, keep_history, record_history;
