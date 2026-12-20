DELETE FROM project_links WHERE kind = 'secret';
ALTER TABLE project_links DROP CONSTRAINT IF EXISTS project_links_kind_check;
ALTER TABLE project_links ADD CONSTRAINT project_links_kind_check
    CHECK (kind IN ('site', 'application', 'automation', 'asset', 'collection', 'resource',
                    'resource_folder', 'knowledge_page', 'prompt', 'connection',
                    'webhook_source', 'dataset'));
