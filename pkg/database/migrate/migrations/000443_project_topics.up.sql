-- 000443: the topics of a project's Discussions (#3597)
--
-- A topic is a thread about a project, with a title. The release before this
-- one runs on this schema during an upgrade: it writes threads, uploads and
-- files without the new columns, and every one of those rows still passes.
ALTER TABLE portal_threads
    ADD COLUMN IF NOT EXISTS project_id TEXT REFERENCES projects(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS tags TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS pinned BOOLEAN NOT NULL DEFAULT FALSE,
    -- The reply that answers it. One that was deleted is no answer until it is
    -- back, so this keeps its id and is read together with the message.
    ADD COLUMN IF NOT EXISTS answer_event_id TEXT;

ALTER TABLE portal_threads DROP CONSTRAINT IF EXISTS chk_threads_target;
ALTER TABLE portal_threads ADD CONSTRAINT chk_threads_target CHECK (
    (target_type = 'standalone'     AND num_nonnulls(asset_id, collection_id, prompt_id::text, knowledge_page_id, project_id) = 0) OR
    (target_type = 'asset'          AND asset_id IS NOT NULL          AND num_nonnulls(collection_id, prompt_id::text, knowledge_page_id, project_id) = 0) OR
    (target_type = 'collection'     AND collection_id IS NOT NULL     AND num_nonnulls(asset_id, prompt_id::text, knowledge_page_id, project_id) = 0) OR
    (target_type = 'prompt'         AND prompt_id IS NOT NULL         AND num_nonnulls(asset_id, collection_id, knowledge_page_id, project_id) = 0) OR
    (target_type = 'knowledge_page' AND knowledge_page_id IS NOT NULL AND num_nonnulls(asset_id, collection_id, prompt_id::text, project_id) = 0) OR
    (target_type = 'project'        AND project_id IS NOT NULL AND title <> '' AND num_nonnulls(asset_id, collection_id, prompt_id::text, knowledge_page_id) = 0)
);

CREATE INDEX IF NOT EXISTS idx_portal_threads_project_id ON portal_threads(project_id)
    WHERE project_id IS NOT NULL;

-- The work items made from a topic, each from one of its messages.
CREATE TABLE IF NOT EXISTS portal_thread_work (
    thread_id TEXT        NOT NULL REFERENCES portal_threads(id) ON DELETE CASCADE,
    page_id   TEXT        NOT NULL REFERENCES portal_knowledge_pages(id) ON DELETE CASCADE,
    event_id  TEXT        REFERENCES portal_thread_events(id) ON DELETE SET NULL,
    made_by   TEXT        NOT NULL DEFAULT '',
    made_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (thread_id, page_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_thread_work_page ON portal_thread_work(page_id);
CREATE INDEX IF NOT EXISTS idx_portal_thread_work_event ON portal_thread_work(event_id);

-- Which new topics of a project a person is told of, where they chose: every
-- one, or none but those they take part in. A Lead who chose nothing is told of
-- every one, and nobody else is.
CREATE TABLE IF NOT EXISTS project_topic_news (
    project_id TEXT        NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    email      TEXT        NOT NULL,
    news       TEXT        NOT NULL CHECK (news IN ('all', 'mine')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, email)
);

-- The files of topics are kept as those of a page's discussion (000433): each
-- row names the page or the project it was attached in.
ALTER TABLE portal_thread_uploads
    ALTER COLUMN page_id DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS project_id TEXT REFERENCES projects(id) ON DELETE CASCADE;
ALTER TABLE portal_thread_uploads DROP CONSTRAINT IF EXISTS chk_thread_uploads_place;
ALTER TABLE portal_thread_uploads ADD CONSTRAINT chk_thread_uploads_place CHECK (num_nonnulls(page_id, project_id) = 1);
CREATE INDEX IF NOT EXISTS idx_portal_thread_uploads_project ON portal_thread_uploads(project_id) WHERE project_id IS NOT NULL;

ALTER TABLE portal_thread_files
    ALTER COLUMN page_id DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS project_id TEXT REFERENCES projects(id) ON DELETE CASCADE;
ALTER TABLE portal_thread_files DROP CONSTRAINT IF EXISTS chk_thread_files_place;
ALTER TABLE portal_thread_files ADD CONSTRAINT chk_thread_files_place CHECK (num_nonnulls(page_id, project_id) = 1);
CREATE INDEX IF NOT EXISTS idx_portal_thread_files_project ON portal_thread_files(project_id) WHERE project_id IS NOT NULL;
