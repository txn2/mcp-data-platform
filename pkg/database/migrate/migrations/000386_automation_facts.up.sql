-- What the automation pages show and nothing kept (#3410, #3418, #3420): the
-- last day of a schedule, which automation saved a version, and the memory a
-- change by hand replaced, so that it can be put back.
ALTER TABLE script_schedules ADD COLUMN IF NOT EXISTS ends_on DATE;

ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS saved_by_script UUID REFERENCES scripts (id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_script_versions_saved_by ON script_versions (saved_by_script) WHERE saved_by_script IS NOT NULL;

ALTER TABLE script_state
    ADD COLUMN IF NOT EXISTS replaced JSONB,
    ADD COLUMN IF NOT EXISTS replaced_revision BIGINT,
    ADD COLUMN IF NOT EXISTS replaced_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS replaced_at TIMESTAMPTZ;

-- The list of all runs is in the order they were created (#3401).
CREATE INDEX IF NOT EXISTS idx_script_runs_created ON script_runs (created_at DESC, id DESC);
