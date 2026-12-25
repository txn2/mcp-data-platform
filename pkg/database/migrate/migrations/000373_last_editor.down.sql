ALTER TABLE resources          DROP COLUMN IF EXISTS updated_by;
ALTER TABLE portal_views       DROP COLUMN IF EXISTS updated_by;
ALTER TABLE portal_collections DROP COLUMN IF EXISTS updated_by;
ALTER TABLE portal_assets      DROP COLUMN IF EXISTS updated_by;
