DROP TABLE IF EXISTS api_catalog_spec_replaced;
DROP TABLE IF EXISTS api_catalog_spec_facts;
ALTER TABLE api_catalog_spec_changes DROP COLUMN IF EXISTS content_hash;
ALTER TABLE api_catalog_specs DROP COLUMN IF EXISTS changed_by, DROP COLUMN IF EXISTS changed_at;
ALTER TABLE api_catalogs DROP COLUMN IF EXISTS changed_by, DROP COLUMN IF EXISTS changed_at;
