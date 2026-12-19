-- An API connection can stop keeping what callers send (#3183). Each record of
-- such a call says so, because its "[REDACTED]" values read otherwise like a
-- call's own. Rows written before this kept their arguments, so they read
-- false.
ALTER TABLE audit_logs
    ADD COLUMN IF NOT EXISTS arguments_not_kept BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE call_records
    ADD COLUMN IF NOT EXISTS arguments_not_kept BOOLEAN NOT NULL DEFAULT FALSE;

-- The connections whose calls a recording keeps without their arguments, which
-- a replay matches by their order.
ALTER TABLE script_recordings
    ADD COLUMN IF NOT EXISTS arguments_not_kept_on TEXT[] NOT NULL DEFAULT '{}';

-- When a connection stopped or started keeping them, and who changed it. Named
-- by the connection's name with no foreign key: the records it explains outlive
-- the connection.
CREATE TABLE IF NOT EXISTS connection_call_argument_changes (
    id         BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection TEXT        NOT NULL,
    kept       BOOLEAN     NOT NULL,
    changed_by TEXT        NOT NULL DEFAULT '',
    changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
