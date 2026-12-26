-- An edit refused because somebody saved first says who did (#3362, #3365, #3353).
-- Empty is a row last written before this, or by nobody signed in.
ALTER TABLE portal_assets      ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_collections ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';
ALTER TABLE portal_views       ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';
ALTER TABLE resources          ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';
