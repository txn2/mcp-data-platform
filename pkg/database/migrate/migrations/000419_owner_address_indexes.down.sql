CREATE INDEX IF NOT EXISTS idx_prompts_owner ON prompts (owner_email);
CREATE INDEX IF NOT EXISTS idx_memory_records_created_by ON memory_records (created_by);
DROP INDEX IF EXISTS idx_prompts_owner_lower;
DROP INDEX IF EXISTS idx_memory_records_created_by_lower;
