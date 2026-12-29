-- The live scripts, in the version that runs, and the prompts that make a call
-- v1.200.1 no longer takes (#3692, #3693). Run it on the database before the
-- upgrade. "found" is the text that matched, so read each one: a name in a
-- comment or in a test's data is not a call. A reference is matched under any
-- scheme, since a deployment can name its own in place of mcp.
WITH live AS (
  SELECT 'script' AS kind, s.name, s.owner_email, v.source_code AS body
    FROM scripts s
    JOIN script_versions v ON v.script_id = s.id AND v.version = COALESCE(s.released_version, s.version)
   WHERE s.status = 'active' AND COALESCE(s.superseded_by, '') = ''
  UNION ALL
  SELECT 'prompt', name, owner_email, content FROM prompts WHERE enabled
)
SELECT kind, name, owner_email, string_agg(DISTINCT m[1], ', ') AS found
  FROM live,
       LATERAL regexp_matches(body, '(\m[a-z][a-z0-9-]*:(?:site|resource):|\m(?!https?:|s3:)[a-z][a-z0-9-]*://|add_to_collection|remove_from_collection|collection_id|branch_copy|["''](?:files|path_pattern|rendered|section_title|recipients|width|height|color_scheme|keep_scroll|pictures|paths|allow_writes|all_unchanged|replace)["'']\]?\s*[:=]|\m(?:path_pattern|section_title|recipients|color_scheme|keep_scroll|all_unchanged)=)', 'g') AS m
 WHERE body ~ 'manage_asset|manage_site'
   AND (body ~ 'manage_asset' OR m[1] !~ '^["'']?([a-z0-9-]+:|files|path_pattern|rendered|collection|add_|remove_)')
   AND (body ~ 'capture' OR m[1] !~ '^["''](width|height|paths|pictures|allow_writes)')
   AND (body ~ 'branch_copy' OR m[1] !~ '^["'']replace')
 GROUP BY kind, name, owner_email
 ORDER BY kind, name;
