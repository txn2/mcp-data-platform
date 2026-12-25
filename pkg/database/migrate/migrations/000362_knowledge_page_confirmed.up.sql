-- Who last said that a page is still right, and when (#3336). It is not a
-- change of the page: updated_at and the version stay as they are.
ALTER TABLE portal_knowledge_pages
    ADD COLUMN IF NOT EXISTS confirmed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS confirmed_by TEXT NOT NULL DEFAULT '';
