CREATE OR REPLACE VIEW stored_files AS
SELECT 'resource'::text AS kind, r.id AS file_id,
       COALESCE(NULLIF(r.original_filename, ''), r.filename) AS name,
       COALESCE((SELECT MAX(v.version) FROM resource_versions v WHERE v.resource_id = r.id), 0) AS version,
       r.uploader_email AS owner_email, r.uri AS address
  FROM resources r
UNION ALL
SELECT 'asset'::text, a.id, a.name, a.current_version, a.owner_email, ''::text
  FROM portal_assets a WHERE a.deleted_at IS NULL;
