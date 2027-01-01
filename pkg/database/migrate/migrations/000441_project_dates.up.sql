-- 000441: the days and ranges a project's work is planned around (#3592).
--
-- Rolling upgrade: a table of its own, which the previous release neither reads
-- nor writes. Its replicas show the entries of these dates in a project's
-- history without their names until they are replaced.
--
-- last_day is NULL for one day. link_page is a page of the project, an epic or
-- a work item among them, without a reference: a page that goes leaves the date,
-- which is then read without it. A deleted date keeps its row, so that it can be
-- put back and its project's history can still name it; the row goes with the
-- project.
CREATE TABLE IF NOT EXISTS project_dates (
    id         TEXT        PRIMARY KEY,
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    name       TEXT        NOT NULL CHECK (name <> ''),
    first_day  DATE        NOT NULL,
    last_day   DATE        CHECK (last_day > first_day),
    note       TEXT        NOT NULL DEFAULT '',
    link_page  TEXT        NOT NULL DEFAULT '',
    version    INTEGER     NOT NULL DEFAULT 1,
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_project_dates_project ON project_dates (project_id, first_day) WHERE deleted_at IS NULL;
