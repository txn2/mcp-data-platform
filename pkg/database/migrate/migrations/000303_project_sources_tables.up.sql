-- #2996: a project links a webhook source (an administrator links it) and a
-- catalog table, by its mcp:dataset: reference.
ALTER TABLE project_links DROP CONSTRAINT IF EXISTS project_links_kind_check;
ALTER TABLE project_links ADD CONSTRAINT project_links_kind_check
    CHECK (kind IN ('site', 'application', 'automation', 'asset', 'collection', 'resource',
                    'resource_folder', 'knowledge_page', 'prompt', 'connection',
                    'webhook_source', 'dataset'));
