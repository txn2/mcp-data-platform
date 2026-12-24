DROP INDEX IF EXISTS idx_config_changelog_kind_changed_at;
DELETE FROM config_changelog WHERE kind <> 'platform';
ALTER TABLE config_changelog
    DROP COLUMN IF EXISTS fields,
    DROP COLUMN IF EXISTS kind;
DROP INDEX IF EXISTS idx_knowledge_changesets_target_urns;
ALTER TABLE knowledge_changesets
    DROP COLUMN IF EXISTS target_urns,
    DROP COLUMN IF EXISTS targets;
