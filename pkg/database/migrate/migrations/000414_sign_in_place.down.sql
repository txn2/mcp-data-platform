ALTER TABLE oauth_pkce_states DROP COLUMN IF EXISTS place;
ALTER TABLE connection_oauth_tokens DROP COLUMN IF EXISTS place;
