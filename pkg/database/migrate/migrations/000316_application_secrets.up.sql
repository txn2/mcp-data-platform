-- 000316: secrets an application stores for its own runs (#3116).
--
-- An application's script stores a secret a person enters (an API key for a
-- third-party account) with platform.secret_put. It is a row of
-- gateway_secrets like an administrator's, sealed with the same key, and
-- marked with the application that stored it and, for a secret stored for
-- one person, that person: only runs of that application on that person's
-- behalf fill it into a request. Its name is never one an administrator's
-- secret can have, so the admin routes never read or list it.
--
-- applications.secret_connections is what the application declares: the
-- connections its secrets may be sent through, set by its owner or an
-- administrator. A script cannot widen it.
ALTER TABLE gateway_secrets
    ADD COLUMN IF NOT EXISTS application TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS app_secret  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS person      TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_gateway_secrets_application
    ON gateway_secrets (application, app_secret) WHERE application <> '';

ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS secret_connections TEXT[] NOT NULL DEFAULT '{}';
