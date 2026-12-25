-- A deleted file stays in Trash for 30 days, as an asset does (#3349, #3353).
-- Its row leaves its library for one nobody has (scope user, scope_id
-- E'\x1ftrash') and gives up its address, so the previous release, which does
-- not know these columns, lists and serves it to nobody either.
ALTER TABLE resources
    ADD COLUMN IF NOT EXISTS deleted_at            TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS deleted_by            TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS deleted_from_scope    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS deleted_from_scope_id TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS deleted_from_uri      TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_resources_deleted_at ON resources (deleted_at) WHERE deleted_at IS NOT NULL;
