-- The Traffic page says when nothing was measured (#3395). An hour without a request leaves no row,
-- so every replica marks each hour it runs; hours before the first mark are not judged.
ALTER TABLE site_traffic_replicas ADD COLUMN IF NOT EXISTS running BOOLEAN NOT NULL DEFAULT FALSE;
