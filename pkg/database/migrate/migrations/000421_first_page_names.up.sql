-- The first page of a project is named after it (#3590).
--
-- Every project's first page was titled "Brief", so a list that spans projects
-- held one "Brief" for each of them. One that still has that title becomes
-- "About <project name>", as a version of the page made by the platform. A page
-- that a person gave another title is left as it is.
--
-- The title is part of what is embedded for search, so the page's index marker
-- is cleared and the next sweep embeds it again.
WITH renamed AS (
    UPDATE portal_knowledge_pages k
       SET title = 'About ' || p.name, current_version = k.current_version + 1,
           updated_by = 'platform', updated_at = NOW(), embedding_model = ''
      FROM projects p
     WHERE p.brief_page_id = k.id AND k.project_id = p.id
       AND k.title = 'Brief' AND k.deleted_at IS NULL
    RETURNING k.id, k.current_version, k.title, k.summary, k.body, k.tags
)
INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, summary, body, tags, created_by, change_summary)
SELECT 'kpv_' || gen_random_uuid(), id, current_version, title, summary, body, tags, 'platform', 'Named after the project'
  FROM renamed;
