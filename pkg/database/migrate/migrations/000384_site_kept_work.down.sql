DROP TABLE IF EXISTS site_captures;
DROP TABLE IF EXISTS site_upload_files;
ALTER TABLE site_branches DROP COLUMN IF EXISTS redirects;
DELETE FROM site_jobs WHERE kind IN ('check', 'capture');
ALTER TABLE site_jobs DROP CONSTRAINT IF EXISTS site_jobs_kind_check;
ALTER TABLE site_jobs ADD CONSTRAINT site_jobs_kind_check CHECK (kind IN ('publish', 'crawl'));
ALTER TABLE site_jobs DROP COLUMN IF EXISTS result, DROP COLUMN IF EXISTS seen_at, DROP COLUMN IF EXISTS left_over, DROP COLUMN IF EXISTS forms;
