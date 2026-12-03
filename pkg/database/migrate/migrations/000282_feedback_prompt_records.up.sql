-- Feedback prompt records (#2885): each session's recent tool calls and the
-- prompts it was given, shared by every replica. A session's calls reach any
-- replica, so a record one replica held saw a fraction of them and a prompt
-- given once per session was given by each replica.
--
-- A call row holds the tool, hashes of what the call did and which script it
-- drafted, its call reference and whether it was refused or cut short; never
-- an argument value. The retention loop deletes rows older than a day.
CREATE TABLE IF NOT EXISTS feedback_prompt_calls (
    seq        BIGSERIAL PRIMARY KEY,
    session_id TEXT NOT NULL,
    at         TIMESTAMPTZ NOT NULL,
    tool       TEXT NOT NULL DEFAULT '',
    shape      TEXT NOT NULL DEFAULT '',
    subject    TEXT NOT NULL DEFAULT '',
    ref        TEXT NOT NULL DEFAULT '',
    refused    BOOLEAN NOT NULL DEFAULT FALSE,
    truncated  BOOLEAN NOT NULL DEFAULT FALSE,
    in_history BOOLEAN NOT NULL DEFAULT TRUE,
    counted    BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX IF NOT EXISTS idx_feedback_prompt_calls_session ON feedback_prompt_calls (session_id, seq);
CREATE INDEX IF NOT EXISTS idx_feedback_prompt_calls_at ON feedback_prompt_calls (at);

CREATE TABLE IF NOT EXISTS feedback_prompt_given (
    session_id TEXT NOT NULL,
    prompt     TEXT NOT NULL,
    given_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (session_id, prompt)
);

CREATE INDEX IF NOT EXISTS idx_feedback_prompt_given_at ON feedback_prompt_given (given_at);
