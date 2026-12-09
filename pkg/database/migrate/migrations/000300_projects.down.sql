DROP INDEX IF EXISTS idx_portal_knowledge_pages_project;
UPDATE portal_knowledge_pages SET deleted_at = NOW() WHERE project_id IS NOT NULL AND deleted_at IS NULL;
ALTER TABLE portal_knowledge_pages DROP COLUMN IF EXISTS parent_page_id;
DELETE FROM resources WHERE scope = 'project';
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_scope_id_required;
ALTER TABLE resources ADD CONSTRAINT resources_scope_id_required CHECK (
    (scope = 'global' AND scope_id IS NULL) OR
    (scope IN ('persona', 'user') AND scope_id IS NOT NULL)
);
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_scope_check;
ALTER TABLE resources ADD CONSTRAINT resources_scope_check CHECK (scope IN ('global', 'persona', 'user'));
DROP TABLE IF EXISTS project_relations;
DROP TABLE IF EXISTS project_links;
DROP TABLE IF EXISTS project_field_values;
DROP TABLE IF EXISTS project_fields;
DROP TABLE IF EXISTS project_members;
DROP TABLE IF EXISTS projects;
