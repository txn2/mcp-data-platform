DROP TRIGGER IF EXISTS audit_sessions_keep ON audit_logs;
DROP FUNCTION IF EXISTS audit_sessions_keep();
DROP FUNCTION IF EXISTS audit_sessions_of(TIMESTAMPTZ, TIMESTAMPTZ);
DROP FUNCTION IF EXISTS audit_sessions_add(audit_sessions);
DROP TABLE IF EXISTS audit_sessions_fill;
DROP TABLE IF EXISTS audit_sessions;
