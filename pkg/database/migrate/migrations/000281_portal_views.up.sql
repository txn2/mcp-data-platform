-- Views: saved, named filters over assets (#2505), and the sources each asset
-- was built from, which a view filters by.
--
-- A view stores a definition, never a list: it is run for the person opening
-- it, under the portal's reach rule, so sharing one grants nothing. Two people
-- opening one view can see different rows and counts.
CREATE TABLE IF NOT EXISTS portal_views (
    id          TEXT PRIMARY KEY,
    owner_id    TEXT NOT NULL DEFAULT '',
    owner_email TEXT NOT NULL DEFAULT '',
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    filters     JSONB NOT NULL DEFAULT '{}'::jsonb,
    sort        TEXT NOT NULL DEFAULT '',
    layout      TEXT NOT NULL DEFAULT 'grid'
                CHECK (layout IN ('grid', 'table', 'board_status', 'board_tag')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_portal_views_owner_id ON portal_views (owner_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_portal_views_owner_email ON portal_views (LOWER(owner_email)) WHERE deleted_at IS NULL;

-- Who a view is shared with: one person (by id or address), one persona, or
-- everyone signed in. Exactly one audience per row. The share lets its
-- audience read the definition (viewer) or change it (editor); it never lets
-- anyone open an asset they could not open before.
CREATE TABLE IF NOT EXISTS portal_view_shares (
    id                  TEXT PRIMARY KEY,
    view_id             TEXT NOT NULL REFERENCES portal_views(id) ON DELETE CASCADE,
    shared_with_user_id TEXT NOT NULL DEFAULT '',
    shared_with_email   TEXT NOT NULL DEFAULT '',
    shared_with_persona TEXT NOT NULL DEFAULT '',
    everyone            BOOLEAN NOT NULL DEFAULT FALSE,
    permission          TEXT NOT NULL DEFAULT 'viewer' CHECK (permission IN ('viewer', 'editor')),
    created_by          TEXT NOT NULL DEFAULT '',
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at          TIMESTAMPTZ,
    CONSTRAINT chk_view_share_audience CHECK (
        (CASE WHEN shared_with_user_id <> '' OR shared_with_email <> '' THEN 1 ELSE 0 END)
        + (CASE WHEN shared_with_persona <> '' THEN 1 ELSE 0 END)
        + (CASE WHEN everyone THEN 1 ELSE 0 END) = 1
    )
);

CREATE INDEX IF NOT EXISTS idx_portal_view_shares_view ON portal_view_shares (view_id) WHERE revoked_at IS NULL;

-- A view can be favorited and opened like an asset or a collection.
ALTER TABLE portal_favorites DROP CONSTRAINT IF EXISTS portal_favorites_target_type_check;
ALTER TABLE portal_favorites ADD CONSTRAINT portal_favorites_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view'));
ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view'));

-- The connection and table (or API operation, or GraphQL operation) each
-- asset's provenance names, derived from its captures when they are written,
-- so a view filters by source without reading every asset's provenance.
CREATE TABLE IF NOT EXISTS portal_asset_sources (
    asset_id   TEXT NOT NULL,
    connection TEXT NOT NULL,
    kind       TEXT NOT NULL CHECK (kind IN ('sql', 'api', 'graphql')),
    target     TEXT NOT NULL,
    PRIMARY KEY (asset_id, connection, kind, target)
);

CREATE INDEX IF NOT EXISTS idx_portal_asset_sources_target ON portal_asset_sources (connection, target);
CREATE INDEX IF NOT EXISTS idx_portal_asset_sources_by_target ON portal_asset_sources (target);

-- How many of an asset's captures its sources were last derived from, so the
-- backfill pass reads each asset once and again only after a new capture.
CREATE TABLE IF NOT EXISTS portal_asset_sources_indexed (
    asset_id   TEXT PRIMARY KEY,
    captures   INTEGER NOT NULL,
    indexed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
