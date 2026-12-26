-- Where a sign-in to a connection belongs: the addresses its tokens may be
-- sent to, by scheme, host and port, and a fingerprint of the certificates
-- trusted on the way (#3470). A connection whose address is another one does
-- not use it. Empty for a sign-in made before this column; its next renewal
-- fills it in. It holds no secret.
ALTER TABLE connection_oauth_tokens ADD COLUMN IF NOT EXISTS place TEXT NOT NULL DEFAULT '';
-- The same of a sign-in that is under way.
ALTER TABLE oauth_pkce_states ADD COLUMN IF NOT EXISTS place TEXT NOT NULL DEFAULT '';
