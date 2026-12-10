DELETE FROM project_links WHERE kind = 'resource';
ALTER TABLE project_links DROP CONSTRAINT IF EXISTS project_links_kind_check;
ALTER TABLE project_links ADD CONSTRAINT project_links_kind_check
    CHECK (kind IN ('site', 'application', 'automation', 'asset', 'collection',
                    'resource_folder', 'knowledge_page', 'prompt', 'connection'));
ALTER TABLE project_fields DROP COLUMN IF EXISTS show_in_lists;
