-- A deleted API catalog's vendor pages are retired with it (#2889).
--
-- portal_knowledge_pages.vendor_catalog names the catalog a vendor page was
-- imported for, as plain text: it has no foreign key, so a page outlived its
-- catalog, and a catalog created later with the same id served it as soon as
-- one of its connections was trusted. Catalog ids are a name and a version, so
-- reusing one after a delete is ordinary.
--
-- Deleting a catalog now retires its vendor pages as a page the archive no
-- longer holds is retired: deleted_at set and the slug released, the versions
-- kept. A trigger, so every path that deletes a catalog does it in the same
-- transaction. Removing only a catalog's knowledge URL leaves its pages, as
-- documented ("Vendor pages stay until hidden").
CREATE OR REPLACE FUNCTION retire_vendor_pages_of_deleted_catalog() RETURNS trigger AS $$
BEGIN
    UPDATE portal_knowledge_pages
       SET deleted_at = COALESCE(deleted_at, NOW()), updated_at = NOW(), slug = NULL
     WHERE builtin AND vendor_catalog = OLD.id AND (deleted_at IS NULL OR slug IS NOT NULL);
    RETURN OLD;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS api_catalogs_retire_vendor_pages ON api_catalogs;
CREATE TRIGGER api_catalogs_retire_vendor_pages
    AFTER DELETE ON api_catalogs
    FOR EACH ROW EXECUTE FUNCTION retire_vendor_pages_of_deleted_catalog();

-- The pages a catalog deleted before this left behind.
UPDATE portal_knowledge_pages p
   SET deleted_at = COALESCE(p.deleted_at, NOW()), updated_at = NOW(), slug = NULL
 WHERE p.builtin AND p.vendor_catalog IS NOT NULL
   AND (p.deleted_at IS NULL OR p.slug IS NOT NULL)
   AND NOT EXISTS (SELECT 1 FROM api_catalogs c WHERE c.id = p.vendor_catalog);
