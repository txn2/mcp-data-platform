-- Operations of an api connection an administrator marked as only reading
-- (#2921): a script draft makes them without allow_writes.
CREATE TABLE IF NOT EXISTS api_read_operations (
    connection TEXT        NOT NULL,
    method     TEXT        NOT NULL,
    path       TEXT        NOT NULL,
    added_by   TEXT        NOT NULL DEFAULT '',
    added_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (connection, method, path)
);

-- A connection deleted takes its marks with it: one made later under the same
-- name may reach another upstream, where the operation writes.
CREATE OR REPLACE FUNCTION api_read_operations_forget() RETURNS trigger AS $$
BEGIN
    DELETE FROM api_read_operations WHERE connection = OLD.name;
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE TRIGGER api_read_operations_forget
    AFTER DELETE ON connection_instances
    FOR EACH ROW WHEN (OLD.kind = 'api')
    EXECUTE FUNCTION api_read_operations_forget();
