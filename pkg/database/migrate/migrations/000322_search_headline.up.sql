-- #3188: a search weighs a match in what a record says it is about above one
-- in its text, whichever way it ranks.
--
-- headline_fts is that part by itself: a page's title, summary and tags, an
-- asset's name and tags, a collection's name. The title or name is at weight A
-- and the rest at B, so a ranking can ask which words a title holds. It is
-- stored and indexed beside search_fts, as 000220 did with the text each
-- surface matches, so a ranking parses no document. search_fts is unchanged.

ALTER TABLE portal_knowledge_pages ADD COLUMN headline_fts tsvector
    GENERATED ALWAYS AS (setweight(to_tsvector('english', fts_name_words(title)), 'A') ||
        setweight(to_tsvector('english', coalesce(summary, '') || ' ' || fts_name_words(tags::text)), 'B')) STORED;
CREATE INDEX idx_portal_knowledge_pages_headline_fts ON portal_knowledge_pages USING gin (headline_fts);

ALTER TABLE portal_assets ADD COLUMN headline_fts tsvector
    GENERATED ALWAYS AS (setweight(to_tsvector('english', fts_name_words(name)), 'A') ||
        setweight(to_tsvector('english', fts_name_words(tags::text)), 'B')) STORED;
CREATE INDEX idx_portal_assets_headline_fts ON portal_assets USING gin (headline_fts);

ALTER TABLE portal_collections ADD COLUMN headline_fts tsvector
    GENERATED ALWAYS AS (setweight(to_tsvector('english', fts_name_words(name)), 'A')) STORED;
CREATE INDEX idx_portal_collections_headline_fts ON portal_collections USING gin (headline_fts);
