-- 000300: projects (#2892). A project is a named piece of work with a team,
-- fields its deployment's administrators define, a parent and related
-- projects, links to every kind of item the work produces, and a home of its
-- own: a Resources folder in the project scope and knowledge pages owned by
-- the project, the first of them its brief.
--
-- A project is seen by its team, the teams of its ancestors and
-- administrators. Linking an item grants nothing on it.
CREATE TABLE IF NOT EXISTS projects (
    id            TEXT        PRIMARY KEY,
    name          TEXT        NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description   TEXT        NOT NULL DEFAULT '',
    status        TEXT        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    parent_id     TEXT        REFERENCES projects (id) ON DELETE RESTRICT,
    brief_page_id TEXT        NOT NULL DEFAULT '',
    created_by    TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE INDEX IF NOT EXISTS idx_projects_parent ON projects (parent_id);

-- A member is a person (email) or a persona, never both.
CREATE TABLE IF NOT EXISTS project_members (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    email      TEXT        NOT NULL DEFAULT '',
    persona    TEXT        NOT NULL DEFAULT '',
    role       TEXT        NOT NULL CHECK (role IN ('lead', 'member', 'viewer')),
    added_by   TEXT        NOT NULL,
    added_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, email, persona),
    CHECK ((email <> '') <> (persona <> ''))
);
CREATE INDEX IF NOT EXISTS idx_project_members_email ON project_members (email) WHERE email <> '';
CREATE INDEX IF NOT EXISTS idx_project_members_persona ON project_members (persona) WHERE persona <> '';

-- The fields a deployment records about each project.
CREATE TABLE IF NOT EXISTS project_fields (
    id         TEXT        PRIMARY KEY,
    label      TEXT        NOT NULL CHECK (length(label) BETWEEN 1 AND 80),
    type       TEXT        NOT NULL CHECK (type IN ('text', 'long_text', 'date', 'link', 'person', 'choice', 'connection')),
    required   BOOLEAN     NOT NULL DEFAULT FALSE,
    visibility TEXT        NOT NULL DEFAULT 'team' CHECK (visibility IN ('team', 'leads')),
    help       TEXT        NOT NULL DEFAULT '',
    options    JSONB       NOT NULL DEFAULT '[]'::jsonb,
    position   INTEGER     NOT NULL DEFAULT 0,
    created_by TEXT        NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS project_field_values (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    field_id   TEXT        NOT NULL REFERENCES project_fields (id) ON DELETE CASCADE,
    value      TEXT        NOT NULL,
    updated_by TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, field_id)
);

-- An item of any kind linked to a project; an item can be linked to several.
CREATE TABLE IF NOT EXISTS project_links (
    project_id TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    kind       TEXT        NOT NULL CHECK (kind IN ('site', 'application', 'automation', 'asset', 'collection',
                                                    'resource_folder', 'knowledge_page', 'prompt', 'connection')),
    item_id    TEXT        NOT NULL,
    linked_by  TEXT        NOT NULL,
    linked_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, kind, item_id)
);
CREATE INDEX IF NOT EXISTS idx_project_links_item ON project_links (kind, item_id);

-- Two related projects, stored once with the lower id first.
CREATE TABLE IF NOT EXISTS project_relations (
    project_a  TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    project_b  TEXT        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    label      TEXT        NOT NULL DEFAULT '',
    created_by TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_a, project_b),
    CHECK (project_a < project_b)
);
CREATE INDEX IF NOT EXISTS idx_project_relations_b ON project_relations (project_b);

-- A project's Resources folder is the library of scope project, keyed by the
-- project's id.
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_scope_check;
ALTER TABLE resources ADD CONSTRAINT resources_scope_check CHECK (scope IN ('global', 'persona', 'user', 'project'));
ALTER TABLE resources DROP CONSTRAINT IF EXISTS resources_scope_id_required;
ALTER TABLE resources ADD CONSTRAINT resources_scope_id_required CHECK (
    (scope = 'global' AND scope_id IS NULL) OR
    (scope IN ('persona', 'user', 'project') AND scope_id IS NOT NULL)
);

-- A knowledge page a project owns is read only by those who see the project.
-- No foreign key: deleting a project deletes its pages, and a page must never
-- outlive its project as a page everyone reads.
ALTER TABLE portal_knowledge_pages ADD COLUMN IF NOT EXISTS project_id TEXT;
ALTER TABLE portal_knowledge_pages ADD COLUMN IF NOT EXISTS parent_page_id TEXT;
CREATE INDEX IF NOT EXISTS idx_portal_knowledge_pages_project ON portal_knowledge_pages (project_id) WHERE project_id IS NOT NULL;
