-- Two lists read a whole table for a few rows of it (#3613).
--
-- A change to shared knowledge names its page by slug, also one that was
-- deleted since, and the unique index on slug has no deleted page.
CREATE INDEX IF NOT EXISTS idx_portal_knowledge_pages_any_slug ON portal_knowledge_pages (slug) WHERE slug IS NOT NULL;

-- The list of API keys counts the calls each key made in a week. The index
-- holds those calls alone. As in 000395, ON ONLY takes no time here: the audit
-- store builds each partition's index concurrently.
CREATE INDEX IF NOT EXISTS idx_audit_logs_api_key ON ONLY audit_logs (timestamp, api_key) WHERE api_key <> '';
