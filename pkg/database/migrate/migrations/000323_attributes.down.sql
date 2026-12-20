-- The fields of 000300 and 000301 come back from the group Project details:
-- the attributes of a type a field has, with their values. Everything else an
-- attribute holds has no place there and is lost.
CREATE TABLE IF NOT EXISTS project_fields (
    id            TEXT        PRIMARY KEY,
    label         TEXT        NOT NULL CHECK (length(label) BETWEEN 1 AND 80),
    type          TEXT        NOT NULL CHECK (type IN ('text', 'long_text', 'date', 'link', 'person', 'choice', 'connection')),
    required      BOOLEAN     NOT NULL DEFAULT FALSE,
    visibility    TEXT        NOT NULL DEFAULT 'team' CHECK (visibility IN ('team', 'leads')),
    help          TEXT        NOT NULL DEFAULT '',
    options       JSONB       NOT NULL DEFAULT '[]'::jsonb,
    position      INTEGER     NOT NULL DEFAULT 0,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    show_in_lists BOOLEAN     NOT NULL DEFAULT FALSE
);
CREATE TABLE IF NOT EXISTS project_field_values (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    field_id   TEXT        NOT NULL REFERENCES project_fields (id) ON DELETE CASCADE,
    value      TEXT        NOT NULL,
    updated_by TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, field_id)
);
INSERT INTO project_fields (id, label, type, required, visibility, help, options, position, created_by, created_at, updated_at, show_in_lists)
SELECT a.id, left(a.label, 80), a.type, a.required, CASE a.visibility WHEN 'managers' THEN 'leads' ELSE 'team' END, a.help,
       COALESCE((SELECT jsonb_agg(o.label ORDER BY o.position) FROM attribute_options o WHERE o.attribute_id = a.id), '[]'::jsonb),
       a.position, a.created_by, a.created_at, a.updated_at, a.show_in_lists
  FROM attributes a JOIN attribute_groups g ON g.id = a.group_id
 WHERE g.every_project AND a.type IN ('text', 'long_text', 'date', 'link', 'person', 'choice', 'connection');
INSERT INTO project_field_values (project_id, field_id, value, updated_by, updated_at)
SELECT v.item_id, v.attribute_id, COALESCE(o.label, v.text_value), v.set_by, v.set_at
  FROM item_attribute_values v
  JOIN project_fields f ON f.id = v.attribute_id
  JOIN projects p ON p.id = v.item_id
  LEFT JOIN attribute_options o ON o.attribute_id = v.attribute_id AND o.id = v.text_value
 WHERE v.item_kind = 'project' AND v.position = 0;

DROP TRIGGER IF EXISTS trg_projects_attributes ON projects;
DROP TRIGGER IF EXISTS trg_sites_attributes ON sites;
DROP TRIGGER IF EXISTS trg_applications_attributes ON applications;
DROP TRIGGER IF EXISTS trg_applications_attributes_renamed ON applications;
DROP TRIGGER IF EXISTS trg_scripts_attributes ON scripts;
DROP TRIGGER IF EXISTS trg_portal_assets_attributes ON portal_assets;
DROP TRIGGER IF EXISTS trg_portal_assets_attributes_deleted ON portal_assets;
DROP TRIGGER IF EXISTS trg_portal_collections_attributes ON portal_collections;
DROP TRIGGER IF EXISTS trg_portal_collections_attributes_deleted ON portal_collections;
DROP TRIGGER IF EXISTS trg_resources_attributes ON resources;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes ON portal_knowledge_pages;
DROP TRIGGER IF EXISTS trg_portal_knowledge_pages_attributes_deleted ON portal_knowledge_pages;
DROP TRIGGER IF EXISTS trg_prompts_attributes ON prompts;
DROP TRIGGER IF EXISTS trg_connection_instances_attributes ON connection_instances;
DROP TRIGGER IF EXISTS trg_webhook_sources_attributes ON webhook_sources;
DROP FUNCTION IF EXISTS item_attributes_follow();
DROP TABLE IF EXISTS item_attribute_values;
DROP TABLE IF EXISTS item_attribute_groups;
DROP TABLE IF EXISTS attribute_options;
DROP TABLE IF EXISTS attributes;
DROP TABLE IF EXISTS attribute_groups;
