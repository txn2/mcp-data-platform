-- 000275: an application environment's own identity provider (#2878).
--
-- An application environment may name an OpenID Connect provider. The
-- platform signs people in through it on the application's own addresses and
-- hands them to the application's handlers; they never become platform users.
--
-- application_identity_providers is that setting, one row per application
-- environment. The client secret is never stored here: client_secret_ref is
-- the name of a stored secret (gateway_secrets) whose allow_connections lists
-- the reserved use application_identity, read only at the token exchange.
CREATE TABLE IF NOT EXISTS application_identity_providers (
    application_id         TEXT        NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    environment            TEXT        NOT NULL,
    issuer                 TEXT        NOT NULL,
    client_id              TEXT        NOT NULL,
    client_secret_ref      TEXT        NOT NULL,
    scopes                 TEXT[]      NOT NULL DEFAULT '{openid,email,profile}',
    claim_subject          TEXT        NOT NULL DEFAULT 'sub',
    claim_email            TEXT        NOT NULL DEFAULT 'email',
    claim_name             TEXT        NOT NULL DEFAULT 'name',
    claim_roles            TEXT        NOT NULL DEFAULT '',
    require_verified_email BOOLEAN     NOT NULL DEFAULT TRUE,
    session_seconds        INTEGER     NOT NULL DEFAULT 28800 CHECK (session_seconds > 0),
    idle_seconds           INTEGER     NOT NULL DEFAULT 3600 CHECK (idle_seconds > 0),
    signed_out_redirect    TEXT        NOT NULL DEFAULT '',
    updated_by             TEXT        NOT NULL DEFAULT '',
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (application_id, environment)
);

-- application_sign_ins is a sign-in begun and not yet finished: the state,
-- nonce and PKCE verifier a callback is checked against, bound to the host it
-- began on and the browser that began it (binder_hash, the digest of a
-- cookie set at the start). A row is used once and expires after minutes;
-- nothing here is a credential to anything but its own callback.
CREATE TABLE IF NOT EXISTS application_sign_ins (
    state_hash     TEXT        PRIMARY KEY,
    binder_hash    TEXT        NOT NULL,
    application_id TEXT        NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    environment    TEXT        NOT NULL,
    host           TEXT        NOT NULL,
    nonce          TEXT        NOT NULL,
    verifier       TEXT        NOT NULL,
    return_to      TEXT        NOT NULL DEFAULT '/',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at     TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_application_sign_ins_expires ON application_sign_ins (expires_at);

-- application_sessions is a person signed in through an application
-- environment's provider. id_hash is the SHA-256 of the cookie's value; the
-- value itself is never stored. No token is kept: only the claims the
-- environment maps. ended_at ends a session on every replica.
CREATE TABLE IF NOT EXISTS application_sessions (
    id_hash        TEXT        PRIMARY KEY,
    public_id      TEXT        NOT NULL UNIQUE,
    application_id TEXT        NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    environment    TEXT        NOT NULL,
    issuer         TEXT        NOT NULL,
    subject        TEXT        NOT NULL,
    email          TEXT        NOT NULL DEFAULT '',
    email_verified BOOLEAN     NOT NULL DEFAULT FALSE,
    name           TEXT        NOT NULL DEFAULT '',
    claims         JSONB       NOT NULL DEFAULT '{}',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at     TIMESTAMPTZ NOT NULL,
    idle_seconds   INTEGER     NOT NULL,
    ended_at       TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_application_sessions_env
    ON application_sessions (application_id, environment, ended_at, expires_at);

-- An application endpoint's bearer token audiences (#2878).
ALTER TABLE script_endpoints ADD COLUMN IF NOT EXISTS token_audiences TEXT[] NOT NULL DEFAULT '{}';
-- and the access mode itself: an application endpoint admits the people its
-- application environment's provider signs in.
ALTER TABLE script_endpoints DROP CONSTRAINT IF EXISTS script_endpoints_auth_mode_check;
ALTER TABLE script_endpoints ADD CONSTRAINT script_endpoints_auth_mode_check
    CHECK (auth_mode IN ('authenticated', 'public', 'bot_check', 'application'));

-- A site environment's access: platform sign-in (the default), or everyone
-- its application environment's provider signs in.
ALTER TABLE site_environments ADD COLUMN IF NOT EXISTS access TEXT NOT NULL DEFAULT 'platform';
ALTER TABLE site_environments DROP CONSTRAINT IF EXISTS site_environments_access_check;
ALTER TABLE site_environments ADD CONSTRAINT site_environments_access_check
    CHECK (access IN ('platform', 'application'));

-- Two approval purposes: opening a site environment to the people an
-- application signs in (site_application, about the site environment), and
-- naming or changing an application environment's provider
-- (application_identity, about the application environment).
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS application_id TEXT REFERENCES applications(id) ON DELETE CASCADE;
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_kind_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_kind_check
    CHECK (subject_kind IN ('script_version', 'site_release', 'site_environment', 'call', 'application_environment'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_purpose_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_purpose_check
    CHECK (purpose IN ('form_public', 'site_promote', 'site_public', 'site_redirect', 'call_handler', 'call_allowance',
                       'site_application', 'application_identity'));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_subject_present;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_subject_present
    CHECK ((subject_kind = 'script_version' AND script_id IS NOT NULL)
        OR (subject_kind = 'site_release' AND site_release_id IS NOT NULL)
        OR (subject_kind = 'site_environment' AND site_id IS NOT NULL AND target <> '')
        OR (subject_kind = 'call' AND call_tool <> '' AND call_connection <> '' AND calls_asked > 0)
        OR (subject_kind = 'application_environment' AND application_id IS NOT NULL AND target <> ''));
ALTER TABLE approval_requests DROP CONSTRAINT IF EXISTS approval_requests_version_check;
ALTER TABLE approval_requests ADD CONSTRAINT approval_requests_version_check
    CHECK (version > 0 OR subject_kind IN ('site_environment', 'call', 'application_environment'));
-- One request waits per site environment target and purpose: a redirect and
-- an opening to the application's people of one environment are two.
DROP INDEX IF EXISTS idx_approval_requests_one_pending_site_env;
CREATE UNIQUE INDEX IF NOT EXISTS idx_approval_requests_one_pending_site_env
    ON approval_requests (site_id, target, purpose) WHERE status = 'pending' AND subject_kind = 'site_environment';
CREATE UNIQUE INDEX IF NOT EXISTS idx_approval_requests_one_pending_app_env
    ON approval_requests (application_id, target, purpose) WHERE status = 'pending' AND subject_kind = 'application_environment';
