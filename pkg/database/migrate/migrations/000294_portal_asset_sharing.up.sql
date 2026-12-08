-- Whether an asset's editors may add people who can view it (#2940). An asset
-- with no row lets them.
CREATE TABLE IF NOT EXISTS portal_asset_sharing (
    asset_id      TEXT        PRIMARY KEY REFERENCES portal_assets (id) ON DELETE CASCADE,
    editors_share BOOLEAN     NOT NULL,
    set_by        TEXT        NOT NULL DEFAULT '',
    set_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
