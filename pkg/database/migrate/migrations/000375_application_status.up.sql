-- Each application's status as counts, as last read: the list of applications
-- shows them at once and reads a slow one in the background (#3583, #3366).
CREATE TABLE IF NOT EXISTS application_status (
    application_id TEXT PRIMARY KEY REFERENCES applications(id) ON DELETE CASCADE,
    counts         JSONB NOT NULL,
    read_at        TIMESTAMPTZ NOT NULL,
    took_ms        BIGINT NOT NULL DEFAULT 0
);
