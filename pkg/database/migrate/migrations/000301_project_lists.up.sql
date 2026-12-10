-- #2987: a project field an administrator marks to show in project lists is
-- a column of the sub-projects table on a parent's Overview and of the index.
ALTER TABLE project_fields ADD COLUMN IF NOT EXISTS show_in_lists BOOLEAN NOT NULL DEFAULT FALSE;

-- #2989: one resource file of any library is linked to a project, without
-- being copied, as kind resource.
ALTER TABLE project_links DROP CONSTRAINT IF EXISTS project_links_kind_check;
ALTER TABLE project_links ADD CONSTRAINT project_links_kind_check
    CHECK (kind IN ('site', 'application', 'automation', 'asset', 'collection', 'resource',
                    'resource_folder', 'knowledge_page', 'prompt', 'connection'));
