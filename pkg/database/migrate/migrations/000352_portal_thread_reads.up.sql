-- What is new to a person among the conversations of their Inbox (#3307): when
-- they last opened each one. What was said before conversations_from, the
-- upgrade or the day the person was added, counts as read.
CREATE TABLE IF NOT EXISTS portal_thread_reads (
    reader    TEXT        NOT NULL,
    thread_id TEXT        NOT NULL REFERENCES portal_threads(id) ON DELETE CASCADE,
    read_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (reader, thread_id)
);

CREATE INDEX IF NOT EXISTS idx_portal_thread_reads_thread ON portal_thread_reads(thread_id);

ALTER TABLE users ADD COLUMN IF NOT EXISTS conversations_from TIMESTAMPTZ NOT NULL DEFAULT NOW();
