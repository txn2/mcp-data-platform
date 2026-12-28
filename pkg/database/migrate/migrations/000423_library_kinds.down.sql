DROP TRIGGER IF EXISTS trg_sites_library ON sites;
DROP TRIGGER IF EXISTS trg_applications_library_renamed ON applications;
DROP TRIGGER IF EXISTS trg_applications_library ON applications;
DROP TRIGGER IF EXISTS trg_scripts_library ON scripts;
DROP TRIGGER IF EXISTS trg_prompts_library ON prompts;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_library ON portal_knowledge_pages;
DROP TRIGGER IF EXISTS trg_projects_library ON projects;
DROP FUNCTION IF EXISTS library_follow();
DROP INDEX IF EXISTS idx_portal_favorites_target;
DELETE FROM portal_favorites WHERE target_type NOT IN ('asset', 'collection', 'view');
ALTER TABLE portal_favorites DROP CONSTRAINT IF EXISTS portal_favorites_target_type_check;
ALTER TABLE portal_favorites ADD CONSTRAINT portal_favorites_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view'));
DELETE FROM portal_opens WHERE target_type NOT IN ('asset', 'collection', 'view', 'resource');
ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view', 'resource'));
