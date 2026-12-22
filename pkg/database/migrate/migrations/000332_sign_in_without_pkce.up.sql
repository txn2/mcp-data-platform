-- A sign-in started without PKCE (#3238). The pending row says which way it
-- started, so the callback finishes it that way whatever the connection says by
-- then. The default is PKCE, which is what a replica on the previous version
-- writes during a rolling upgrade.
ALTER TABLE oauth_pkce_states ADD COLUMN IF NOT EXISTS without_pkce BOOLEAN NOT NULL DEFAULT FALSE;
