-- The rows keep the empty list they were given: it says the same.
ALTER TABLE portal_assets DROP CONSTRAINT IF EXISTS portal_assets_tags_list;
ALTER TABLE portal_knowledge_pages DROP CONSTRAINT IF EXISTS portal_knowledge_pages_tags_list;
ALTER TABLE portal_knowledge_page_versions DROP CONSTRAINT IF EXISTS portal_knowledge_page_versions_tags_list;
