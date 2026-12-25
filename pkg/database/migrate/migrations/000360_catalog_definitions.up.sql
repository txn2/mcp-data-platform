-- #3344 to #3348: a term, group, tag, domain or data product can be renamed,
-- moved, put together with another and undone, and a data product has tables.

-- What a renamed or merged definition was called. Links and references that
-- were written before still find it.
CREATE TABLE IF NOT EXISTS catalog_former_keys (
    kind       TEXT        NOT NULL,
    key        TEXT        NOT NULL,
    reference  TEXT        NOT NULL,
    entity_id  UUID        NOT NULL REFERENCES catalog_entities (id) ON DELETE CASCADE,
    since      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (kind, key)
);
CREATE INDEX IF NOT EXISTS idx_catalog_former_keys_entity ON catalog_former_keys (entity_id);

-- The tables of a data product. This is not an aspect, because the release
-- before this one refuses to read a table with an aspect it does not know.
CREATE TABLE IF NOT EXISTS catalog_product_members (
    product_id UUID        NOT NULL REFERENCES catalog_entities (id) ON DELETE CASCADE,
    entity_id  UUID        NOT NULL REFERENCES catalog_entities (id) ON DELETE CASCADE,
    added_by   TEXT        NOT NULL DEFAULT '',
    added_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (product_id, entity_id)
);
CREATE INDEX IF NOT EXISTS idx_catalog_product_members_entity ON catalog_product_members (entity_id);

-- Changes of a definition that are not an aspect: its name, its group, the
-- tables of a data product, and another one it was put together with.
CREATE TABLE IF NOT EXISTS catalog_definition_changes (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_id  UUID        NOT NULL REFERENCES catalog_entities (id) ON DELETE CASCADE,
    what       TEXT        NOT NULL CHECK (what IN ('name', 'parent', 'members', 'merged')),
    previous   JSONB,
    value      JSONB,
    written_by TEXT        NOT NULL DEFAULT '',
    written_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_catalog_definition_changes_entity
    ON catalog_definition_changes (entity_id, written_at DESC);
