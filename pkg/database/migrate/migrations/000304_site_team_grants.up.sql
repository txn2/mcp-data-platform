-- #2910: a site grant to the team of a project the site is linked to. The
-- team is read as it stands on every request; the grant goes with the
-- project, and the project's unlink of the site removes it.
CREATE TABLE IF NOT EXISTS site_project_grants (
    site_id      TEXT        NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    project_id   TEXT        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    level        TEXT        NOT NULL CHECK (level IN ('manage', 'view')),
    environments TEXT[]      NOT NULL DEFAULT '{}',
    granted_by   TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, project_id),
    CONSTRAINT site_project_grants_manage_site_wide CHECK (level = 'view' OR cardinality(environments) = 0)
);

CREATE INDEX IF NOT EXISTS idx_site_project_grants_project ON site_project_grants (project_id);
