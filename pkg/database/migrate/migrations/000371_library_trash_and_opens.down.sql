DELETE FROM item_attribute_values v USING portal_assets d WHERE v.item_kind = 'asset' AND v.item_id = d.id AND d.deleted_at IS NOT NULL;
DELETE FROM item_attribute_groups v USING portal_assets d WHERE v.item_kind = 'asset' AND v.item_id = d.id AND d.deleted_at IS NOT NULL;
DELETE FROM item_attribute_values v USING portal_collections d WHERE v.item_kind = 'collection' AND v.item_id = d.id AND d.deleted_at IS NOT NULL;
DELETE FROM item_attribute_groups v USING portal_collections d WHERE v.item_kind = 'collection' AND v.item_id = d.id AND d.deleted_at IS NOT NULL;
DROP TRIGGER IF EXISTS trg_portal_assets_attributes_deleted ON portal_assets;
CREATE TRIGGER trg_portal_assets_attributes_deleted AFTER UPDATE OF deleted_at ON portal_assets
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('asset', 'id');
DROP TRIGGER IF EXISTS trg_portal_collections_attributes_deleted ON portal_collections;
CREATE TRIGGER trg_portal_collections_attributes_deleted AFTER UPDATE OF deleted_at ON portal_collections
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('collection', 'id');
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_deleted ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_attributes_deleted AFTER UPDATE OF deleted_at ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('knowledge_page', 'id');

DROP TRIGGER IF EXISTS trg_resources_opens ON resources;
DROP FUNCTION IF EXISTS resource_opens_follow();
DELETE FROM portal_opens WHERE target_type = 'resource';
ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view'));

DROP INDEX IF EXISTS idx_portal_views_deleted_at;
ALTER TABLE portal_views       DROP COLUMN IF EXISTS deleted_by;
ALTER TABLE portal_collections DROP COLUMN IF EXISTS deleted_by;
ALTER TABLE portal_assets      DROP COLUMN IF EXISTS deleted_by;
