-- One changeset may record writes to several places (#3573): each target with
-- its change type and the values before and after, and their references for
-- finding the changesets of any one of them. Both are empty for a changeset
-- that wrote one place, whose target is target_urn.
ALTER TABLE knowledge_changesets
    ADD COLUMN IF NOT EXISTS targets JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS target_urns TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_knowledge_changesets_target_urns
    ON knowledge_changesets USING GIN (target_urns);

-- The Change Log also records settings sections, connections and personas
-- (#3563), by the names of the changed fields and no value. What it recorded
-- before is of kind platform.
ALTER TABLE config_changelog
    ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'platform',
    ADD COLUMN IF NOT EXISTS fields TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_config_changelog_kind_changed_at
    ON config_changelog (kind, changed_at DESC);
