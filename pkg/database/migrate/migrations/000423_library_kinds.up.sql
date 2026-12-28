-- A person opens and stars everything they work on (#3654): a project, a
-- knowledge page, a prompt, an automation, an application and a site as well as
-- an asset, a collection and a view. A file is opened and not starred. An
-- application and a site are known by name, as project_links knows them; the
-- others by id.
ALTER TABLE portal_opens DROP CONSTRAINT IF EXISTS portal_opens_target_type_check;
ALTER TABLE portal_opens ADD CONSTRAINT portal_opens_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view', 'resource', 'project', 'knowledge_page', 'prompt', 'automation', 'application', 'site'));
ALTER TABLE portal_favorites DROP CONSTRAINT IF EXISTS portal_favorites_target_type_check;
ALTER TABLE portal_favorites ADD CONSTRAINT portal_favorites_target_type_check
    CHECK (target_type IN ('asset', 'collection', 'view', 'project', 'knowledge_page', 'prompt', 'automation', 'application', 'site'));

-- What names an item, for the triggers below; opens have theirs from 000262.
CREATE INDEX IF NOT EXISTS idx_portal_favorites_target ON portal_favorites (target_type, target_id);

-- An open or a star outlives no item, whatever path deletes it, and follows an
-- application that is renamed. The arguments are the item's kind and the column
-- it is known by.
CREATE OR REPLACE FUNCTION library_follow() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE
    was   TEXT;
    is_at TEXT;
BEGIN
    EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO was USING OLD;
    IF TG_OP = 'UPDATE' THEN
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO is_at USING NEW;
        UPDATE portal_opens SET target_id = is_at WHERE target_type = TG_ARGV[0] AND target_id = was;
        UPDATE portal_favorites SET target_id = is_at WHERE target_type = TG_ARGV[0] AND target_id = was;
        RETURN NULL;
    END IF;
    DELETE FROM portal_opens WHERE target_type = TG_ARGV[0] AND target_id = was;
    DELETE FROM portal_favorites WHERE target_type = TG_ARGV[0] AND target_id = was;
    RETURN NULL;
END $$;

DROP TRIGGER IF EXISTS trg_projects_library ON projects;
CREATE TRIGGER trg_projects_library AFTER DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION library_follow('project', 'id');
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_library ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_library AFTER DELETE ON portal_knowledge_pages
    FOR EACH ROW EXECUTE FUNCTION library_follow('knowledge_page', 'id');
DROP TRIGGER IF EXISTS trg_prompts_library ON prompts;
CREATE TRIGGER trg_prompts_library AFTER DELETE ON prompts
    FOR EACH ROW EXECUTE FUNCTION library_follow('prompt', 'id');
DROP TRIGGER IF EXISTS trg_scripts_library ON scripts;
CREATE TRIGGER trg_scripts_library AFTER DELETE ON scripts
    FOR EACH ROW EXECUTE FUNCTION library_follow('automation', 'id');
DROP TRIGGER IF EXISTS trg_applications_library ON applications;
CREATE TRIGGER trg_applications_library AFTER DELETE ON applications
    FOR EACH ROW EXECUTE FUNCTION library_follow('application', 'name');
DROP TRIGGER IF EXISTS trg_applications_library_renamed ON applications;
CREATE TRIGGER trg_applications_library_renamed AFTER UPDATE OF name ON applications
    FOR EACH ROW WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION library_follow('application', 'name');
DROP TRIGGER IF EXISTS trg_sites_library ON sites;
CREATE TRIGGER trg_sites_library AFTER DELETE ON sites
    FOR EACH ROW EXECUTE FUNCTION library_follow('site', 'name');
