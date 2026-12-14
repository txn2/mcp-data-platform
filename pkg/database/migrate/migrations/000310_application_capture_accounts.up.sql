-- 000310: the application account a person's captures are drawn as (#3006).
--
-- A site environment opened to its application's people is captured as the
-- account the person asking uses there. They confirm which one it is once, in
-- a browser holding both sign-ins, and this row is that confirmation: the
-- platform user, the application environment, and the account by its issuer
-- and subject (never by its email, which a provider may reassign; email and
-- name are kept for showing only). It opens nothing by itself: a capture also
-- needs a live application_sessions row of the same issuer and subject.
CREATE TABLE IF NOT EXISTS application_capture_accounts (
    user_id        TEXT        NOT NULL CHECK (user_id <> ''),
    application_id TEXT        NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    environment    TEXT        NOT NULL,
    issuer         TEXT        NOT NULL CHECK (issuer <> ''),
    subject        TEXT        NOT NULL CHECK (subject <> ''),
    email          TEXT        NOT NULL DEFAULT '',
    name           TEXT        NOT NULL DEFAULT '',
    confirmed_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, application_id, environment)
);
CREATE INDEX IF NOT EXISTS idx_application_capture_accounts_application ON application_capture_accounts (application_id);
