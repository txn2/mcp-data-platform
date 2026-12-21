-- The stored files a call sent (#3201): each one's part of the body, its
-- reference, version, size and SHA-256. Never a name or a byte of the file.
-- NULL on a call that sent none.
ALTER TABLE call_records ADD COLUMN IF NOT EXISTS files_sent JSONB;

-- One change saved to several scripts at once (#3200): every version it wrote
-- carries the same id and how many scripts it saved, which still says so once
-- one of them is deleted. Both NULL on a version saved alone.
ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS change_id TEXT;
ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS change_scripts INTEGER;
CREATE INDEX IF NOT EXISTS idx_script_versions_change
    ON script_versions(change_id) WHERE change_id IS NOT NULL;
