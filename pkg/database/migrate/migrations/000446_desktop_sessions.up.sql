-- 000446: the computers on which people are signed in to the desktop app (#3720).
--
-- A renewal credential has two parts. The first finds the row and never
-- changes. The second changes with each renewal. Both are kept as SHA-256.
CREATE TABLE IF NOT EXISTS desktop_sessions (
    -- What lists show. It opens and ends nothing.
    id                   TEXT        PRIMARY KEY,
    family               TEXT        NOT NULL UNIQUE,
    -- The good credentials: one, or several for renewals at the same moment.
    secrets              TEXT[]      NOT NULL,
    -- The one that was used last. It is accepted until one of secrets is used.
    previous             TEXT        NOT NULL DEFAULT '',
    renewals             BIGINT      NOT NULL DEFAULT 0,
    renewed_at           TIMESTAMPTZ NOT NULL,
    -- The address of the person's record, in lower case.
    email                TEXT        NOT NULL,
    -- What the provider said about the person when it answered last.
    person               JSONB       NOT NULL,
    -- Encrypted, empty when there is none.
    refresh_token        TEXT        NOT NULL DEFAULT '',
    provider_answered_at TIMESTAMPTZ NOT NULL,
    device               TEXT        NOT NULL,
    -- macOS, Windows, Linux, or empty.
    system               TEXT        NOT NULL DEFAULT '',
    signed_in_at         TIMESTAMPTZ NOT NULL,
    last_used_at         TIMESTAMPTZ NOT NULL,
    -- The renewal that asks the provider at the moment, and until when nobody
    -- else does.
    renewal              TEXT        NOT NULL DEFAULT '',
    renewal_until        TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_desktop_sessions_email ON desktop_sessions (email, last_used_at DESC);
