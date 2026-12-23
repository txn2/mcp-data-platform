-- 000338: when sites show a file (#3253).
--
-- A file with visible_from is on no site before it, and one with visible_until
-- on none from it on. NULL is always. Only sites read them: who may open the
-- file in Resources is unchanged. The previous release writes neither.
ALTER TABLE resources
    ADD COLUMN IF NOT EXISTS visible_from  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS visible_until TIMESTAMPTZ;
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_visible_order_check;
ALTER TABLE resources ADD CONSTRAINT resources_visible_order_check CHECK (visible_until > visible_from);

-- When the pages an environment serves next change by the clock: the first
-- time still ahead in its content folders, NULL for none. A page is cached no
-- longer than that.
ALTER TABLE site_environments ADD COLUMN IF NOT EXISTS content_next_at TIMESTAMPTZ;

-- A time decides which file a mounted path serves, as its address does.
DROP TRIGGER IF EXISTS resources_site_changed ON resources;
CREATE TRIGGER resources_site_changed
    AFTER INSERT OR DELETE OR UPDATE OF scope, scope_id, path, filename, mime_type, size_bytes, s3_key, uri, visible_from, visible_until ON resources
    FOR EACH STATEMENT EXECUTE FUNCTION site_files_changed();
