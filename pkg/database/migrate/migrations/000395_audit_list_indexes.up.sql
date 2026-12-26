-- The list of events filters by persona, person and kind of failure with no
-- limit in time (#3439), which needs an index leading with each of them. As in
-- 000312, ON ONLY takes no time here: the audit store builds each partition's
-- index concurrently (pkg/audit/postgres/connectionindex.go).
CREATE INDEX IF NOT EXISTS idx_audit_logs_persona ON ONLY audit_logs (persona, timestamp);
CREATE INDEX IF NOT EXISTS idx_audit_logs_user_email ON ONLY audit_logs (user_email, timestamp);
CREATE INDEX IF NOT EXISTS idx_audit_logs_error_category ON ONLY audit_logs (error_category, timestamp) WHERE error_category <> '';
