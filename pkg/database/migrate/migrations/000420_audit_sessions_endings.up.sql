-- A call that goes on in the background is written when it is handed over, and
-- its row is changed when its work ends (#3614). audit_sessions_keep counts the
-- calls that are written, so a session's failed calls left out one that failed
-- after it was handed over. Only a row whose failure changes calls the function.
--
-- A call of a day that is not added yet is counted with its day (000350): FOR
-- SHARE keeps that and this apart.
CREATE OR REPLACE FUNCTION audit_sessions_ended() RETURNS trigger LANGUAGE plpgsql SET lock_timeout = '2s' AS $$
DECLARE
    counted BOOLEAN := NEW.timestamp >= (SELECT kept_from FROM audit_sessions_fill);
BEGIN
    IF NOT counted THEN
        BEGIN
            SELECT done OR NEW.timestamp >= added_from INTO counted FROM audit_sessions_fill FOR SHARE;
        EXCEPTION WHEN lock_not_available THEN NULL;
        END;
    END IF;
    IF counted THEN
        UPDATE audit_sessions
           SET failure_count = failure_count
             + CASE WHEN NOT NEW.success AND COALESCE(NEW.error_category, '') NOT IN ('input_required', 'planned') THEN 1 ELSE -1 END
         WHERE session_id = NEW.session_id AND user_id = COALESCE(NEW.user_id, '');
    END IF;
    RETURN NULL;
END
$$;

DROP TRIGGER IF EXISTS audit_sessions_ended ON audit_logs;
CREATE TRIGGER audit_sessions_ended AFTER UPDATE ON audit_logs FOR EACH ROW
    WHEN ((NOT OLD.success AND COALESCE(OLD.error_category, '') NOT IN ('input_required', 'planned'))
          IS DISTINCT FROM
          (NOT NEW.success AND COALESCE(NEW.error_category, '') NOT IN ('input_required', 'planned')))
    EXECUTE FUNCTION audit_sessions_ended();
