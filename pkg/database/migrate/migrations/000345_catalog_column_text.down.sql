ALTER TABLE catalog_datasets DROP COLUMN IF EXISTS search_fts;
ALTER TABLE catalog_datasets ADD COLUMN search_fts tsvector
    GENERATED ALWAYS AS (catalog_dataset_fts(name, description, tags, domain)) STORED;
CREATE INDEX idx_catalog_datasets_search_fts_stored ON catalog_datasets USING gin (search_fts);
DROP FUNCTION IF EXISTS catalog_dataset_fts(text, text, text[], text, text);
ALTER TABLE catalog_datasets DROP COLUMN IF EXISTS column_text;
