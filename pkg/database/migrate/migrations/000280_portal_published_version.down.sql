DROP TRIGGER IF EXISTS trg_portal_assets_thumbnail_due ON portal_assets;
CREATE TRIGGER trg_portal_assets_thumbnail_due
    BEFORE INSERT OR UPDATE OF content_type, size_bytes, current_version, deleted_at, thumbnail_s3_key,
        thumbnail_dark_s3_key, thumbnail_version, thumbnail_dark_version, thumbnail_renderer, thumbnail_failed_version
    ON portal_assets
    FOR EACH ROW EXECUTE FUNCTION thumbnail_mark_due();
DELETE FROM portal_asset_mark_events WHERE kind = 'published';
ALTER TABLE portal_asset_mark_events DROP CONSTRAINT IF EXISTS portal_asset_mark_events_kind_check;
ALTER TABLE portal_asset_mark_events ADD CONSTRAINT portal_asset_mark_events_kind_check
    CHECK (kind IN ('status', 'verification'));
ALTER TABLE portal_assets DROP COLUMN IF EXISTS published_version;
