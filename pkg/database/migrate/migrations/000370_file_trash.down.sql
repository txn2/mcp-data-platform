-- Without the columns nothing says where a file in Trash came from, so what is
-- in Trash goes for good.
DELETE FROM resources WHERE deleted_at IS NOT NULL;
DROP INDEX IF EXISTS idx_resources_deleted_at;
ALTER TABLE resources
    DROP COLUMN IF EXISTS deleted_from_uri,
    DROP COLUMN IF EXISTS deleted_from_scope_id,
    DROP COLUMN IF EXISTS deleted_from_scope,
    DROP COLUMN IF EXISTS deleted_by,
    DROP COLUMN IF EXISTS deleted_at;
