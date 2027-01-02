-- 000452: General, the chat that everyone is in (#3611).
--
-- It is the one chat of no project and of no named people. The release before this
-- one runs on this schema during an upgrade: it lists chats by their project or their
-- people, so it never shows this row.
ALTER TABLE chats DROP CONSTRAINT IF EXISTS chk_chats_whose;
ALTER TABLE chats ADD CONSTRAINT chk_chats_whose CHECK (
    CASE WHEN id = 'general' THEN num_nonnulls(project_id, people_key) = 0
         ELSE num_nonnulls(project_id, people_key) = 1 AND (project_id IS NULL OR project_id = id) END);
INSERT INTO chats (id) VALUES ('general') ON CONFLICT (id) DO NOTHING;

-- Somebody whose account is new has not missed what was said before it: this finds
-- the last message of that time.
CREATE INDEX IF NOT EXISTS idx_chat_messages_general ON chat_messages(created_at) WHERE chat_id = 'general';

-- A file that waits to be sent in General is of no page and of no project.
ALTER TABLE portal_thread_uploads DROP CONSTRAINT IF EXISTS chk_thread_uploads_place;
ALTER TABLE portal_thread_uploads ADD CONSTRAINT chk_thread_uploads_place CHECK (num_nonnulls(page_id, project_id) <= 1);
