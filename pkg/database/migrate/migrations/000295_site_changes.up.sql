-- 000295: a replica hears of a change to what its site gateway holds (#2965).
--
-- What a hostname serves, a site's mounts and the managed resources they serve
-- are held by each replica until one of these says they changed, so a visitor
-- waits on no query. A notification is sent when its transaction commits, and
-- one transaction sends each payload once however many rows it writes.
CREATE OR REPLACE FUNCTION site_routes_changed() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('site_changed', 'routes');
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION site_files_changed() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('site_changed', 'media');
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS sites_site_changed ON sites;
CREATE TRIGGER sites_site_changed AFTER INSERT OR UPDATE OR DELETE ON sites
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS site_environments_site_changed ON site_environments;
CREATE TRIGGER site_environments_site_changed AFTER INSERT OR UPDATE OR DELETE ON site_environments
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS site_domains_site_changed ON site_domains;
CREATE TRIGGER site_domains_site_changed AFTER INSERT OR UPDATE OR DELETE ON site_domains
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS site_media_site_changed ON site_media;
CREATE TRIGGER site_media_site_changed AFTER INSERT OR UPDATE OR DELETE ON site_media
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS site_releases_site_changed ON site_releases;
CREATE TRIGGER site_releases_site_changed AFTER INSERT OR UPDATE OR DELETE ON site_releases
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS applications_site_changed ON applications;
CREATE TRIGGER applications_site_changed AFTER INSERT OR UPDATE OR DELETE ON applications
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS application_parts_site_changed ON application_parts;
CREATE TRIGGER application_parts_site_changed AFTER INSERT OR UPDATE OR DELETE ON application_parts
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();
DROP TRIGGER IF EXISTS application_environments_site_changed ON application_environments;
CREATE TRIGGER application_environments_site_changed AFTER INSERT OR UPDATE OR DELETE ON application_environments
    FOR EACH STATEMENT EXECUTE FUNCTION site_routes_changed();

-- Only what decides which file a mounted path serves: a thumbnail, a read stamp
-- or an embedding changes none of it.
DROP TRIGGER IF EXISTS resources_site_changed ON resources;
CREATE TRIGGER resources_site_changed
    AFTER INSERT OR DELETE OR UPDATE OF scope, scope_id, path, filename, mime_type, size_bytes, s3_key, uri ON resources
    FOR EACH STATEMENT EXECUTE FUNCTION site_files_changed();
