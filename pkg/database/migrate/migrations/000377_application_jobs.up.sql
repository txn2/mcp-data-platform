-- 000377: a release, a move, an import and a preparation can run after their
-- request ended (#3368, #3370); their steps and answer are read from here.
CREATE TABLE IF NOT EXISTS application_jobs (
    id          TEXT        NOT NULL PRIMARY KEY,
    kind        TEXT        NOT NULL,
    -- The application by name: an import names one that does not exist yet.
    application TEXT        NOT NULL,
    environment TEXT        NOT NULL DEFAULT '',
    status      TEXT        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
    step        TEXT        NOT NULL DEFAULT '',
    done        INT         NOT NULL DEFAULT 0,
    of          INT         NOT NULL DEFAULT 0,
    detail      TEXT        NOT NULL DEFAULT '',
    -- answer is encrypted: it can hold what a database said of its tables.
    answer      TEXT        NOT NULL DEFAULT '',
    started_by  TEXT        NOT NULL,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- seen_at is renewed while the job runs; one not seen for a minute was
    -- cut off with the replica that ran it.
    seen_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_application_jobs_application ON application_jobs (application, started_at DESC);
