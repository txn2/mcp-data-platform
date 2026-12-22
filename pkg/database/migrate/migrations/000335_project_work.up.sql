-- 000335: epics and work items (#3259). An epic belongs to a project and a work
-- item to an epic. Each is a knowledge page the project owns, so its text,
-- versions and team access are the ones project pages already have.
-- portal_knowledge_pages.work_kind marks those pages, which no Knowledge list
-- or knowledge search returns. What an epic or a work item holds besides its
-- text (state, assignee, owner, due date, blocked reason, outcome) is held as
-- attribute values in two built-in groups no administrator can rename, retire,
-- reorder or delete. project_work is the structure: which project and epic a
-- page is in and its number there, as in WEB-42.
--
-- Everything here is added, and v1.194.0 runs against it, but it knows
-- nothing of work_kind or builtin: during a rolling upgrade, or a rollback
-- before the down migration, its Knowledge lists, project page lists and
-- knowledge search show each project's "Ongoing work" page, its embedding
-- reconciler embeds it, and its administrators can rename or delete the two
-- built-in groups (a delete takes the work values with it).

ALTER TABLE projects ADD COLUMN IF NOT EXISTS work_key TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN IF NOT EXISTS work_next INTEGER NOT NULL DEFAULT 1;
ALTER TABLE portal_knowledge_pages ADD COLUMN IF NOT EXISTS work_kind TEXT;
ALTER TABLE attribute_groups ADD COLUMN IF NOT EXISTS builtin BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS project_work (
    page_id        TEXT        PRIMARY KEY,
    project_id     TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind           TEXT        NOT NULL CHECK (kind IN ('epic', 'work_item')),
    number         INTEGER     NOT NULL,
    -- The epic a work item is in, by its page id; NULL for an epic.
    epic_id        TEXT,
    -- An epic with no due date that is never closed: active or archived.
    perpetual      BOOLEAN     NOT NULL DEFAULT FALSE,
    -- The sub-project an epic led to.
    sub_project_id TEXT,
    -- Where a work item stands in its board column, lowest first.
    rank           DOUBLE PRECISION NOT NULL DEFAULT 0,
    -- Raised by every change, so a change made against an older one is
    -- refused, and the last change: who made it, what and to what.
    version        INTEGER     NOT NULL DEFAULT 1,
    changed_by     TEXT        NOT NULL DEFAULT '',
    changed_action TEXT        NOT NULL DEFAULT '',
    changed_to     TEXT        NOT NULL DEFAULT '',
    created_by     TEXT        NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, number)
);
CREATE INDEX IF NOT EXISTS idx_project_work_epic ON project_work (epic_id) WHERE epic_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_project_work_project ON project_work (project_id, kind);
CREATE INDEX IF NOT EXISTS idx_item_attribute_values_item ON item_attribute_values (item_kind, item_id);
CREATE INDEX IF NOT EXISTS idx_item_attribute_values_text ON item_attribute_values (attribute_id, text_value);

-- The built-in groups. Their ids, keys and options are fixed: the code names
-- them. A group an administrator made with one of their keys keeps its id,
-- attributes and values under the key with its id added.
UPDATE attribute_groups SET key = key || '-' || id
 WHERE key IN ('project-work-item', 'project-epic')
   AND id NOT IN ('agr_project_work_item', 'agr_project_epic');
INSERT INTO attribute_groups (id, key, label, description, kinds, position, builtin, created_by)
VALUES ('agr_project_work_item', 'project-work-item', 'Work item', 'What a work item holds: its state, assignee and due date', '{knowledge_page}', 1000, TRUE, 'system'),
       ('agr_project_epic', 'project-epic', 'Epic', 'What an epic holds: its status, owner and due date', '{knowledge_page}', 1001, TRUE, 'system')
ON CONFLICT (id) DO NOTHING;

INSERT INTO attributes (id, group_id, key, label, type, position, show_in_lists, created_by) VALUES
    ('atr_work_state', 'agr_project_work_item', 'state', 'State', 'choice', 0, TRUE, 'system'),
    ('atr_work_assignee', 'agr_project_work_item', 'assignee', 'Assignee', 'person', 1, TRUE, 'system'),
    ('atr_work_due', 'agr_project_work_item', 'due', 'Due date', 'date', 2, TRUE, 'system'),
    ('atr_work_blocked_reason', 'agr_project_work_item', 'blocked-reason', 'Blocked because', 'text', 3, FALSE, 'system'),
    ('atr_work_blocked_by', 'agr_project_work_item', 'blocked-by', 'Blocked by', 'text', 4, FALSE, 'system'),
    ('atr_work_outcome', 'agr_project_work_item', 'outcome', 'Outcome', 'choice', 5, FALSE, 'system'),
    ('atr_epic_status', 'agr_project_epic', 'status', 'Status', 'choice', 0, TRUE, 'system'),
    ('atr_epic_owner', 'agr_project_epic', 'owner', 'Owner', 'person', 1, TRUE, 'system'),
    ('atr_epic_due', 'agr_project_epic', 'due', 'Due date', 'date', 2, TRUE, 'system')
ON CONFLICT (id) DO NOTHING;

