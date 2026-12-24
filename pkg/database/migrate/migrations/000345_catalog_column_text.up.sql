-- The search index of the catalog's datasets holds the descriptions of their
-- columns (#3573), one "name: description" line each, so a column's meaning is
-- found by its words. The rows are filled on the index's next read of the
-- catalog.
ALTER TABLE catalog_datasets ADD COLUMN IF NOT EXISTS column_text TEXT NOT NULL DEFAULT '';

CREATE OR REPLACE FUNCTION catalog_dataset_fts(name text, description text, tags text[], domain text, column_text text)
    RETURNS tsvector LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT catalog_dataset_fts(name, description, tags, domain)
        || to_tsvector('english', fts_name_words(coalesce(column_text, '')));
$$;

ALTER TABLE catalog_datasets DROP COLUMN IF EXISTS search_fts;
ALTER TABLE catalog_datasets ADD COLUMN search_fts tsvector
    GENERATED ALWAYS AS (catalog_dataset_fts(name, description, tags, domain, column_text)) STORED;
CREATE INDEX idx_catalog_datasets_search_fts_stored ON catalog_datasets USING gin (search_fts);
