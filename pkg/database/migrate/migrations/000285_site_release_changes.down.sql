DROP FUNCTION IF EXISTS site_release_changes(TEXT);
DROP FUNCTION IF EXISTS site_release_output(TEXT);
ALTER TABLE site_releases DROP COLUMN IF EXISTS bytes_change;
ALTER TABLE site_releases DROP COLUMN IF EXISTS changes_removed;
ALTER TABLE site_releases DROP COLUMN IF EXISTS changes_changed;
ALTER TABLE site_releases DROP COLUMN IF EXISTS changes_added;
