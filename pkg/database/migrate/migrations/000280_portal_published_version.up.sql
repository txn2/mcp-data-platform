-- The published version of an asset (#2510): the version readers are served
-- while the owner and editors keep saving newer ones. NULL serves the newest.
-- An application release's pin (released_version, #2411) takes precedence:
-- one rule, ServedVersion, decides which version a route serves.
ALTER TABLE portal_assets ADD COLUMN IF NOT EXISTS published_version INT;

-- Publishing, publishing the latest and stopping the pin are recorded in the
-- asset's mark history beside its status and verification changes.
ALTER TABLE portal_asset_mark_events DROP CONSTRAINT IF EXISTS portal_asset_mark_events_kind_check;
ALTER TABLE portal_asset_mark_events ADD CONSTRAINT portal_asset_mark_events_kind_check
    CHECK (kind IN ('status', 'verification', 'published'));

-- A tile is drawn from the version readers are served, so a change of the
-- published version (or a release's pin) makes the asset due for a tile.
DROP TRIGGER IF EXISTS trg_portal_assets_thumbnail_due ON portal_assets;
CREATE TRIGGER trg_portal_assets_thumbnail_due
    BEFORE INSERT OR UPDATE OF content_type, size_bytes, current_version, deleted_at, thumbnail_s3_key,
        thumbnail_dark_s3_key, thumbnail_version, thumbnail_dark_version, thumbnail_renderer, thumbnail_failed_version,
        published_version, released_version
    ON portal_assets
    FOR EACH ROW EXECUTE FUNCTION thumbnail_mark_due();
