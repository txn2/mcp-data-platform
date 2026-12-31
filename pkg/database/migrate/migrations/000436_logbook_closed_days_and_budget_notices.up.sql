-- 000436: days of a log that are closed on a project (#3737), and notices when
-- what is recorded reaches a percentage of a budget (#3738).
--
-- A row closes one log on one project and on every project below it, up to and
-- with a day. What is closed for an item is worked out on read, from its project
-- and the ones above: the latest day counts.
CREATE TABLE IF NOT EXISTS project_log_closed (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    log_id     TEXT        NOT NULL REFERENCES attribute_groups (id) ON DELETE CASCADE,
    up_to      DATE        NOT NULL,
    closed_by  TEXT        NOT NULL,
    closed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, log_id)
);
CREATE INDEX IF NOT EXISTS idx_project_log_closed_log ON project_log_closed (log_id);

-- A project that leaves one whose days are closed takes the closed days along, as
-- its own, where its new place does not close them as well: what was closed in it
-- stays closed. Its own Lead opens them there.
CREATE OR REPLACE FUNCTION project_log_closed_stays() RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO project_log_closed (project_id, log_id, up_to, closed_by, closed_at)
    WITH RECURSIVE up(id, parent_id, was, depth) AS (
        SELECT p.id, p.parent_id, p.id = OLD.parent_id, 0 FROM projects p WHERE p.id IN (OLD.parent_id, NEW.parent_id)
        UNION ALL
        SELECT p.id, p.parent_id, up.was, up.depth + 1 FROM projects p JOIN up ON p.id = up.parent_id WHERE up.depth < 16
    ), left_behind AS (
        SELECT DISTINCT ON (c.log_id) c.* FROM up JOIN project_log_closed c ON c.project_id = up.id WHERE up.was
         ORDER BY c.log_id, c.up_to DESC, up.depth
    )
    SELECT NEW.id, l.log_id, l.up_to, l.closed_by, l.closed_at FROM left_behind l
     WHERE NOT EXISTS (SELECT 1 FROM up JOIN project_log_closed c ON c.project_id = up.id
                        WHERE NOT up.was AND c.log_id = l.log_id AND c.up_to >= l.up_to)
    ON CONFLICT (project_id, log_id) DO UPDATE SET up_to = EXCLUDED.up_to, closed_by = EXCLUDED.closed_by, closed_at = EXCLUDED.closed_at
     WHERE project_log_closed.up_to < EXCLUDED.up_to;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_projects_log_closed ON projects;
CREATE TRIGGER trg_projects_log_closed AFTER UPDATE OF parent_id ON projects
    FOR EACH ROW WHEN (OLD.parent_id IS NOT NULL AND OLD.parent_id IS DISTINCT FROM NEW.parent_id)
    EXECUTE FUNCTION project_log_closed_stays();

-- The percentages of a budget at which people are told. The budgets there are
-- begin with the same as a new one.
ALTER TABLE project_logs ADD COLUMN IF NOT EXISTS tell INTEGER[] NOT NULL DEFAULT '{80,100}';

-- The projects, epics and work items whose use of a budget may have changed, each
-- written in the transaction of the change: a platform that stops before it looked
-- at one finds it when it starts again.
CREATE TABLE IF NOT EXISTS project_budget_changes (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    log_id     TEXT        NOT NULL,
    item_kind  TEXT        NOT NULL,
    item_id    TEXT        NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- What those changes touch, the items and everything above them, each once,
-- until its changes have ended and its budget is looked at. An import of many
-- entries is looked at once, when it is done.
CREATE TABLE IF NOT EXISTS project_budget_due (
    log_id    TEXT        NOT NULL,
    item_id   TEXT        NOT NULL,
    item_kind TEXT        NOT NULL,
    first_at  TIMESTAMPTZ NOT NULL,
    last_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (log_id, item_id)
);

-- The highest percentage each person was told of, by item and log, with the
-- budget it was of: another budget is told from the start. A row goes down, or
-- away, when less is recorded.
CREATE TABLE IF NOT EXISTS project_budget_told (
    log_id       TEXT        NOT NULL REFERENCES project_logs (group_id) ON DELETE CASCADE,
    item_id      TEXT        NOT NULL,
    person       TEXT        NOT NULL,
    percent      INTEGER     NOT NULL,
    attribute_id TEXT        NOT NULL,
    budget       NUMERIC     NOT NULL,
    currency     TEXT        NOT NULL DEFAULT '',
    told_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (log_id, item_id, person)
);

-- An entry that is recorded, changed, deleted or put back changes the total of
-- what it is on, and of what it was on.
CREATE OR REPLACE FUNCTION project_budget_entry_changed() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP <> 'INSERT' THEN
        INSERT INTO project_budget_changes (log_id, item_kind, item_id)
        SELECT OLD.log_id, OLD.item_kind, OLD.item_id FROM project_logs WHERE group_id = OLD.log_id AND budget_attribute IS NOT NULL;
    END IF;
    IF TG_OP = 'INSERT' OR (TG_OP = 'UPDATE' AND NEW.item_id <> OLD.item_id) THEN
        INSERT INTO project_budget_changes (log_id, item_kind, item_id)
        SELECT NEW.log_id, NEW.item_kind, NEW.item_id FROM project_logs WHERE group_id = NEW.log_id AND budget_attribute IS NOT NULL;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_project_log_entries_budget ON project_log_entries;
CREATE TRIGGER trg_project_log_entries_budget AFTER INSERT OR UPDATE OR DELETE ON project_log_entries
    FOR EACH ROW EXECUTE FUNCTION project_budget_entry_changed();

-- A budget is the value of an attribute.
CREATE OR REPLACE FUNCTION project_budget_value_changed() RETURNS TRIGGER AS $$
DECLARE
    v item_attribute_values%ROWTYPE;
BEGIN
    IF TG_OP = 'DELETE' THEN v := OLD; ELSE v := NEW; END IF;
    INSERT INTO project_budget_changes (log_id, item_kind, item_id)
    SELECT l.group_id, v.item_kind, v.item_id FROM project_logs l WHERE l.budget_attribute = v.attribute_id;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_item_attribute_values_budget_set ON item_attribute_values;
CREATE TRIGGER trg_item_attribute_values_budget_set AFTER INSERT OR UPDATE ON item_attribute_values
    FOR EACH ROW WHEN (NEW.item_kind IN ('project', 'epic', 'work_item')) EXECUTE FUNCTION project_budget_value_changed();
DROP TRIGGER IF EXISTS trg_item_attribute_values_budget_gone ON item_attribute_values;
CREATE TRIGGER trg_item_attribute_values_budget_gone AFTER DELETE ON item_attribute_values
    FOR EACH ROW WHEN (OLD.item_kind IN ('project', 'epic', 'work_item')) EXECUTE FUNCTION project_budget_value_changed();

-- Work that goes to another epic, or to the trash, takes its entries out of the
-- totals of where it was, and a project that is moved or deleted likewise.
CREATE OR REPLACE FUNCTION project_budget_work_moved() RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO project_budget_changes (log_id, item_kind, item_id)
    SELECT l.group_id, c.kind, c.id FROM project_logs l
     CROSS JOIN (SELECT 'epic', OLD.epic_id UNION SELECT 'project', OLD.project_id
           UNION SELECT 'epic', NEW.epic_id WHERE TG_OP = 'UPDATE' UNION SELECT 'project', NEW.project_id WHERE TG_OP = 'UPDATE'
           UNION SELECT OLD.kind, OLD.page_id WHERE TG_OP = 'DELETE') AS c(kind, id)
     WHERE l.budget_attribute IS NOT NULL AND c.id IS NOT NULL;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_project_work_budget_moved ON project_work;
CREATE TRIGGER trg_project_work_budget_moved AFTER UPDATE OF epic_id, project_id ON project_work
    FOR EACH ROW WHEN (OLD.epic_id IS DISTINCT FROM NEW.epic_id OR OLD.project_id <> NEW.project_id)
    EXECUTE FUNCTION project_budget_work_moved();
DROP TRIGGER IF EXISTS trg_project_work_budget_gone ON project_work;
CREATE TRIGGER trg_project_work_budget_gone AFTER DELETE ON project_work
    FOR EACH ROW EXECUTE FUNCTION project_budget_work_moved();

CREATE OR REPLACE FUNCTION project_budget_project_moved() RETURNS TRIGGER AS $$
BEGIN
    INSERT INTO project_budget_changes (log_id, item_kind, item_id)
    SELECT l.group_id, 'project', c.id FROM project_logs l
     CROSS JOIN (SELECT OLD.parent_id UNION SELECT NEW.parent_id WHERE TG_OP = 'UPDATE' UNION SELECT OLD.id WHERE TG_OP = 'DELETE') AS c(id)
     WHERE l.budget_attribute IS NOT NULL AND c.id IS NOT NULL;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_projects_budget_moved ON projects;
CREATE TRIGGER trg_projects_budget_moved AFTER UPDATE OF parent_id ON projects
    FOR EACH ROW WHEN (OLD.parent_id IS DISTINCT FROM NEW.parent_id) EXECUTE FUNCTION project_budget_project_moved();
DROP TRIGGER IF EXISTS trg_projects_budget_gone ON projects;
CREATE TRIGGER trg_projects_budget_gone AFTER DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION project_budget_project_moved();

-- A person who turned every kind of email off, or takes every kind in the daily
-- digest, chose that for kinds added later too. Everyone else is emailed a
-- notice about a budget at once, as every category starts (000309).
UPDATE user_notification_prefs p
   SET category_modes = category_modes || jsonb_build_object('budget', m.mode)
  FROM (VALUES ('off'), ('daily')) AS m(mode)
 WHERE NOT p.category_modes ? 'budget'
   AND (SELECT COUNT(*) FROM jsonb_each_text(p.category_modes) e WHERE e.value = m.mode) >= 11
   AND NOT EXISTS (SELECT 1 FROM jsonb_each_text(p.category_modes) e WHERE e.value <> m.mode);
