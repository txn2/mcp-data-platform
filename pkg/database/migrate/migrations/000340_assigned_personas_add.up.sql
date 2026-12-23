-- Whether the identity provider said a person's address is verified, at their
-- last sign-in (#3561). NULL for someone who has not signed in since this was
-- recorded: Admin > Users then says nothing about it.
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN;

-- Whether a key follows what is assigned to its person in the platform. False
-- on a key a person issued for themselves from a sign-in whose address was not
-- verified: the key carries what that sign-in did, and no more (#3561).
ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS address_verified BOOLEAN NOT NULL DEFAULT TRUE;
