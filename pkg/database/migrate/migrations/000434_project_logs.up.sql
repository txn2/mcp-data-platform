-- 000434: logs, and the entries people record in them (#3712, #3713).
--
-- A log is an attribute group with another use: its attributes are the fields
-- of each entry. is_log marks it, and builtin is set too, so the previous
-- release, which knows nothing of logs, lists the group and refuses to change
-- or delete it. kinds holds log_entry alone, a kind no item of that release has,
-- so the group is on none of its items. The key starts with "log/", which no key
-- made from a name does: a log and a group may have the same name.
ALTER TABLE attribute_groups ADD COLUMN IF NOT EXISTS is_log BOOLEAN NOT NULL DEFAULT FALSE;

-- What a log has beside its fields. on_kinds is what entries are recorded on,
-- others who records for somebody else, and the budget the field that is
-- compared with an attribute of the item.
CREATE TABLE IF NOT EXISTS project_logs (
    group_id         TEXT    PRIMARY KEY REFERENCES attribute_groups (id) ON DELETE CASCADE,
    on_kinds         TEXT[]  NOT NULL CHECK (cardinality(on_kinds) > 0 AND on_kinds <@ ARRAY['project', 'epic', 'work_item']),
    every_project    BOOLEAN NOT NULL DEFAULT TRUE,
    others           TEXT    NOT NULL DEFAULT 'leads' CHECK (others IN ('leads', 'members')),
    budget_field     TEXT    REFERENCES attributes (id) ON DELETE SET NULL,
    budget_attribute TEXT    REFERENCES attributes (id) ON DELETE SET NULL
);

-- A Lead turns a log on for a project the way a group is turned on for its
-- epics (000429): the nearest choice going up from the project counts.
ALTER TABLE project_attribute_groups DROP CONSTRAINT IF EXISTS project_attribute_groups_item_kind_check;
ALTER TABLE project_attribute_groups ADD CONSTRAINT project_attribute_groups_item_kind_check
    CHECK (item_kind IN ('epic', 'work_item', 'log_entry'));

-- One entry. item_id is a project's id, or the page's id of an epic or a work
-- item, whose project is read from project_work: an entry stays with its item
-- wherever that goes. Its values are in item_attribute_values under the kind
-- log_entry. import_key is the caller's own name for the entry.
CREATE TABLE IF NOT EXISTS project_log_entries (
    id          TEXT        PRIMARY KEY,
    log_id      TEXT        NOT NULL REFERENCES attribute_groups (id) ON DELETE RESTRICT,
    item_kind   TEXT        NOT NULL CHECK (item_kind IN ('project', 'epic', 'work_item')),
    item_id     TEXT        NOT NULL,
    person      TEXT        NOT NULL,
    day         DATE        NOT NULL,
    note        TEXT        NOT NULL DEFAULT '',
    import_key  TEXT,
    version     INTEGER     NOT NULL DEFAULT 1,
    recorded_by TEXT        NOT NULL DEFAULT '',
    by_agent    BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_project_log_entries_item ON project_log_entries (item_id, day DESC);
CREATE INDEX IF NOT EXISTS idx_project_log_entries_person ON project_log_entries (person, day DESC);
CREATE INDEX IF NOT EXISTS idx_project_log_entries_log ON project_log_entries (log_id, day DESC);
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_log_entries_key ON project_log_entries (log_id, import_key) WHERE import_key IS NOT NULL;

-- What an entry held before each change, with who made the change. It is read by
-- whoever reads the entry, each field by whoever reads that field.
CREATE TABLE IF NOT EXISTS project_log_entry_versions (
    entry_id   TEXT        NOT NULL REFERENCES project_log_entries (id) ON DELETE CASCADE,
    version    INTEGER     NOT NULL,
    held       JSONB       NOT NULL,
    changed_by TEXT        NOT NULL DEFAULT '',
    by_agent   BOOLEAN     NOT NULL DEFAULT FALSE,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (entry_id, version)
);

-- A value outlives no entry, and an entry no project, epic or work item. One in
-- the trash keeps its entries for its return.
DROP TRIGGER IF EXISTS trg_project_log_entries_attributes ON project_log_entries;
CREATE TRIGGER trg_project_log_entries_attributes AFTER DELETE ON project_log_entries
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('log_entry', 'id');

CREATE OR REPLACE FUNCTION project_log_entries_follow() RETURNS TRIGGER AS $$
BEGIN
    IF TG_TABLE_NAME = 'projects' THEN
        DELETE FROM project_log_entries
         WHERE item_id = OLD.id OR item_id IN (SELECT id FROM portal_knowledge_pages WHERE project_id = OLD.id AND work_kind IS NOT NULL);
    ELSE
        DELETE FROM project_log_entries WHERE item_id = OLD.id;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS trg_projects_log_entries ON projects;
CREATE TRIGGER trg_projects_log_entries AFTER DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION project_log_entries_follow();
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_log_entries ON portal_knowledge_pages;
CREATE TRIGGER trg_portal_knowledge_pages_log_entries AFTER DELETE ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.work_kind IS NOT NULL) EXECUTE FUNCTION project_log_entries_follow();

-- The value before and after a change to an attribute a log is compared with.
-- Every other change leaves both empty: a project's history holds no other
-- value of an attribute.
ALTER TABLE project_events ADD COLUMN IF NOT EXISTS value_before TEXT NOT NULL DEFAULT '';
ALTER TABLE project_events ADD COLUMN IF NOT EXISTS value_after TEXT NOT NULL DEFAULT '';
