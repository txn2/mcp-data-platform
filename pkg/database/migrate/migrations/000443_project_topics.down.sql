DELETE FROM portal_thread_files WHERE page_id IS NULL;
ALTER TABLE portal_thread_files DROP CONSTRAINT IF EXISTS chk_thread_files_place;
ALTER TABLE portal_thread_files DROP COLUMN IF EXISTS project_id;
ALTER TABLE portal_thread_files ALTER COLUMN page_id SET NOT NULL;

DELETE FROM portal_thread_uploads WHERE page_id IS NULL;
ALTER TABLE portal_thread_uploads DROP CONSTRAINT IF EXISTS chk_thread_uploads_place;
ALTER TABLE portal_thread_uploads DROP COLUMN IF EXISTS project_id;
ALTER TABLE portal_thread_uploads ALTER COLUMN page_id SET NOT NULL;

DROP TABLE IF EXISTS project_topic_news;
DROP TABLE IF EXISTS portal_thread_work;

DELETE FROM portal_threads WHERE target_type = 'project';
ALTER TABLE portal_threads DROP CONSTRAINT IF EXISTS chk_threads_target;
ALTER TABLE portal_threads
    DROP COLUMN IF EXISTS answer_event_id,
    DROP COLUMN IF EXISTS pinned,
    DROP COLUMN IF EXISTS tags,
    DROP COLUMN IF EXISTS project_id;
ALTER TABLE portal_threads ADD CONSTRAINT chk_threads_target CHECK (
    (target_type = 'standalone'     AND asset_id IS NULL AND collection_id IS NULL AND prompt_id IS NULL AND knowledge_page_id IS NULL) OR
    (target_type = 'asset'          AND asset_id IS NOT NULL AND collection_id IS NULL AND prompt_id IS NULL AND knowledge_page_id IS NULL) OR
    (target_type = 'collection'     AND asset_id IS NULL AND collection_id IS NOT NULL AND prompt_id IS NULL AND knowledge_page_id IS NULL) OR
    (target_type = 'prompt'         AND asset_id IS NULL AND collection_id IS NULL AND prompt_id IS NOT NULL AND knowledge_page_id IS NULL) OR
    (target_type = 'knowledge_page' AND asset_id IS NULL AND collection_id IS NULL AND prompt_id IS NULL AND knowledge_page_id IS NOT NULL)
);
