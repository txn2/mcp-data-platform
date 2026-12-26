-- A dump of the database is restored without a search path, so a function that
-- a stored column is computed with cannot call another function of the platform
-- by its bare name: pg_restore stopped at the table catalog_datasets. 000345
-- wrote such a function. This is the same expression without the calls, as
-- 000111 did for script_fts, so no stored value changes and no row is written.
CREATE OR REPLACE FUNCTION catalog_dataset_fts(name text, description text, tags text[], domain text, column_text text)
    RETURNS tsvector LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT to_tsvector('english',
        (coalesce(name, '') || ' ' || regexp_replace(coalesce(name, ''), '[-_./:]+', ' ', 'g'))      || ' ' ||
        coalesce(description, '') || ' ' ||
        (coalesce(array_to_string(tags, ' '), '') || ' ' || regexp_replace(coalesce(array_to_string(tags, ' '), ''), '[-_./:]+', ' ', 'g')) || ' ' ||
        (coalesce(domain, '') || ' ' || regexp_replace(coalesce(domain, ''), '[-_./:]+', ' ', 'g')))
        || to_tsvector('english', coalesce(column_text, '') || ' ' || regexp_replace(coalesce(column_text, ''), '[-_./:]+', ' ', 'g'));
$$;
