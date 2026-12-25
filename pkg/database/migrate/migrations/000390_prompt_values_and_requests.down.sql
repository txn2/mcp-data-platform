-- The changed texts stay: the release before puts a value in for {{name}} too,
-- and the text each prompt had stays as an earlier version.
DROP TRIGGER IF EXISTS trg_prompts_request ON prompts;
DROP FUNCTION IF EXISTS prompt_request_follows();
DROP INDEX IF EXISTS idx_prompts_superseded_by_id;
ALTER TABLE prompts DROP COLUMN IF EXISTS superseded_by_id;
ALTER TABLE prompts DROP COLUMN IF EXISTS refused_at;
ALTER TABLE prompts DROP COLUMN IF EXISTS refused_by;
ALTER TABLE prompts DROP COLUMN IF EXISTS refusal;
ALTER TABLE prompts DROP COLUMN IF EXISTS requested_version;
ALTER TABLE prompts DROP COLUMN IF EXISTS requested_at;
ALTER TABLE prompts DROP COLUMN IF EXISTS requested_by;
ALTER TABLE prompts DROP COLUMN IF EXISTS request_message;
ALTER TABLE prompt_versions DROP COLUMN IF EXISTS text_only;
ALTER TABLE prompt_versions DROP COLUMN IF EXISTS refused_at;
ALTER TABLE prompt_versions DROP COLUMN IF EXISTS refused_by;
ALTER TABLE prompt_versions DROP COLUMN IF EXISTS refusal;
ALTER TABLE prompt_versions DROP COLUMN IF EXISTS note;
