ALTER TABLE projects
    DROP COLUMN IF EXISTS pinned_page_id,
    DROP COLUMN IF EXISTS page_order;
