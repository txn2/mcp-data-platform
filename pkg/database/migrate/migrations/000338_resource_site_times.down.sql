DROP TRIGGER IF EXISTS resources_site_changed ON resources;
CREATE TRIGGER resources_site_changed
    AFTER INSERT OR DELETE OR UPDATE OF scope, scope_id, path, filename, mime_type, size_bytes, s3_key, uri ON resources
    FOR EACH STATEMENT EXECUTE FUNCTION site_files_changed();
ALTER TABLE site_environments DROP COLUMN IF EXISTS content_next_at;
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_visible_order_check;
ALTER TABLE resources DROP COLUMN IF EXISTS visible_until, DROP COLUMN IF EXISTS visible_from;
