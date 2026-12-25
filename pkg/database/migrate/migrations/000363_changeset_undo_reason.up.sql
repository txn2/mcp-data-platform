-- Why a change to shared knowledge was undone (#3340), written by the person
-- who undid it and read by whoever reviews its insights again.
ALTER TABLE knowledge_changesets ADD COLUMN IF NOT EXISTS rolled_back_reason TEXT NOT NULL DEFAULT '';
