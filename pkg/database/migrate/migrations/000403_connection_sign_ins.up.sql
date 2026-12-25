-- 000403: who started which sign-in of a connection, and how it ended (#3478).
-- The page after a sign-in names the connection by it, also when the answer comes late or twice; kept for a day.
CREATE TABLE IF NOT EXISTS connection_sign_ins (
    state_hash  TEXT        PRIMARY KEY,
    kind        TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    service     TEXT        NOT NULL DEFAULT '',
    started_by  TEXT        NOT NULL DEFAULT '',
    return_url  TEXT        NOT NULL DEFAULT '',
    own_window  BOOLEAN     NOT NULL DEFAULT FALSE,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    outcome     TEXT        NOT NULL DEFAULT '',
    again_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_connection_sign_ins_started ON connection_sign_ins (started_at);
