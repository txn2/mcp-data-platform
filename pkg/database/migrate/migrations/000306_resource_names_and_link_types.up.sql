-- #3026: a resource's address lowercases the name it was given (README.md is
-- filed as readme.md), and the name as given was kept nowhere, so a file that
-- has to be saved under its exact name (a Makefile, a SKILL.md) downloaded
-- under the wrong one. The address stays the lowercased name, so lookups and
-- the one-file-per-address rule do not change; this column records the name
-- as given, cleaned like the address apart from case. Empty for every file
-- filed before it, which reads and downloads under its address as before.
ALTER TABLE resources ADD COLUMN IF NOT EXISTS original_filename TEXT NOT NULL DEFAULT '';

-- An upload link records the name it was issued for as given, so the file it
-- files keeps it too (#3026).
ALTER TABLE resource_upload_links ADD COLUMN IF NOT EXISTS original_filename TEXT NOT NULL DEFAULT '';

-- #3025: a link can be issued for a list of types, each PUT stating its own
-- in Content-Type. Empty is a link issued for its one content_type, which is
-- every link issued before it.
ALTER TABLE resource_upload_links ADD COLUMN IF NOT EXISTS content_types TEXT[] NOT NULL DEFAULT '{}';
