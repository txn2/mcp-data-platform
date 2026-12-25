-- The pages of API catalogs (#3457, #3458) say who changed a catalog or a description last, and refuse a save over a change made since.
-- changed_at says for which updated_at changed_by holds: the previous release writes updated_at alone.
ALTER TABLE api_catalogs
    ADD COLUMN IF NOT EXISTS changed_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS changed_at TIMESTAMPTZ;
ALTER TABLE api_catalog_specs
    ADD COLUMN IF NOT EXISTS changed_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS changed_at TIMESTAMPTZ;

-- The hash of the text a change held, kept after the decision: a text that was turned down is not offered again (#3458).
ALTER TABLE api_catalog_spec_changes ADD COLUMN IF NOT EXISTS content_hash TEXT NOT NULL DEFAULT '';

-- What a description says of itself, so that a list does not read whole documents. It is read again when read_from is not the description's updated_at.
-- in_use_since is when the text itself changed last, which a new title or path does not.
CREATE TABLE IF NOT EXISTS api_catalog_spec_facts (
    catalog_id     TEXT        NOT NULL,
    spec_name      TEXT        NOT NULL,
    read_from      TIMESTAMPTZ NOT NULL,
    content_hash   TEXT        NOT NULL,
    in_use_since   TIMESTAMPTZ NOT NULL,
    title          TEXT        NOT NULL DEFAULT '',
    version        TEXT        NOT NULL DEFAULT '',
    summary        TEXT        NOT NULL DEFAULT '',
    format         TEXT        NOT NULL DEFAULT '',
    example_method TEXT        NOT NULL DEFAULT '',
    example_url    TEXT        NOT NULL DEFAULT '',
    example_path   TEXT        NOT NULL DEFAULT '',
    PRIMARY KEY (catalog_id, spec_name),
    FOREIGN KEY (catalog_id, spec_name) REFERENCES api_catalog_specs (catalog_id, spec_name) ON DELETE CASCADE
);

-- The text a replacement took the place of, kept for the minutes in which it can be taken back.
CREATE TABLE IF NOT EXISTS api_catalog_spec_replaced (
    id          TEXT        PRIMARY KEY,
    catalog_id  TEXT        NOT NULL,
    spec_name   TEXT        NOT NULL,
    spec        JSONB       NOT NULL,
    watch       JSONB       NOT NULL,
    replaced_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (catalog_id, spec_name) REFERENCES api_catalog_specs (catalog_id, spec_name) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_api_catalog_spec_replaced_at ON api_catalog_spec_replaced (replaced_at);
