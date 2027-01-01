-- 000451: chats (#3602, #3603, #3605).
--
-- A chat is a project's, and who opens the project opens it, or it is between two
-- to eight people, and nobody else opens that one. The text, the file names and the
-- files of a chat between people are stored encrypted.
--
-- The release before this one neither reads nor writes these tables. It adds people
-- during an upgrade, who get their id from the default.

-- Who a person is, whatever their address is given to later: somebody who is deleted
-- and added again is somebody else, and opens no chat of the one before.
ALTER TABLE users ADD COLUMN IF NOT EXISTS person_id TEXT NOT NULL DEFAULT gen_random_uuid()::TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_person_id ON users(person_id);

CREATE TABLE IF NOT EXISTS chats (
    -- A project's chat has the project's id.
    id          TEXT        PRIMARY KEY,
    project_id  TEXT        UNIQUE REFERENCES projects(id) ON DELETE CASCADE,
    -- The people of a chat between people, as one value: the same people have one.
    people_key  TEXT        UNIQUE,
    -- The place of the newest message, and the number of the newest change of any
    -- message: whoever writes holds this row, so both rise without a gap.
    last_seq    BIGINT      NOT NULL DEFAULT 0,
    last_change BIGINT      NOT NULL DEFAULT 0,
    created_by  TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_chats_whose CHECK (num_nonnulls(project_id, people_key) = 1 AND (project_id IS NULL OR project_id = id))
);

-- The people of a chat between people. They never change. The address and the name
-- stay for when the account is gone.
CREATE TABLE IF NOT EXISTS chat_people (
    chat_id   TEXT NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    person_id TEXT NOT NULL,
    email     TEXT NOT NULL,
    name      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (chat_id, person_id)
);
CREATE INDEX IF NOT EXISTS idx_chat_people_person ON chat_people(person_id);

CREATE TABLE IF NOT EXISTS chat_messages (
    id         TEXT        PRIMARY KEY,
    chat_id    TEXT        NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    seq        BIGINT      NOT NULL,
    change     BIGINT      NOT NULL,
    -- The message it answers in a thread, always one that answers none itself.
    parent_id  TEXT        REFERENCES chat_messages(id) ON DELETE CASCADE,
    author     TEXT        NOT NULL,
    -- What it was sent with, '' where the person wrote it in the portal.
    sent_with  TEXT        NOT NULL DEFAULT '',
    -- Set where the author told their assistant to go on, which starts the count of
    -- messages that only assistants wrote anew.
    goes_on    BOOLEAN     NOT NULL DEFAULT FALSE,
    body       TEXT        NOT NULL,
    -- What the sender's page named it, so that sending it again sends nothing.
    client_key TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    edited_at  TIMESTAMPTZ,
    deleted_at TIMESTAMPTZ,
    deleted_by TEXT        NOT NULL DEFAULT '',
    -- When the text of a deleted message was erased.
    erased_at  TIMESTAMPTZ,
    UNIQUE (chat_id, seq),
    UNIQUE (chat_id, author, client_key)
);
CREATE INDEX IF NOT EXISTS idx_chat_messages_top ON chat_messages(chat_id, seq) WHERE parent_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_chat_messages_thread ON chat_messages(parent_id, seq) WHERE parent_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_chat_messages_change ON chat_messages(chat_id, change);
CREATE INDEX IF NOT EXISTS idx_chat_messages_author ON chat_messages(author, chat_id);
CREATE INDEX IF NOT EXISTS idx_chat_messages_created ON chat_messages(created_at);
CREATE INDEX IF NOT EXISTS idx_chat_messages_erase ON chat_messages(deleted_at) WHERE deleted_at IS NOT NULL AND erased_at IS NULL;

-- Up to where a person read a chat, and how loud it is for them where they chose.
CREATE TABLE IF NOT EXISTS chat_reads (
    chat_id  TEXT   NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    email    TEXT   NOT NULL,
    read_seq BIGINT NOT NULL DEFAULT 0,
    level    TEXT   CHECK (level IN ('all', 'me', 'none')),
    PRIMARY KEY (chat_id, email)
);
CREATE INDEX IF NOT EXISTS idx_chat_reads_email ON chat_reads(email);

CREATE TABLE IF NOT EXISTS chat_reactions (
    message_id TEXT        NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    email      TEXT        NOT NULL,
    reaction   TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (message_id, email, reaction)
);

-- Who a message names, of those who can open the chat.
CREATE TABLE IF NOT EXISTS chat_mentions (
    message_id TEXT   NOT NULL REFERENCES chat_messages(id) ON DELETE CASCADE,
    chat_id    TEXT   NOT NULL,
    seq        BIGINT NOT NULL,
    email      TEXT   NOT NULL,
    PRIMARY KEY (message_id, email)
);
CREATE INDEX IF NOT EXISTS idx_chat_mentions_email ON chat_mentions(email, chat_id, seq);

-- A file of a message. In a project's chat it is a file of the project's Resources.
-- In a chat between people it is an object of its own, encrypted as its name and its
-- type are. Without a message it was uploaded and not sent yet.
CREATE TABLE IF NOT EXISTS chat_files (
    id          TEXT        PRIMARY KEY,
    chat_id     TEXT        NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
    message_id  TEXT        REFERENCES chat_messages(id) ON DELETE CASCADE,
    position    INTEGER     NOT NULL DEFAULT 0,
    resource_id TEXT,
    object_key  TEXT,
    name        TEXT        NOT NULL,
    mime_type   TEXT        NOT NULL,
    size_bytes  BIGINT      NOT NULL,
    uploaded_by TEXT        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_chat_files_where CHECK (num_nonnulls(resource_id, object_key) = 1)
);
CREATE INDEX IF NOT EXISTS idx_chat_files_message ON chat_files(message_id) WHERE message_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_chat_files_chat ON chat_files(chat_id, created_at);
CREATE INDEX IF NOT EXISTS idx_chat_files_unsent ON chat_files(created_at) WHERE message_id IS NULL;
CREATE INDEX IF NOT EXISTS idx_chat_files_resource ON chat_files(resource_id) WHERE resource_id IS NOT NULL;

-- A file whose content is to be deleted: its row is gone first, in the transaction
-- that deletes the chat, the message or the file.
CREATE TABLE IF NOT EXISTS chat_files_gone (
    id          TEXT        PRIMARY KEY,
    resource_id TEXT,
    object_key  TEXT,
    gone_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE OR REPLACE FUNCTION chat_file_gone() RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO chat_files_gone (id, resource_id, object_key) VALUES (OLD.id, OLD.resource_id, OLD.object_key) ON CONFLICT DO NOTHING;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_chat_files_gone ON chat_files;
CREATE TRIGGER trg_chat_files_gone AFTER DELETE ON chat_files
    FOR EACH ROW EXECUTE FUNCTION chat_file_gone();

-- Who has the portal open, as the replicas say every half minute.
CREATE TABLE IF NOT EXISTS portal_here (
    email   TEXT        PRIMARY KEY,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- One notice for each person and chat that they did not read yet.
CREATE INDEX IF NOT EXISTS idx_notifications_chat
    ON notifications (recipient, (payload ->> 'item_id'))
    WHERE category = 'chat' AND read_at IS NULL;

-- What an open page is told (000447): that a chat changed, by its id, and for a chat
-- between people who they are, so that no other page is asked about it.
CREATE OR REPLACE FUNCTION portal_live_chat() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('portal_live', json_build_object('chat', NEW.id, 'people',
        CASE WHEN NEW.people_key IS NOT NULL THEN (SELECT json_agg(LEFT(p.email, 320)) FROM chat_people p WHERE p.chat_id = NEW.id) END)::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_chats_live ON chats;
CREATE TRIGGER trg_chats_live AFTER UPDATE OF last_change ON chats
    FOR EACH ROW WHEN (OLD.last_change IS DISTINCT FROM NEW.last_change) EXECUTE FUNCTION portal_live_chat();

-- What somebody read or chose in one window is so in their others.
CREATE OR REPLACE FUNCTION portal_live_chat_read() RETURNS TRIGGER AS $$
BEGIN
    PERFORM pg_notify('portal_live', json_build_object('chat', NEW.chat_id, 'people', json_build_array(LEFT(NEW.email, 320)))::TEXT);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_chat_reads_live_new ON chat_reads;
CREATE TRIGGER trg_chat_reads_live_new AFTER INSERT ON chat_reads
    FOR EACH ROW EXECUTE FUNCTION portal_live_chat_read();
DROP TRIGGER IF EXISTS trg_chat_reads_live ON chat_reads;
CREATE TRIGGER trg_chat_reads_live AFTER UPDATE ON chat_reads
    FOR EACH ROW WHEN (OLD.read_seq IS DISTINCT FROM NEW.read_seq OR OLD.level IS DISTINCT FROM NEW.level)
    EXECUTE FUNCTION portal_live_chat_read();

-- A person who turned every kind of email off, or takes every kind in the daily
-- digest, chose that for a kind that is added later too (000448).
UPDATE user_notification_prefs p
   SET category_modes = category_modes || jsonb_build_object('chat', m.mode)
  FROM (VALUES ('off'), ('daily')) AS m(mode)
 WHERE NOT p.category_modes ? 'chat'
   AND (SELECT COUNT(*) FROM jsonb_each_text(p.category_modes) e WHERE e.value = m.mode) >= 13
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(p.category_modes) e WHERE e.value <> m.mode);
