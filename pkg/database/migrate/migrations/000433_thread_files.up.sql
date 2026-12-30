-- The files of a discussion (#3595). A file is an ordinary resource; these rows
-- only name it, so neither has a key to the resource: a deleted file leaves its
-- name in the comment.

-- Uploaded in a comment's box and not posted yet. A day old, the file is
-- deleted with the row.
CREATE TABLE IF NOT EXISTS portal_thread_uploads (
    resource_id TEXT PRIMARY KEY,
    page_id     TEXT NOT NULL REFERENCES portal_knowledge_pages(id) ON DELETE CASCADE,
    uploaded_by TEXT NOT NULL,
    uploaded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_portal_thread_uploads_at ON portal_thread_uploads (uploaded_at);

-- Posted with a comment. The row outlives the comment, so the item's Files
-- still names what was attached to it.
CREATE TABLE IF NOT EXISTS portal_thread_files (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    page_id     TEXT NOT NULL REFERENCES portal_knowledge_pages(id) ON DELETE CASCADE,
    event_id    TEXT REFERENCES portal_thread_events(id) ON DELETE SET NULL,
    resource_id TEXT NOT NULL,
    name        TEXT NOT NULL,
    position    INTEGER NOT NULL DEFAULT 0,
    added_by    TEXT NOT NULL DEFAULT '',
    added_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (event_id, resource_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_thread_files_page ON portal_thread_files (page_id);
CREATE INDEX IF NOT EXISTS idx_portal_thread_files_resource ON portal_thread_files (resource_id);
