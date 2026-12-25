-- Whether an assistant made a request for approval, which its page and the
-- list say (#3331). These three kinds were only ever asked for by assistants.
ALTER TABLE approval_requests ADD COLUMN IF NOT EXISTS by_agent BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE approval_requests SET by_agent = TRUE
 WHERE NOT by_agent AND purpose IN ('application_rename', 'script_rename', 'application_release');
