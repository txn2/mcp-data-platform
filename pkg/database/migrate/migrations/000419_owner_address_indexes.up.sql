-- Prompts and memory records are found by their owner's address without regard
-- to capitals in it (#3617). These indexes serve that comparison, in place of
-- those of the address as it is written.
CREATE INDEX IF NOT EXISTS idx_prompts_owner_lower ON prompts (LOWER(owner_email));
CREATE INDEX IF NOT EXISTS idx_memory_records_created_by_lower ON memory_records (LOWER(created_by));
DROP INDEX IF EXISTS idx_prompts_owner;
DROP INDEX IF EXISTS idx_memory_records_created_by;
