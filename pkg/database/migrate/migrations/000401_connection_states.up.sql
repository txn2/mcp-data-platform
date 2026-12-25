-- What the last call and the last test found of each connection (#3461). A
-- replica holds a state for minutes and only for the calls it made itself.
CREATE TABLE IF NOT EXISTS connection_states (
    kind        TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    state       TEXT        NOT NULL DEFAULT '',   -- healthy, unreachable, auth_failed
    reason      TEXT        NOT NULL DEFAULT '',   -- a word of internal/connstate
    found_at    TIMESTAMPTZ,
    answered_at TIMESTAMPTZ,                       -- the last time it was healthy
    tested_at   TIMESTAMPTZ,
    test_ok     BOOLEAN     NOT NULL DEFAULT FALSE,
    test_refused BOOLEAN    NOT NULL DEFAULT FALSE, -- it answered, and refused the key
    test_detail TEXT        NOT NULL DEFAULT '',
    test_error  TEXT        NOT NULL DEFAULT '',
    tested_by   TEXT        NOT NULL DEFAULT '',
    sign_in_ends       TIMESTAMPTZ,                -- when somebody has to sign in again (#3462)
    sign_in_ends_since TIMESTAMPTZ,                -- how long that has been its end
    sign_in_told       BOOLEAN NOT NULL DEFAULT FALSE, -- people were told of this end
    PRIMARY KEY (kind, name)
);

-- A state outlives no connection, whichever way it is deleted.
CREATE OR REPLACE FUNCTION connection_states_follow() RETURNS TRIGGER AS $$
BEGIN
    DELETE FROM connection_states WHERE kind = OLD.kind AND name = OLD.name;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_connection_states_follow ON connection_instances;
CREATE TRIGGER trg_connection_states_follow AFTER DELETE ON connection_instances
    FOR EACH ROW EXECUTE FUNCTION connection_states_follow();
