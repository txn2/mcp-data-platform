-- 000325: a project's own history, and who acted on the work it links (#3159).
--
-- project_events holds one row for each change to a project itself. It lasts as
-- long as the project, is read by the project's team, and is written in the
-- transaction of the change it records. It names what changed by reference: the
-- linked item, the other project, the attribute. The name is read when the row
-- is, by whoever may read it then. No row holds an attribute's value.
CREATE TABLE IF NOT EXISTS project_events (
    id            BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    project_id    TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    action        TEXT        NOT NULL,
    actor         TEXT        NOT NULL DEFAULT '',
    by_agent      BOOLEAN     NOT NULL DEFAULT FALSE,
    -- What the change was to: a linked item, another project, an attribute or a
    -- group, a team entry (a person's address or a persona's name).
    subject_kind  TEXT        NOT NULL DEFAULT '',
    subject_id    TEXT        NOT NULL DEFAULT '',
    -- The value before and after, for a name, a status, a role and a parent.
    from_value    TEXT        NOT NULL DEFAULT '',
    to_value      TEXT        NOT NULL DEFAULT '',
    -- An entry only the people who manage the project read.
    managers_only BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_project_events_project ON project_events (project_id, created_at DESC, id DESC);

-- A project that is already there starts its history with its creation. Nothing
-- else of its past is recorded anywhere that lasts.
INSERT INTO project_events (project_id, action, actor, created_at)
SELECT id, 'created', created_by, created_at FROM projects;

-- A linked item named by a name or a path keeps its history when that changes:
-- whatever moves the link moves the events that name it.
CREATE OR REPLACE FUNCTION project_events_follow_link() RETURNS TRIGGER AS $$
BEGIN
    UPDATE project_events SET subject_id = NEW.item_id
     WHERE project_id = NEW.project_id AND subject_kind = NEW.kind AND subject_id = OLD.item_id;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_project_links_events AFTER UPDATE OF item_id ON project_links
    FOR EACH ROW WHEN (OLD.item_id IS DISTINCT FROM NEW.item_id) EXECUTE FUNCTION project_events_follow_link();

-- An application that was unlinked and then renamed is still the one the
-- unlink names.
CREATE OR REPLACE FUNCTION project_events_follow_application() RETURNS TRIGGER AS $$
BEGIN
    UPDATE project_events SET subject_id = NEW.name WHERE subject_kind = 'application' AND subject_id = OLD.name;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_applications_project_events AFTER UPDATE OF name ON applications
    FOR EACH ROW WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION project_events_follow_application();
CREATE INDEX IF NOT EXISTS idx_project_events_subject ON project_events (subject_kind, subject_id);

-- An application release promoted to an environment, or an environment before
-- the last rolled back, kept only the release the environment runs now.
CREATE TABLE IF NOT EXISTS application_moves (
    id             BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    application_id TEXT        NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
    environment    TEXT        NOT NULL,
    action         TEXT        NOT NULL CHECK (action IN ('promote', 'rollback')),
    from_release   INT         NOT NULL DEFAULT 0,
    to_release     INT         NOT NULL,
    actor          TEXT        NOT NULL DEFAULT '',
    by_agent       BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_application_moves_application ON application_moves (application_id, created_at DESC);

-- Whether a tool call made the change for the person it names. A change made
-- before this is recorded as the person's.
ALTER TABLE site_deployments ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE application_releases ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE script_versions ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE portal_asset_versions ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE portal_asset_mark_events ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE portal_knowledge_page_versions ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE resource_versions ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE prompt_versions ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
