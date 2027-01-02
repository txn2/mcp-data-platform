-- The files that were sent in General stay in Resources.
DELETE FROM portal_thread_uploads WHERE page_id IS NULL AND project_id IS NULL;
ALTER TABLE portal_thread_uploads DROP CONSTRAINT IF EXISTS chk_thread_uploads_place;
ALTER TABLE portal_thread_uploads ADD CONSTRAINT chk_thread_uploads_place CHECK (num_nonnulls(page_id, project_id) = 1);
DROP INDEX IF EXISTS idx_chat_messages_general;
DELETE FROM notifications WHERE category = 'chat' AND payload ->> 'item_id' = 'general';
DELETE FROM chats WHERE id = 'general';
-- The trigger put them on the list of files to delete.
DELETE FROM chat_files_gone WHERE resource_id IN (SELECT id FROM resources WHERE scope = 'global' AND path = 'chat');
ALTER TABLE chats DROP CONSTRAINT IF EXISTS chk_chats_whose;
ALTER TABLE chats ADD CONSTRAINT chk_chats_whose CHECK (num_nonnulls(project_id, people_key) = 1 AND (project_id IS NULL OR project_id = id));
