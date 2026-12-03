DROP TABLE IF EXISTS portal_asset_sources_indexed;
DROP TABLE IF EXISTS portal_asset_sources;

DELETE FROM portal_opens WHERE target_type = 'view';
ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection'));
DELETE FROM portal_favorites WHERE target_type = 'view';
ALTER TABLE portal_favorites DROP CONSTRAINT IF EXISTS portal_favorites_target_type_check;
ALTER TABLE portal_favorites ADD CONSTRAINT portal_favorites_target_type_check
    CHECK (target_type IN ('asset', 'collection'));

DROP TABLE IF EXISTS portal_view_shares;
DROP TABLE IF EXISTS portal_views;
