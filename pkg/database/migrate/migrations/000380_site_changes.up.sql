-- The History of a site lists who changed its domains, access and settings (#3398).
-- site_deployments records only what moves an environment, so these have a table of their own.
CREATE TABLE IF NOT EXISTS site_changes (
    id           BIGSERIAL   PRIMARY KEY,
    site_id      TEXT        NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    kind         TEXT        NOT NULL CHECK (kind IN ('access', 'domains', 'settings')),
    action       TEXT        NOT NULL,
    environments TEXT[]      NOT NULL DEFAULT '{}',
    subject      TEXT        NOT NULL DEFAULT '',
    subject_kind TEXT        NOT NULL DEFAULT '',
    detail       TEXT        NOT NULL DEFAULT '',
    actor        TEXT        NOT NULL,
    decided_by   TEXT        NOT NULL DEFAULT '',
    by_agent     BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_site_changes_site ON site_changes (site_id, created_at DESC);
