-- A registered table can be changed on its page (#3432), so it says which change is the last one.
-- columns_asked keeps the names and types of a table whose first conversion has not finished, so it can be tried again.
ALTER TABLE table_registrations
    ADD COLUMN IF NOT EXISTS revision INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS changed_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS changed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS columns_asked JSONB NOT NULL DEFAULT '[]'::jsonb;
