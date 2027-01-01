-- 000450: what each session was for, one row for a session (#3764).
--
-- A search for a session by the purposes its calls stated read every audit row
-- of every session that matched any word, which outlasts the search's time on a
-- large audit log that is not in the cache. This keeps each session's distinct
-- purposes, and the words to find it by, beside audit_sessions, which has its
-- times and its counts. A trigger keeps it, because the previous release writes
-- audit rows during an upgrade.

-- The text a session is found by.
CREATE OR REPLACE FUNCTION audit_session_text(purposes TEXT[]) RETURNS TEXT LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT array_to_string(purposes, ' ')
$$;

CREATE TABLE IF NOT EXISTS audit_session_words (
    session_id TEXT     NOT NULL,
    -- As in audit_sessions: another person's calls in the same session are
    -- another row.
    user_id    TEXT     NOT NULL DEFAULT '',
    -- The distinct purposes in the order they were first stated.
    purposes   TEXT[]   NOT NULL,
    words      TSVECTOR NOT NULL GENERATED ALWAYS AS (to_tsvector('english'::regconfig, audit_session_text(purposes))) STORED,
    PRIMARY KEY (session_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_audit_session_words_user ON audit_session_words(user_id);

-- The distinct purposes of two lists in their order. They stop at 200,000
-- bytes: a tsvector holds at most 1 MB, and a longer one would fail the audit
-- row that is written.
CREATE OR REPLACE FUNCTION audit_session_purposes(said TEXT[], more TEXT[]) RETURNS TEXT[] LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
    SELECT COALESCE(array_agg(k.purpose ORDER BY k.at), '{}')
      FROM (SELECT d.purpose, d.at, SUM(octet_length(d.purpose) + 1) OVER (ORDER BY d.at) AS bytes
              FROM (SELECT u.purpose, MIN(u.at) AS at
                      FROM unnest(said || more) WITH ORDINALITY u(purpose, at)
                     WHERE u.purpose <> ''
                     GROUP BY u.purpose) d) k
     WHERE k.bytes <= 200000
$$;

-- What the audit log says a session was for.
CREATE OR REPLACE FUNCTION audit_session_said(of_session TEXT, of_user TEXT) RETURNS TEXT[] LANGUAGE sql STABLE AS $$
    SELECT audit_session_purposes(array_agg(d.purpose ORDER BY d.first_at), '{}')
      FROM (SELECT purpose, MIN(timestamp) AS first_at
              FROM audit_logs
             WHERE session_id = of_session AND COALESCE(user_id, '') = of_user AND purpose <> ''
             GROUP BY purpose) d
$$;

-- A session without a row is read from the audit log once, so that the calls it
-- made before this table are in it. After that only a purpose it has not stated
-- before is a write.
CREATE OR REPLACE FUNCTION audit_session_words_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO audit_session_words AS t (session_id, user_id, purposes)
    SELECT n.session_id, n.user_id, CASE WHEN k.session_id IS NULL THEN audit_session_said(n.session_id, n.user_id) ELSE n.said END
      FROM (SELECT session_id, COALESCE(user_id, '') AS user_id, array_agg(purpose ORDER BY timestamp) AS said
              FROM new_calls
             WHERE session_id <> '' AND purpose <> ''
             GROUP BY session_id, COALESCE(user_id, '')) n
      LEFT JOIN audit_session_words k ON k.session_id = n.session_id AND k.user_id = n.user_id
     WHERE k.session_id IS NULL OR NOT k.purposes @> n.said
     ORDER BY n.session_id, n.user_id
    ON CONFLICT (session_id, user_id) DO UPDATE SET purposes = audit_session_purposes(t.purposes, EXCLUDED.purposes)
     WHERE t.purposes <> audit_session_purposes(t.purposes, EXCLUDED.purposes);
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS audit_session_words_keep ON audit_logs;
CREATE TRIGGER audit_session_words_keep AFTER INSERT ON audit_logs
    REFERENCING NEW TABLE AS new_calls FOR EACH STATEMENT EXECUTE FUNCTION audit_session_words_keep();
