-- Which API key made a call, and which stored secrets it sent, by name only,
-- so the pages of both can count and list their calls (#3486, #3489). There is
-- no index: building one reads the whole log while the server starts, and both
-- pages read a week by the index on the time.
ALTER TABLE audit_logs
    ADD COLUMN IF NOT EXISTS api_key TEXT   NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS secrets TEXT[] NOT NULL DEFAULT '{}';
