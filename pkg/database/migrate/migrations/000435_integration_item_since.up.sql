-- A script answers that an item is not ready yet (#3746). pending_since is when
-- it first said so, kept until it answers ready or failed, and NULL otherwise.
ALTER TABLE integration_items ADD COLUMN IF NOT EXISTS pending_since TIMESTAMPTZ;
