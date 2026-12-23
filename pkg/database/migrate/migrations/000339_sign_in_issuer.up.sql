-- The authorization server a sign-in was started at, for a connection whose
-- client the platform registered itself (#3249): the callback compares it with
-- the iss the answer carries (RFC 9207). iss_required records that the server
-- always sends one. A row an older replica wrote has neither and is not judged.
ALTER TABLE oauth_pkce_states ADD COLUMN IF NOT EXISTS issuer TEXT NOT NULL DEFAULT '';
ALTER TABLE oauth_pkce_states ADD COLUMN IF NOT EXISTS iss_required BOOLEAN NOT NULL DEFAULT FALSE;
