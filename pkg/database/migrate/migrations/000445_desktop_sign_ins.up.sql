-- 000445: sign-ins of the desktop app that wait for an answer (#3720).
--
-- The person signed in at the identity provider in their browser, and has not
-- yet said whether the app may be signed in as them, or the app has not come
-- for it. A row is deleted when the app takes it, and after its time.
CREATE TABLE IF NOT EXISTS desktop_sign_ins (
    -- SHA-256 of what this browser's cookie holds.
    id            TEXT        PRIMARY KEY,
    -- What the provider said about the person.
    person        JSONB       NOT NULL,
    -- The computer's name for itself.
    device        TEXT        NOT NULL,
    -- What the app sent along: its own state, and the challenge its verifier
    -- has to match.
    state         TEXT        NOT NULL,
    challenge     TEXT        NOT NULL,
    -- Encrypted, empty when there is none.
    refresh_token TEXT        NOT NULL DEFAULT '',
    -- SHA-256 of the one-time code, NULL until the person says yes.
    code          TEXT        UNIQUE,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_desktop_sign_ins_expires ON desktop_sign_ins (expires_at);
