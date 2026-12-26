-- Trash says who deleted each thing (#3357), and a shared file is new to a
-- person until they open it, as an asset is (#3351). A thing in Trash keeps its
-- attributes, which a restore brings back; the row's DELETE clears them.
DROP TRIGGER IF EXISTS trg_portal_assets_attributes_deleted ON portal_assets;
DROP TRIGGER IF EXISTS trg_portal_collections_attributes_deleted ON portal_collections;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_deleted ON portal_knowledge_pages;
ALTER TABLE portal_assets      ADD COLUMN IF NOT EXISTS deleted_by TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_collections ADD COLUMN IF NOT EXISTS deleted_by TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_views       ADD COLUMN IF NOT EXISTS deleted_by TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_portal_views_deleted_at ON portal_views (deleted_at) WHERE deleted_at IS NOT NULL;

ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view', 'resource'));

-- A file shared before opens were counted is not new to anyone: this row keeps
-- when counting began, under a person and a file nobody has.
INSERT INTO portal_opens (user_id, target_type, target_id) VALUES ('*', 'resource', '*') ON CONFLICT DO NOTHING;

CREATE OR REPLACE FUNCTION resource_opens_follow() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    DELETE FROM portal_opens WHERE target_type = 'resource' AND target_id = OLD.id;
    RETURN NULL;
END $$;
DROP TRIGGER IF EXISTS trg_resources_opens ON resources;
CREATE TRIGGER trg_resources_opens AFTER DELETE ON resources FOR EACH ROW EXECUTE FUNCTION resource_opens_follow();
