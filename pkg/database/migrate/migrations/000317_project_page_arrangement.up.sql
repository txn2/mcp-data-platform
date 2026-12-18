-- 000317: how a project's linked knowledge pages are listed (#3145).
--
-- page_order: the order a project lead set for the pages linked to the
-- project, as page ids; empty lists them by title.
-- pinned_page_id: the one page a lead pinned to the top of the list for every
-- member; empty for none.
ALTER TABLE projects
    ADD COLUMN IF NOT EXISTS page_order TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS pinned_page_id TEXT NOT NULL DEFAULT '';
