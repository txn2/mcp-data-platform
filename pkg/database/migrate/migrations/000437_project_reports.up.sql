-- 000437: reports over logs and work items kept under a name (#3739).
--
-- look is what was chosen: the log, what is shown, by what, the dates, the
-- project, the currency and the states. It never holds a figure: each reader's
-- are added up when they open the report. owner is an address in lower case.
--
-- shared is who else opens it: nobody, the team of shared_project, or everyone.
-- One whose project is deleted is read as shared with nobody.
CREATE TABLE IF NOT EXISTS project_reports (
    id             TEXT        PRIMARY KEY,
    owner          TEXT        NOT NULL CHECK (owner <> ''),
    name           TEXT        NOT NULL CHECK (name <> ''),
    look           JSONB       NOT NULL,
    shared         TEXT        NOT NULL DEFAULT '' CHECK (shared IN ('', 'project', 'everyone')),
    shared_project TEXT        REFERENCES projects (id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (shared = 'project' OR shared_project IS NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_project_reports_owner ON project_reports (owner, lower(name));
CREATE INDEX IF NOT EXISTS idx_project_reports_shared ON project_reports (shared, shared_project) WHERE shared <> '';
CREATE INDEX IF NOT EXISTS idx_project_reports_project ON project_reports (shared_project) WHERE shared_project IS NOT NULL;