INSERT INTO attribute_options (id, attribute_id, key, label, position) VALUES
    ('ato_work_backlog', 'atr_work_state', 'backlog', 'Backlog', 0),
    ('ato_work_todo', 'atr_work_state', 'todo', 'Todo', 1),
    ('ato_work_doing', 'atr_work_state', 'doing', 'Doing', 2),
    ('ato_work_blocked', 'atr_work_state', 'blocked', 'Blocked', 3),
    ('ato_work_closed', 'atr_work_state', 'closed', 'Closed', 4),
    ('ato_work_done', 'atr_work_outcome', 'done', 'Done', 0),
    ('ato_work_dropped', 'atr_work_outcome', 'dropped', 'Dropped', 1),
    ('ato_epic_open', 'atr_epic_status', 'open', 'Open', 0),
    ('ato_epic_closed', 'atr_epic_status', 'closed', 'Closed', 1),
    ('ato_epic_active', 'atr_epic_status', 'active', 'Active', 2),
    ('ato_epic_archived', 'atr_epic_status', 'archived', 'Archived', 3)
ON CONFLICT (id) DO NOTHING;

-- project_work_key is the key suggested from a project's name: the first
-- letters of its first words, or the first three letters of a one-word name,
-- upper case. Two projects may have the same key.
CREATE OR REPLACE FUNCTION project_work_key(name TEXT) RETURNS TEXT AS $$
DECLARE
    words TEXT[];
    k     TEXT := '';
BEGIN
    words := regexp_split_to_array(trim(regexp_replace(upper(name), '[^A-Z0-9]+', ' ', 'g')), ' ');
    IF array_length(words, 1) IS NULL OR words[1] = '' THEN
        RETURN 'WORK';
    END IF;
    IF array_length(words, 1) = 1 THEN
        RETURN left(words[1], 3);
    END IF;
    FOR i IN 1 .. LEAST(array_length(words, 1), 4) LOOP
        k := k || left(words[i], 1);
    END LOOP;
    RETURN k;
END;
$$ LANGUAGE plpgsql IMMUTABLE;

-- project_work_ongoing gives a project its perpetual epic "Ongoing work": a page
-- the project owns, its first version, its place in project_work, and its
-- status active. It does nothing for a project that has an epic.
CREATE OR REPLACE FUNCTION project_work_ongoing(pid TEXT, actor TEXT) RETURNS VOID AS $$
DECLARE
    page TEXT := 'kp_' || gen_random_uuid()::text;
    n    INTEGER;
BEGIN
    IF EXISTS (SELECT 1 FROM project_work WHERE project_id = pid AND kind = 'epic') THEN
        RETURN;
    END IF;
    UPDATE projects SET work_next = work_next + 1 WHERE id = pid RETURNING work_next - 1 INTO n;
    IF n IS NULL THEN
        RETURN;
    END IF;
    INSERT INTO portal_knowledge_pages (id, title, summary, body, created_by, created_email, updated_by, current_version, project_id, work_kind)
    VALUES (page, 'Ongoing work', '', 'Work that belongs to no dated epic.', actor, actor, actor, 1, pid, 'epic');
    INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary)
    VALUES ('kpv_' || gen_random_uuid()::text, page, 1, 'Ongoing work', '', 'Work that belongs to no dated epic.', '[]'::jsonb, actor, 'Created with the project');
    INSERT INTO project_work (page_id, project_id, kind, number, perpetual, created_by) VALUES (page, pid, 'epic', n, TRUE, actor);
    INSERT INTO item_attribute_groups (item_kind, item_id, group_id, added_by) VALUES ('knowledge_page', page, 'agr_project_epic', actor)
    ON CONFLICT DO NOTHING;
    INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, match_text, set_by)
    VALUES ('atv_' || md5(page || ':status'), 'knowledge_page', page, 'atr_epic_status', 'ato_epic_active', 'ato_epic_active', actor);
END;
$$ LANGUAGE plpgsql;

-- A new project gets its key and its "Ongoing work" in the statement that makes
-- it, whichever path makes it.
CREATE OR REPLACE FUNCTION project_work_new_project() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'INSERT' AND NEW.work_key = '' THEN
        NEW.work_key := project_work_key(NEW.name);
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE OR REPLACE FUNCTION project_work_new_project_epic() RETURNS TRIGGER AS $$
BEGIN
    PERFORM project_work_ongoing(NEW.id, NEW.created_by);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_projects_work_key ON projects;
CREATE TRIGGER trg_projects_work_key BEFORE INSERT ON projects
    FOR EACH ROW EXECUTE FUNCTION project_work_new_project();
DROP TRIGGER IF EXISTS trg_projects_work_ongoing ON projects;
CREATE TRIGGER trg_projects_work_ongoing AFTER INSERT ON projects
    FOR EACH ROW EXECUTE FUNCTION project_work_new_project_epic();

-- A page that stops being live takes its place in project_work with it.
CREATE OR REPLACE FUNCTION project_work_page_gone() RETURNS TRIGGER AS $$
BEGIN
    DELETE FROM project_work WHERE page_id = OLD.id;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_work ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_work AFTER UPDATE OF deleted_at ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL AND OLD.work_kind IS NOT NULL)
    EXECUTE FUNCTION project_work_page_gone();

-- Every project already there gets its key and its "Ongoing work".
UPDATE projects SET work_key = project_work_key(name) WHERE work_key = '';
SELECT project_work_ongoing(id, created_by) FROM projects;
