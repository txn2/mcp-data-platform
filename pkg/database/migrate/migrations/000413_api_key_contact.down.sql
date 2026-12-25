-- What the keys were given under their own addresses stays theirs.
DROP TRIGGER IF EXISTS trg_api_keys_ends ON api_keys;
DROP FUNCTION IF EXISTS api_key_ends();
DROP TRIGGER IF EXISTS trg_api_keys_acts_as ON api_keys;
DROP FUNCTION IF EXISTS api_key_acts_as();
DROP TRIGGER IF EXISTS trg_api_keys_contact ON api_keys;
DROP FUNCTION IF EXISTS api_key_contact();
UPDATE api_keys SET email = contact WHERE contact <> '';
ALTER TABLE api_keys DROP COLUMN IF EXISTS contact, DROP COLUMN IF EXISTS was_contact, DROP COLUMN IF EXISTS acts_as,
    DROP COLUMN IF EXISTS user_subject;
DROP TRIGGER IF EXISTS identity_subjects_people_changed ON identity_subjects;
DROP INDEX IF EXISTS idx_identity_subjects_stated, idx_identity_subjects_doubted;
ALTER TABLE identity_subjects DROP COLUMN IF EXISTS stated, DROP COLUMN IF EXISTS doubted;
