-- One row for each session, so that the list of sessions reads as many rows as
-- there are sessions and not as many as there are calls (#3311). A trigger
-- keeps it, because the previous release writes audit rows during an upgrade.
CREATE TABLE IF NOT EXISTS audit_sessions (
    session_id     TEXT        NOT NULL,
    -- Who made the calls. The same session id with another person's calls is
    -- another row, so nobody's list or numbers hold what someone else did.
    user_id        TEXT        NOT NULL DEFAULT '',
    user_email     TEXT        NOT NULL DEFAULT '',
    persona        TEXT        NOT NULL DEFAULT '',
    started_at     TIMESTAMPTZ NOT NULL,
    last_active_at TIMESTAMPTZ NOT NULL,
    call_count     INTEGER     NOT NULL DEFAULT 0,
    failure_count  INTEGER     NOT NULL DEFAULT 0,
    -- The tool of the first call, and the purpose of the first one that has it.
    first_tool     TEXT        NOT NULL DEFAULT '',
    purpose        TEXT        NOT NULL DEFAULT '',
    purpose_at     TIMESTAMPTZ,
    PRIMARY KEY (session_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_audit_sessions_active ON audit_sessions(last_active_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_sessions_user ON audit_sessions(user_id, last_active_at DESC);

-- Calls from before kept_from are added by the audit store in the background, a
-- day at a time from the newest: reading them all here would hold the start of
-- the server for as long as a large audit log takes. added_from is how far back
-- that has come, and done says there is nothing older.
CREATE TABLE IF NOT EXISTS audit_sessions_fill (
    one        BOOLEAN     PRIMARY KEY DEFAULT TRUE CHECK (one),
    kept_from  TIMESTAMPTZ NOT NULL,
    added_from TIMESTAMPTZ NOT NULL,
    done       BOOLEAN     NOT NULL DEFAULT FALSE
);

-- Adds calls to a session's row. What the first call says is kept from the
-- earliest one, in whatever order the calls are written.
CREATE OR REPLACE FUNCTION audit_sessions_add(s audit_sessions) RETURNS void LANGUAGE sql AS $$
    INSERT INTO audit_sessions AS t SELECT s.*
    ON CONFLICT (session_id, user_id) DO UPDATE SET
        user_email     = CASE WHEN t.user_email = '' OR (EXCLUDED.started_at < t.started_at AND EXCLUDED.user_email <> '')
                              THEN EXCLUDED.user_email ELSE t.user_email END,
        persona        = CASE WHEN t.persona = '' OR (EXCLUDED.started_at < t.started_at AND EXCLUDED.persona <> '')
                              THEN EXCLUDED.persona ELSE t.persona END,
        first_tool     = CASE WHEN EXCLUDED.started_at < t.started_at THEN EXCLUDED.first_tool ELSE t.first_tool END,
        purpose        = CASE WHEN EXCLUDED.purpose_at < COALESCE(t.purpose_at, 'infinity') THEN EXCLUDED.purpose ELSE t.purpose END,
        purpose_at     = LEAST(t.purpose_at, EXCLUDED.purpose_at),
        started_at     = LEAST(t.started_at, EXCLUDED.started_at),
        last_active_at = GREATEST(t.last_active_at, EXCLUDED.last_active_at),
        call_count     = t.call_count + EXCLUDED.call_count,
        failure_count  = t.failure_count + EXCLUDED.failure_count
$$;

-- What the audit rows from, included, to, not included, say of each session. A
-- call held for a person ran nothing, so it is no failure (audit.SQLFailed).
CREATE OR REPLACE FUNCTION audit_sessions_of(from_time TIMESTAMPTZ, to_time TIMESTAMPTZ) RETURNS SETOF audit_sessions
LANGUAGE sql STABLE AS $$
    SELECT session_id, COALESCE(user_id, ''),
           COALESCE((array_agg(user_email ORDER BY timestamp) FILTER (WHERE user_email <> ''))[1], ''),
           COALESCE((array_agg(persona ORDER BY timestamp) FILTER (WHERE persona <> ''))[1], ''),
           MIN(timestamp), MAX(timestamp), COUNT(*)::int,
           (COUNT(*) FILTER (WHERE NOT success AND COALESCE(error_category, '') NOT IN ('input_required', 'planned')))::int,
           (array_agg(tool_name ORDER BY timestamp))[1],
           COALESCE((array_agg(purpose ORDER BY timestamp) FILTER (WHERE purpose <> ''))[1], ''),
           MIN(timestamp) FILTER (WHERE purpose <> '')
      FROM audit_logs
     WHERE session_id <> '' AND timestamp >= from_time AND timestamp < to_time
     GROUP BY session_id, COALESCE(user_id, '')
$$;

-- A call is written when it ends, with the time it began. One that began before
-- kept_from is counted here if its day has been added, and with its day if not.
-- FOR SHARE keeps the two apart: the store holds the row while it adds a day,
-- and skips the day while such a call is not committed. A call that would wait
-- too long for a day is logged and not counted, as a write that waits is dropped.
CREATE OR REPLACE FUNCTION audit_sessions_keep() RETURNS trigger LANGUAGE plpgsql SET lock_timeout = '2s' AS $$
DECLARE
    counted_from TIMESTAMPTZ := (SELECT kept_from FROM audit_sessions_fill);
BEGIN
    IF EXISTS (SELECT 1 FROM new_calls WHERE session_id <> '' AND timestamp < counted_from) THEN
        BEGIN
            SELECT CASE WHEN done THEN '-infinity' ELSE added_from END INTO counted_from FROM audit_sessions_fill FOR SHARE;
        EXCEPTION WHEN lock_not_available THEN NULL;
        END;
    END IF;
    PERFORM audit_sessions_add(ROW(n.session_id, COALESCE(n.user_id, ''), COALESCE(n.user_email, ''), COALESCE(n.persona, ''),
            n.timestamp, n.timestamp, 1,
            CASE WHEN NOT n.success AND COALESCE(n.error_category, '') NOT IN ('input_required', 'planned') THEN 1 ELSE 0 END,
            n.tool_name, COALESCE(n.purpose, ''), CASE WHEN n.purpose <> '' THEN n.timestamp END)::audit_sessions)
       FROM new_calls n
      WHERE n.session_id <> '' AND n.timestamp >= counted_from;
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS audit_sessions_keep ON audit_logs;
CREATE TRIGGER audit_sessions_keep AFTER INSERT ON audit_logs
    REFERENCING NEW TABLE AS new_calls FOR EACH STATEMENT EXECUTE FUNCTION audit_sessions_keep();

-- The trigger's lock is held here, so every call written from now on meets it.
INSERT INTO audit_sessions_fill (kept_from, added_from) SELECT t, t FROM clock_timestamp() t
    ON CONFLICT (one) DO NOTHING;
