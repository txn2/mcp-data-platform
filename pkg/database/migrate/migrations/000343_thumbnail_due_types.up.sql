-- The renderer's queue is read by type (#3564): each distinct type among the
-- due rows is matched against the drawable patterns once. These indexes let
-- those types be read one probe each, instead of from every due row, which
-- after a large import is most of the table. They hold due rows alone.
--
-- A type is cut at 255 characters: an index entry has a size limit, and a type
-- longer than that is not a media type.
CREATE INDEX IF NOT EXISTS idx_resources_thumbnail_due_type
    ON resources ((left(mime_type, 255))) WHERE thumbnail_due_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_portal_assets_thumbnail_due_type
    ON portal_assets ((left(content_type, 255))) WHERE thumbnail_due_at IS NOT NULL;
