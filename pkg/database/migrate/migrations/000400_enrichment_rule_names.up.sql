-- A rule gets a name that a list and a warning can show, who changed it last,
-- and why the platform turned it off (#3466). The release before this one
-- leaves the three as they are.
ALTER TABLE gateway_enrichment_rules ADD COLUMN IF NOT EXISTS name TEXT NOT NULL DEFAULT '';
ALTER TABLE gateway_enrichment_rules ADD COLUMN IF NOT EXISTS updated_by TEXT NOT NULL DEFAULT '';
ALTER TABLE gateway_enrichment_rules ADD COLUMN IF NOT EXISTS off_reason TEXT NOT NULL DEFAULT '';
