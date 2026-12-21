-- A secret still waiting holds nothing the earlier schema can keep: a
-- connection that names one is refused there as naming a secret that does
-- not exist.
DELETE FROM gateway_secrets WHERE value IS NULL;

ALTER TABLE gateway_secrets
    DROP CONSTRAINT IF EXISTS gateway_secrets_waiting_check,
    DROP COLUMN IF EXISTS created_by_agent,
    ALTER COLUMN value SET NOT NULL;
