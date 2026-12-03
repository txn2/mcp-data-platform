DROP INDEX IF EXISTS idx_portal_knowledge_pages_vendor;
ALTER TABLE portal_knowledge_pages DROP COLUMN IF EXISTS vendor_catalog;
DROP TABLE IF EXISTS vendor_automations;
DROP TABLE IF EXISTS api_catalog_knowledge_changes;
DROP TABLE IF EXISTS api_catalog_knowledge_items;
DROP TABLE IF EXISTS api_catalog_knowledge;
