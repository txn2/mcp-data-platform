-- 000323: attribute groups (#3156, #3157). An administrator defines a group of
-- typed attributes (Client project: a billing code, a contact, a start date),
-- and the items it fits carry it. Values are kept by the item's kind and id.
-- The project fields of 000300 become the attributes of one group, Project
-- details, on every project, with every value they hold.
CREATE TABLE IF NOT EXISTS attribute_groups (
    id            TEXT        PRIMARY KEY,
    key           TEXT        NOT NULL UNIQUE,
    label         TEXT        NOT NULL,
    description   TEXT        NOT NULL DEFAULT '',
    visibility    TEXT        NOT NULL DEFAULT 'readers' CHECK (visibility IN ('readers', 'managers')),
    kinds         TEXT[]      NOT NULL,
    every_project BOOLEAN     NOT NULL DEFAULT FALSE,
    position      INTEGER     NOT NULL DEFAULT 0,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS attributes (
    id            TEXT        PRIMARY KEY,
    group_id      TEXT        NOT NULL REFERENCES attribute_groups (id) ON DELETE CASCADE,
    key           TEXT        NOT NULL,
    label         TEXT        NOT NULL,
    help          TEXT        NOT NULL DEFAULT '',
    type          TEXT        NOT NULL CHECK (type IN ('text', 'long_text', 'whole_number', 'number', 'money', 'yes_no', 'date',
                                                       'choice', 'email', 'phone', 'link', 'person', 'connection')),
    visibility    TEXT        NOT NULL DEFAULT 'readers' CHECK (visibility IN ('readers', 'managers')),
    multiple      BOOLEAN     NOT NULL DEFAULT FALSE,
    required      BOOLEAN     NOT NULL DEFAULT FALSE,
    unit          TEXT        NOT NULL DEFAULT '',
    currency      TEXT        NOT NULL DEFAULT '',
    show_in_lists BOOLEAN     NOT NULL DEFAULT FALSE,
    position      INTEGER     NOT NULL DEFAULT 0,
    retired       BOOLEAN     NOT NULL DEFAULT FALSE,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (group_id, key)
);

CREATE TABLE IF NOT EXISTS attribute_options (
    id           TEXT    PRIMARY KEY,
    attribute_id TEXT    NOT NULL REFERENCES attributes (id) ON DELETE CASCADE,
    key          TEXT    NOT NULL,
    label        TEXT    NOT NULL,
    aliases      TEXT[]  NOT NULL DEFAULT '{}',
    position     INTEGER NOT NULL DEFAULT 0,
    retired      BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (attribute_id, key)
);

-- The groups added to an item. A group on every project has no rows.
CREATE TABLE IF NOT EXISTS item_attribute_groups (
    item_kind TEXT        NOT NULL,
    item_id   TEXT        NOT NULL,
    group_id  TEXT        NOT NULL REFERENCES attribute_groups (id) ON DELETE CASCADE,
    added_by  TEXT        NOT NULL DEFAULT '',
    added_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (item_kind, item_id, group_id)
);
CREATE INDEX IF NOT EXISTS idx_item_attribute_groups_group ON item_attribute_groups (group_id);

-- One value. text_value is its canonical form and match_text what an equal
-- value has; number_value holds a number, or an amount in the currency's minor
-- units. search_text is what a text search reads: empty for a managers-only
-- attribute, so no index holds a value a reader of the item may not see.
CREATE TABLE IF NOT EXISTS item_attribute_values (
    id           TEXT        PRIMARY KEY,
    item_kind    TEXT        NOT NULL,
    item_id      TEXT        NOT NULL,
    attribute_id TEXT        NOT NULL REFERENCES attributes (id) ON DELETE CASCADE,
    position     INTEGER     NOT NULL DEFAULT 0,
    text_value   TEXT        NOT NULL DEFAULT '',
    match_text   TEXT        NOT NULL DEFAULT '',
    number_value NUMERIC,
    currency     TEXT        NOT NULL DEFAULT '',
    display      TEXT        NOT NULL DEFAULT '',
    label        TEXT        NOT NULL DEFAULT '',
    search_text  TEXT        NOT NULL DEFAULT '',
    search_tsv   TSVECTOR    GENERATED ALWAYS AS (to_tsvector('simple', search_text)) STORED,
    set_by       TEXT        NOT NULL DEFAULT '',
    set_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (item_kind, item_id, attribute_id, position)
);
CREATE INDEX IF NOT EXISTS idx_item_attribute_values_match ON item_attribute_values (attribute_id, match_text);
CREATE INDEX IF NOT EXISTS idx_item_attribute_values_search ON item_attribute_values USING GIN (search_tsv);

-- A value outlives no item: whatever path deletes one, its groups and values
-- go with it, and a renamed application keeps them and stays linked to its
-- projects, which name it by its name. The arguments are the
-- item's kind and the columns its id is made of, joined by a slash.
CREATE OR REPLACE FUNCTION item_attributes_follow() RETURNS TRIGGER AS $$
DECLARE
    was   TEXT;
    part  TEXT;
    is_at TEXT;
BEGIN
    FOR i IN 1 .. TG_NARGS - 1 LOOP
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[i]) INTO part USING OLD;
        was := concat_ws('/', was, part);
        IF TG_OP = 'UPDATE' THEN
            EXECUTE format('SELECT ($1).%I::text', TG_ARGV[i]) INTO part USING NEW;
            is_at := concat_ws('/', is_at, part);
        END IF;
    END LOOP;
    IF is_at IS DISTINCT FROM was AND is_at IS NOT NULL THEN
        UPDATE item_attribute_groups SET item_id = is_at WHERE item_kind = TG_ARGV[0] AND item_id = was;
        UPDATE item_attribute_values SET item_id = is_at WHERE item_kind = TG_ARGV[0] AND item_id = was;
        UPDATE project_links l SET item_id = is_at WHERE l.kind = TG_ARGV[0] AND l.item_id = was
           AND NOT EXISTS (SELECT 1 FROM project_links o WHERE o.project_id = l.project_id AND o.kind = l.kind AND o.item_id = is_at);
        RETURN NULL;
    END IF;
    DELETE FROM item_attribute_groups WHERE item_kind = TG_ARGV[0] AND item_id = was;
    DELETE FROM item_attribute_values WHERE item_kind = TG_ARGV[0] AND item_id = was;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_projects_attributes AFTER DELETE ON projects
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('project', 'id');
CREATE TRIGGER trg_sites_attributes AFTER DELETE ON sites
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('site', 'name');
CREATE TRIGGER trg_applications_attributes AFTER DELETE ON applications
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('application', 'name');
CREATE TRIGGER trg_applications_attributes_renamed AFTER UPDATE OF name ON applications
    FOR EACH ROW WHEN (OLD.name IS DISTINCT FROM NEW.name) EXECUTE FUNCTION item_attributes_follow('application', 'name');
CREATE TRIGGER trg_scripts_attributes AFTER DELETE ON scripts
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('automation', 'id');
CREATE TRIGGER trg_portal_assets_attributes AFTER DELETE ON portal_assets
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('asset', 'id');
CREATE TRIGGER trg_portal_assets_attributes_deleted AFTER UPDATE OF deleted_at ON portal_assets
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('asset', 'id');
CREATE TRIGGER trg_portal_collections_attributes AFTER DELETE ON portal_collections
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('collection', 'id');
CREATE TRIGGER trg_portal_collections_attributes_deleted AFTER UPDATE OF deleted_at ON portal_collections
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('collection', 'id');
CREATE TRIGGER trg_resources_attributes AFTER DELETE ON resources
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('resource', 'id');
CREATE TRIGGER trg_portal_knowledge_pages_attributes AFTER DELETE ON portal_knowledge_pages
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('knowledge_page', 'id');
CREATE TRIGGER trg_portal_knowledge_pages_attributes_deleted AFTER UPDATE OF deleted_at ON portal_knowledge_pages
    FOR EACH ROW WHEN (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) EXECUTE FUNCTION item_attributes_follow('knowledge_page', 'id');
CREATE TRIGGER trg_prompts_attributes AFTER DELETE ON prompts
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('prompt', 'id');
CREATE TRIGGER trg_connection_instances_attributes AFTER DELETE ON connection_instances
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('connection', 'kind', 'name');
CREATE TRIGGER trg_webhook_sources_attributes AFTER DELETE ON webhook_sources
    FOR EACH ROW EXECUTE FUNCTION item_attributes_follow('webhook_source', 'name');

-- The fields of 000300. A field keeps its id, so nothing that names one is
-- lost; its key is made from its label, and a choice's options get rows.
DO $$
DECLARE
    field  RECORD;
    opt    RECORD;
    base   TEXT;
    k      TEXT;
    n      INTEGER;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM project_fields) THEN
        RETURN;
    END IF;
    INSERT INTO attribute_groups (id, key, label, description, kinds, every_project, created_by)
    VALUES ('agr_project_details', 'project-details', 'Project details', 'Every project''s own details', '{project}', TRUE, 'system');
    FOR field IN SELECT f.*, ROW_NUMBER() OVER (ORDER BY f.position, lower(f.label), f.id) - 1 AS place FROM project_fields f
                 ORDER BY f.position, lower(f.label), f.id LOOP
        base := COALESCE(NULLIF(trim(BOTH '-' FROM regexp_replace(lower(field.label), '[^a-z0-9]+', '-', 'g')), ''), 'item');
        k := base;
        n := 2;
        WHILE EXISTS (SELECT 1 FROM attributes a WHERE a.group_id = 'agr_project_details' AND a.key = k) LOOP
            k := base || '-' || n;
            n := n + 1;
        END LOOP;
        INSERT INTO attributes (id, group_id, key, label, help, type, visibility, required, show_in_lists, position, created_by, created_at, updated_at)
        VALUES (field.id, 'agr_project_details', k, field.label, field.help, field.type,
                CASE field.visibility WHEN 'leads' THEN 'managers' ELSE 'readers' END,
                field.required, field.show_in_lists, field.place, field.created_by, field.created_at, field.updated_at);
        IF field.type = 'choice' THEN
            -- What a project holds and the field no longer lists is kept as a
            -- retired option.
            FOR opt IN
                SELECT o.label, o.place, FALSE AS retired FROM (
                    SELECT value AS label, MIN(ordinality) AS place FROM jsonb_array_elements_text(field.options) WITH ORDINALITY GROUP BY value) o
                UNION ALL
                SELECT v.value, 1000000, TRUE FROM (SELECT DISTINCT value FROM project_field_values WHERE field_id = field.id) v
                 WHERE NOT (field.options ? v.value)
                ORDER BY 2, 1 LOOP
                base := COALESCE(NULLIF(trim(BOTH '-' FROM regexp_replace(lower(opt.label), '[^a-z0-9]+', '-', 'g')), ''), 'item');
                k := base;
                n := 2;
                WHILE EXISTS (SELECT 1 FROM attribute_options o WHERE o.attribute_id = field.id AND o.key = k) LOOP
                    k := base || '-' || n;
                    n := n + 1;
                END LOOP;
                INSERT INTO attribute_options (id, attribute_id, key, label, position, retired)
                VALUES ('ato_' || md5(field.id || ':' || opt.label), field.id, k, opt.label,
                        (SELECT COUNT(*) FROM attribute_options o WHERE o.attribute_id = field.id), opt.retired);
            END LOOP;
        END IF;
    END LOOP;
    INSERT INTO item_attribute_values (id, item_kind, item_id, attribute_id, text_value, match_text, search_text, set_by, set_at)
    SELECT 'atv_' || md5(v.project_id || ':' || v.field_id), 'project', v.project_id, v.field_id,
           CASE f.type WHEN 'choice' THEN 'ato_' || md5(v.field_id || ':' || v.value) WHEN 'person' THEN lower(v.value) ELSE v.value END,
           CASE f.type WHEN 'choice' THEN 'ato_' || md5(v.field_id || ':' || v.value) WHEN 'long_text' THEN '' ELSE lower(v.value) END,
           CASE WHEN f.visibility = 'leads' OR f.type IN ('choice', 'date') THEN '' ELSE v.value END,
           v.updated_by, v.updated_at
      FROM project_field_values v JOIN project_fields f ON f.id = v.field_id
     WHERE v.value <> '';
END;
$$;

DROP TABLE project_field_values;
DROP TABLE project_fields;
