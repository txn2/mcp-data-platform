CREATE OR REPLACE FUNCTION catalog_dataset_fts(name text, description text, tags text[], domain text, column_text text)
    RETURNS tsvector LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT catalog_dataset_fts(name, description, tags, domain)
        || to_tsvector('english', fts_name_words(coalesce(column_text, '')));
$$;
