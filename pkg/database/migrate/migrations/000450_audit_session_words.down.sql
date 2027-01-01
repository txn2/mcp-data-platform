DROP TRIGGER IF EXISTS audit_session_words_keep ON audit_logs;
DROP FUNCTION IF EXISTS audit_session_words_keep();
DROP FUNCTION IF EXISTS audit_session_said(TEXT, TEXT);
DROP FUNCTION IF EXISTS audit_session_purposes(TEXT[], TEXT[]);
DROP TABLE IF EXISTS audit_session_words;
DROP FUNCTION IF EXISTS audit_session_text(TEXT[]);
