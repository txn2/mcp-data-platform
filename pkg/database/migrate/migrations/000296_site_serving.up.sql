-- 000296: what a site's traffic view and environments gain with #2965.
--
-- cached counts requests whose file this replica already held, and refused
-- those answered 503 because too many were being worked on at once.
ALTER TABLE site_traffic
    ADD COLUMN IF NOT EXISTS cached  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS refused BIGINT NOT NULL DEFAULT 0;
ALTER TABLE site_traffic_replicas
    ADD COLUMN IF NOT EXISTS cached  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS refused BIGINT NOT NULL DEFAULT 0;

-- How long a CDN or proxy may hold the environment's public files; 0 is not
-- at all.
ALTER TABLE site_environments
    ADD COLUMN IF NOT EXISTS shared_cache_seconds INTEGER NOT NULL DEFAULT 0
        CHECK (shared_cache_seconds BETWEEN 0 AND 60);

-- A folder an environment serves behind one of its site's prefixes in place of
-- the site's own (#2956). It goes with the environment and with the prefix.
CREATE TABLE IF NOT EXISTS site_environment_media (
    site_id     TEXT        NOT NULL,
    environment TEXT        NOT NULL,
    prefix      TEXT        NOT NULL,
    scope       TEXT        NOT NULL CHECK (scope IN ('global', 'persona', 'user')),
    scope_id    TEXT        NOT NULL DEFAULT '',
    folder      TEXT        NOT NULL,
    created_by  TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (site_id, environment, prefix),
    FOREIGN KEY (site_id, environment) REFERENCES site_environments (site_id, name) ON UPDATE CASCADE ON DELETE CASCADE,
    FOREIGN KEY (site_id, prefix) REFERENCES site_media (site_id, prefix) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_site_environment_media_library ON site_environment_media (scope, scope_id);
DROP TRIGGER IF EXISTS site_environment_media_site_changed ON site_environment_media;
CREATE TRIGGER site_environment_media_site_changed AFTER INSERT OR UPDATE OR DELETE ON site_environment_media
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();

-- When an environment's folders last changed: an approval to change them holds
-- for the folders it was asked against.
ALTER TABLE site_environments ADD COLUMN IF NOT EXISTS folders_changed_at TIMESTAMPTZ;

-- Every folder a site serves, whichever of its environments serve it.
CREATE OR REPLACE VIEW site_mounted_folders AS
    SELECT site_id, scope, scope_id, folder FROM site_media
    UNION
    SELECT site_id, scope, scope_id, folder FROM site_environment_media;

-- A folder whose records are pages (#2955), and one render of a release with
-- an environment's records. files is what it serves and state what the next
-- render starts from, each gzipped JSON.
ALTER TABLE site_media ADD COLUMN IF NOT EXISTS content BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE IF NOT EXISTS site_renders (
    id         TEXT        PRIMARY KEY,
    site_id    TEXT        NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
    records    INTEGER     NOT NULL,
    pages      INTEGER     NOT NULL,
    files      BYTEA       NOT NULL,
    state      BYTEA       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    retired_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_site_renders_site ON site_renders (site_id);

-- render_id is the render the environment serves in place of its release's own
-- files. content_stamp is the records it was last rendered for, well or not,
-- and content_failures the ones that did not render.
ALTER TABLE site_environments
    ADD COLUMN IF NOT EXISTS render_id           TEXT REFERENCES site_renders (id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS content_stamp       TEXT  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS content_failures    JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN IF NOT EXISTS content_rendered_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_site_environments_render ON site_environments (render_id) WHERE render_id IS NOT NULL;

-- site_folder asks to change the folders behind an environment.
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity', 'application_rename', 'script_rename', 'site_folder'));
