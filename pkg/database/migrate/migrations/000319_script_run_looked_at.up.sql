-- That somebody looked at a failed run (#3170): when, who, and what they
-- found. A failed run with a looked_at no longer counts as the script
-- failing, so its next failed run starts a new failure. looked_at is NULL on
-- a run nobody has looked at, and on every run that did not fail.
ALTER TABLE script_runs
    ADD COLUMN IF NOT EXISTS looked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS looked_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS looked_note TEXT NOT NULL DEFAULT '';
