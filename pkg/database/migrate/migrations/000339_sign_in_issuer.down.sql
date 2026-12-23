ALTER TABLE oauth_pkce_states DROP COLUMN IF EXISTS iss_required;
ALTER TABLE oauth_pkce_states DROP COLUMN IF EXISTS issuer;
