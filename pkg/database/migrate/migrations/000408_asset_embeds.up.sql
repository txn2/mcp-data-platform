-- The websites the current version of an asset shows content of, so Settings
-- can say what a website taken off the list breaks (#3518). version is the
-- one that was read: an asset saved since is read again.
CREATE TABLE IF NOT EXISTS portal_asset_embeds (
    asset_id TEXT PRIMARY KEY REFERENCES portal_assets(id) ON DELETE CASCADE,
    version  INTEGER NOT NULL,
    hosts    TEXT[] NOT NULL DEFAULT '{}'
);
