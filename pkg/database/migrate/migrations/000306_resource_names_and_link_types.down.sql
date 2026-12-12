ALTER TABLE resource_upload_links DROP COLUMN IF EXISTS content_types;
ALTER TABLE resource_upload_links DROP COLUMN IF EXISTS original_filename;
ALTER TABLE resources DROP COLUMN IF EXISTS original_filename;
