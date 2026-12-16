-- 000313: an administrator's re-read of one folder of an imap source (#3096).
--
-- A poll reads each folder from its watermark, so mail the sender rules held
-- back stays out once they change. A re-read reads one folder from a day the
-- administrator chooses under the rules as they are now, files what they
-- allow, skips a message already filed, and leaves the watermark where it is.
-- It runs in the background under the source's poll lock, on whichever
-- replica polls the source, so the request writes this row and a poller
-- claims it. One row per source: the latest re-read, which the source's page
-- shows until the next one starts. It holds who started it, the folder, the
-- day, its state and its counts by reason, never anything of a message or of
-- the mailbox's sign-in.
CREATE TABLE IF NOT EXISTS webhook_imap_rereads (
    source          TEXT        PRIMARY KEY REFERENCES webhook_sources(name) ON DELETE CASCADE,
    folder          TEXT        NOT NULL,
    since           DATE        NOT NULL,
    started_by      TEXT        NOT NULL DEFAULT '',
    started_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    state           TEXT        NOT NULL DEFAULT 'waiting',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at     TIMESTAMPTZ,
    read            BIGINT      NOT NULL DEFAULT 0,
    filed           BIGINT      NOT NULL DEFAULT 0,
    already_filed   BIGINT      NOT NULL DEFAULT 0,
    not_allowed     BIGINT      NOT NULL DEFAULT 0,
    unauthenticated BIGINT      NOT NULL DEFAULT 0,
    unreadable      BIGINT      NOT NULL DEFAULT 0,
    limited         BOOLEAN     NOT NULL DEFAULT false,
    error           TEXT        NOT NULL DEFAULT ''
);
