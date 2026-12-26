-- The list of all files (#3613) read and sorted every file for its first page,
-- and again for the numbers beside each filter.
--
-- The first two are its orders, by name and by the newest change. The third
-- holds every column the numbers are counted from. A media type is the one
-- column of it that had no greatest length, and an index row is at most 2.7 kB:
-- a type of more than 255 characters keeps the type alone, without parameters.
UPDATE resources SET mime_type = left(split_part(mime_type, ';', 1), 255) WHERE length(mime_type) > 255;

CREATE INDEX IF NOT EXISTS idx_resources_by_name ON resources (LOWER(display_name), id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_resources_by_change ON resources (updated_at DESC NULLS LAST, id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_resources_counted ON resources
    (scope, scope_id, updated_at, last_read_at, mime_type, uploader_email, uploader_sub, id) WHERE deleted_at IS NULL;
