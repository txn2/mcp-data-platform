-- 000320: an environment's own folder keeps its own content flag (#3162).
-- Whether its records are pages was the site's setting for the prefix; every
-- folder that stands keeps what it serves now.
ALTER TABLE site_environment_media ADD COLUMN IF NOT EXISTS content BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE site_environment_media o
   SET content = TRUE
  FROM site_media m
 WHERE m.site_id = o.site_id AND m.prefix = o.prefix AND m.content;
