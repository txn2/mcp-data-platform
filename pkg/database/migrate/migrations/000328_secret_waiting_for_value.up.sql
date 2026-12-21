-- 000328: a stored secret can wait for its value (#3199).
--
-- A connection names a stored secret as {{secret:<name>}}, and could only be
-- saved once that secret existed with its value, so whoever held the key had
-- to act first. An administrator can now create the secret with no value: its
-- name, description and allowed connections. A connection naming it saves, and
-- every use of it is refused until an administrator enters the value.
--
-- No value is NULL and never an empty string, so nothing reads it as a
-- credential: no write has ever stored an empty one, which is shorter than the
-- shortest value the platform accepts. Only an administrator's secret can
-- wait: an application's own secret is stored by its script with the value in
-- hand.
ALTER TABLE gateway_secrets ALTER COLUMN value DROP NOT NULL;

ALTER TABLE gateway_secrets
    ADD CONSTRAINT gateway_secrets_waiting_check CHECK (
        value IS DISTINCT FROM '' AND (value IS NOT NULL OR application = '')
    );

-- Whether an agent created it for the administrator created_by names, as the
-- other histories record (000325): whoever enters the value reads who chose
-- the connections it may go through.
ALTER TABLE gateway_secrets ADD COLUMN IF NOT EXISTS created_by_agent BOOLEAN NOT NULL DEFAULT FALSE;
