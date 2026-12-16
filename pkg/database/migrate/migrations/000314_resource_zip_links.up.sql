-- 000314: the zip links to several managed resources (#3089).
--
-- A zip link's URL carries only its signed id, so it is as short for a
-- thousand files as for two. The files it holds are fixed when it is minted
-- and kept here: each file's id, the object its content was in then, and its
-- name in the zip. Who minted the link is kept for the record. Content is
-- never stored. A row is deleted once its link has expired, swept as links
-- are minted.
CREATE TABLE IF NOT EXISTS resource_zip_links (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    minted_by  TEXT NOT NULL DEFAULT '',
    files      JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_resource_zip_links_expires ON resource_zip_links (expires_at);
