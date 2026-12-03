-- Vendor knowledge for API catalogs (#2880): the archive of pages and
-- automations a catalog's vendor publishes, pulled only while a trusted
-- connection references the catalog.

-- api_catalog_knowledge is where a catalog's archive is and how it is kept
-- current. url may carry a vendor key in its query: it is read by the admin
-- catalog routes only, shown with its query masked, and never written to an
-- error, a change report, a notification, a log or an audit row.
CREATE TABLE IF NOT EXISTS api_catalog_knowledge (
    catalog_id               TEXT        PRIMARY KEY REFERENCES api_catalogs (id) ON DELETE CASCADE,
    url                      TEXT        NOT NULL,
    hold_changes             BOOLEAN     NOT NULL DEFAULT FALSE,
    refresh_interval_seconds INTEGER     NOT NULL DEFAULT 86400 CHECK (refresh_interval_seconds >= 0),
    etag                     TEXT        NOT NULL DEFAULT '',
    vendor_name              TEXT        NOT NULL DEFAULT '',
    entry_slug               TEXT        NOT NULL DEFAULT '',
    next_check_at            TIMESTAMPTZ,
    last_checked_at          TIMESTAMPTZ,
    last_result              TEXT        NOT NULL DEFAULT ''
        CHECK (last_result IN ('', 'unchanged', 'applied', 'held', 'failed', 'untrusted')),
    last_error               TEXT        NOT NULL DEFAULT '',
    last_applied_at          TIMESTAMPTZ,
    updated_by               TEXT        NOT NULL DEFAULT '',
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_api_catalog_knowledge_due
    ON api_catalog_knowledge (next_check_at)
    WHERE refresh_interval_seconds > 0;

-- api_catalog_knowledge_items is what the last import made of each page and
-- automation the archive held: serving, held for an administrator with the
-- finding that held it, or skipped with the reason. A finding names the
-- field and the kind, never the value.
CREATE TABLE IF NOT EXISTS api_catalog_knowledge_items (
    catalog_id TEXT        NOT NULL REFERENCES api_catalogs (id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL CHECK (kind IN ('page', 'automation')),
    name       TEXT        NOT NULL,
    status     TEXT        NOT NULL CHECK (status IN ('serving', 'held', 'skipped')),
    reason     TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (catalog_id, kind, name)
);

-- api_catalog_knowledge_changes is the history of a catalog's archive: each
-- update applied, held, accepted or discarded. A held update keeps the
-- checked archive in pending until it is accepted or discarded; a catalog has
-- at most one waiting.
CREATE TABLE IF NOT EXISTS api_catalog_knowledge_changes (
    id           TEXT        PRIMARY KEY,
    catalog_id   TEXT        NOT NULL REFERENCES api_catalogs (id) ON DELETE CASCADE,
    status       TEXT        NOT NULL CHECK (status IN ('applied', 'pending', 'discarded', 'superseded')),
    trigger_kind TEXT        NOT NULL CHECK (trigger_kind IN ('schedule', 'manual')),
    report       JSONB       NOT NULL,
    pending      JSONB,
    pending_etag TEXT        NOT NULL DEFAULT '',
    created_by   TEXT        NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    decided_by   TEXT        NOT NULL DEFAULT '',
    decided_at   TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_api_catalog_knowledge_changes_catalog
    ON api_catalog_knowledge_changes (catalog_id, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_catalog_knowledge_changes_one_pending
    ON api_catalog_knowledge_changes (catalog_id) WHERE status = 'pending';

-- vendor_automations are a vendor's templates and libraries, every version
-- kept: a script loading lib:<catalog>/<name>@<version> keeps running the
-- version it names. current marks the version the archive holds now; an
-- automation the archive no longer holds has no current version. params is
-- what a copy of a template asks for, and recordings are the recorded runs
-- its tests replay, by run id, carried into the copy a person saves.
CREATE TABLE IF NOT EXISTS vendor_automations (
    catalog_id  TEXT        NOT NULL REFERENCES api_catalogs (id) ON DELETE CASCADE,
    name        TEXT        NOT NULL,
    version     INTEGER     NOT NULL CHECK (version > 0),
    kind        TEXT        NOT NULL CHECK (kind IN ('template', 'library')),
    description TEXT        NOT NULL DEFAULT '',
    source      TEXT        NOT NULL,
    source_hash TEXT        NOT NULL,
    params      JSONB       NOT NULL DEFAULT '[]',
    recordings  JSONB       NOT NULL DEFAULT '{}',
    current     BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (catalog_id, name, version)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_vendor_automations_current
    ON vendor_automations (catalog_id, name) WHERE current;

-- A vendor page is a knowledge page whose vendor_catalog names the catalog it
-- came from. Its slug is <catalog>/<slug>, so it can never take a platform or
-- deployment page's slug; it is read-only, and seen only by a caller whose
-- persona reaches a trusted connection of the catalog.
ALTER TABLE portal_knowledge_pages ADD COLUMN IF NOT EXISTS vendor_catalog TEXT;
CREATE INDEX IF NOT EXISTS idx_portal_knowledge_pages_vendor
    ON portal_knowledge_pages (vendor_catalog) WHERE vendor_catalog IS NOT NULL;
