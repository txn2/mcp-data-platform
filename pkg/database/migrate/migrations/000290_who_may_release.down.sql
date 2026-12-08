-- Back to the two settings, never looser than the one they replace: an
-- application environment restricted in either way requires approval.
UPDATE site_environments SET agents_may_promote = (who_may_release = 'anyone' AND name <> 'dev');
UPDATE application_environments SET requires_approval = (who_may_release = 'people' OR released_only);
ALTER TABLE application_environments DROP COLUMN IF EXISTS released_only;
ALTER TABLE application_environments DROP COLUMN IF EXISTS who_may_release;
ALTER TABLE site_environments DROP COLUMN IF EXISTS who_may_release;
