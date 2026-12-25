DROP TABLE IF EXISTS catalog_import_skips;
ALTER TABLE catalog_imports
    DROP COLUMN IF EXISTS outcome,
    DROP COLUMN IF EXISTS progress,
    DROP COLUMN IF EXISTS stop_requested_by,
    DROP COLUMN IF EXISTS stop_requested_at;
ALTER TABLE catalog_documents
    DROP COLUMN IF EXISTS made_from,
    DROP COLUMN IF EXISTS api_catalog,
    DROP COLUMN IF EXISTS missing_since;
ALTER TABLE catalog_scan_state DROP COLUMN IF EXISTS finished_at;
DROP TABLE IF EXISTS catalog_scan_work;
