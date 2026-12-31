-- 000438: whose a waiting request is by hand, and who was reminded of it (#3710).
--
-- Each row is one change: somebody took the request, handed it to a person or
-- put it back. The row with the greatest seq says whose the request is, so of
-- two people who change it at once the one whose row is written has it: both
-- write the same seq, and it is written once. A row goes with its request.
CREATE TABLE IF NOT EXISTS waiting_holder_changes (
    id                BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    approval_id       TEXT        REFERENCES approval_requests (id) ON DELETE CASCADE,
    access_request_id TEXT        REFERENCES access_requests (id) ON DELETE CASCADE,
    seq               INTEGER     NOT NULL CHECK (seq > 0),
    what              TEXT        NOT NULL CHECK (what IN ('taken', 'handed', 'put_back')),
    -- The address of the person it is with now, in lower case, empty when it
    -- was put back.
    holder            TEXT        NOT NULL DEFAULT '',
    note              TEXT        NOT NULL DEFAULT '',
    changed_by        TEXT        NOT NULL,
    changed_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (num_nonnulls(approval_id, access_request_id) = 1),
    CHECK ((what = 'put_back') = (holder = '')),
    UNIQUE (approval_id, seq),
    UNIQUE (access_request_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_waiting_holder_changes_holder ON waiting_holder_changes (holder) WHERE holder <> '';

-- When a person was last reminded of a request, and when the platform reminded
-- them, which it does once.
CREATE TABLE IF NOT EXISTS waiting_reminders (
    id                BIGINT      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    approval_id       TEXT        REFERENCES approval_requests (id) ON DELETE CASCADE,
    access_request_id TEXT        REFERENCES access_requests (id) ON DELETE CASCADE,
    person            TEXT        NOT NULL,
    reminded_at       TIMESTAMPTZ,
    reminded_by       TEXT        NOT NULL DEFAULT '',
    automatic_at      TIMESTAMPTZ,
    CHECK (num_nonnulls(approval_id, access_request_id) = 1),
    UNIQUE (approval_id, person),
    UNIQUE (access_request_id, person)
);
