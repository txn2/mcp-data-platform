-- 000426: a site environment's tile that could not be drawn is tried again
-- (#3706). retry_at is when, tries how often in a row it was not drawn whole,
-- and asked_at when a person asked for a new one, until it is there.
ALTER TABLE site_tiles
    ADD COLUMN IF NOT EXISTS retry_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS tries INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS asked_at TIMESTAMPTZ;
