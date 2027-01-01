-- 000449: tags are a list (#3763).
--
-- The tags of an asset and of a knowledge page are a list in a jsonb column that is
-- NOT NULL, which JSON null satisfies. Early releases wrote null for an item without
-- tags, and a statement that opens such a row as a list fails for every row it reads.
-- Every release since v1.61.4 writes a list, so the one before this keeps working.
UPDATE portal_assets SET tags = '[]'::jsonb WHERE jsonb_typeof(tags) <> 'array';
UPDATE portal_knowledge_pages SET tags = '[]'::jsonb WHERE jsonb_typeof(tags) <> 'array';
UPDATE portal_knowledge_page_versions SET tags = '[]'::jsonb WHERE jsonb_typeof(tags) <> 'array';

ALTER TABLE portal_assets DROP CONSTRAINT IF EXISTS portal_assets_tags_list;
ALTER TABLE portal_assets ADD CONSTRAINT portal_assets_tags_list CHECK (jsonb_typeof(tags) = 'array');
ALTER TABLE portal_knowledge_pages DROP CONSTRAINT IF EXISTS portal_knowledge_pages_tags_list;
ALTER TABLE portal_knowledge_pages ADD CONSTRAINT portal_knowledge_pages_tags_list CHECK (jsonb_typeof(tags) = 'array');
ALTER TABLE portal_knowledge_page_versions DROP CONSTRAINT IF EXISTS portal_knowledge_page_versions_tags_list;
ALTER TABLE portal_knowledge_page_versions ADD CONSTRAINT portal_knowledge_page_versions_tags_list CHECK (jsonb_typeof(tags) = 'array');
